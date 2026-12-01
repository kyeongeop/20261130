#include <algorithm>
#include <cerrno>
#include <charconv>
#include <chrono>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <filesystem>
#include <fstream>
#include <fcntl.h>
#include <iostream>
#include <map>
#include <optional>
#include <string>
#include <string_view>
#include <sys/stat.h>
#include <sys/types.h>
#include <sys/wait.h>
#include <thread>
#include <unistd.h>
#include <utility>
#include <vector>

namespace {

namespace fs = std::filesystem;
using Bytes = std::vector<std::uint8_t>;
using Clock = std::chrono::steady_clock;

constexpr std::size_t kMaxCapturedStderr = 256u * 1024u;

struct Options {
    std::string target;
    std::string input;
    std::string output;
    std::string log_path;
    std::string report_path;
    std::string workdir;
    int verify_runs = 3;
    int max_rounds = 50;
    int timeout_ms = 3000;
    bool quiet = false;
};

struct RunResult {
    int exit_code = -1;
    int term_signal = 0;
    bool timed_out = false;
    std::string signature = "none";
};

struct Condition {
    int exit_code = -1;
    int term_signal = 0;
    bool timed_out = false;
    std::string signature = "none";
};

Condition condition_of(const RunResult& run) {
    return {run.exit_code, run.term_signal, run.timed_out, run.signature};
}

std::string condition_key(const Condition& condition) {
    return condition.signature + "\x1f" + std::to_string(condition.exit_code) +
           "\x1f" + std::to_string(condition.term_signal) + "\x1f" +
           (condition.timed_out ? "1" : "0");
}

bool same_condition(const RunResult& run, const Condition& expected) {
    return run.exit_code == expected.exit_code &&
           run.term_signal == expected.term_signal &&
           run.timed_out == expected.timed_out &&
           run.signature == expected.signature;
}

bool crashed(const RunResult& run) {
    if (run.timed_out) {
        return false;
    }
    return run.term_signal != 0 || run.exit_code != 0 ||
           run.signature != "none";
}

std::string trim_line(std::string value) {
    while (!value.empty() &&
           (value.back() == '\r' || value.back() == ' ' ||
            value.back() == '\t')) {
        value.pop_back();
    }
    return value;
}

std::string extract_signature(const std::string& stderr_text,
                              const RunResult& run) {
    constexpr std::string_view asan_marker = "ERROR: AddressSanitizer: ";
    if (std::size_t pos = stderr_text.find(asan_marker);
        pos != std::string::npos) {
        std::size_t begin = pos + asan_marker.size();
        std::size_t end = stderr_text.find_first_of(" \t\r\n", begin);
        return "asan:" + stderr_text.substr(begin, end - begin);
    }

    constexpr std::string_view ubsan_marker = "runtime error: ";
    if (std::size_t pos = stderr_text.find(ubsan_marker);
        pos != std::string::npos) {
        std::size_t begin = pos + ubsan_marker.size();
        std::size_t end = stderr_text.find('\n', begin);
        return "ubsan:" +
               trim_line(stderr_text.substr(begin, end - begin));
    }

    if (run.timed_out) {
        return "timeout";
    }
    if (run.term_signal != 0) {
        return "signal:" + std::to_string(run.term_signal);
    }
    if (run.exit_code != 0) {
        return "exit:" + std::to_string(run.exit_code);
    }
    return "none";
}

std::string json_escape(std::string_view input) {
    std::string out;
    out.reserve(input.size());
    for (char c : input) {
        switch (c) {
        case '"':
            out += "\\\"";
            break;
        case '\\':
            out += "\\\\";
            break;
        case '\n':
            out += "\\n";
            break;
        case '\r':
            out += "\\r";
            break;
        case '\t':
            out += "\\t";
            break;
        default:
            if (static_cast<unsigned char>(c) < 0x20u) {
                char hex[8];
                std::snprintf(hex, sizeof(hex), "\\u%04x",
                              static_cast<unsigned char>(c));
                out += hex;
            } else {
                out += c;
            }
        }
    }
    return out;
}

std::string run_json(const RunResult& run) {
    return "{\"exit\":" + std::to_string(run.exit_code) +
           ",\"signal\":" + std::to_string(run.term_signal) +
           ",\"timed_out\":" + (run.timed_out ? "true" : "false") +
           ",\"signature\":\"" + json_escape(run.signature) + "\"}";
}

Bytes read_file(const std::string& path) {
    std::ifstream input(path, std::ios::binary);
    if (!input) {
        std::fprintf(stderr, "crash_minimize: cannot open input %s\n",
                     path.c_str());
        std::exit(1);
    }
    return Bytes(std::istreambuf_iterator<char>(input),
                 std::istreambuf_iterator<char>());
}

bool write_file(const std::string& path, const Bytes& data) {
    std::ofstream output(path, std::ios::binary | std::ios::trunc);
    if (!output) {
        std::fprintf(stderr, "crash_minimize: cannot write %s\n", path.c_str());
        return false;
    }
    if (!data.empty()) {
        output.write(reinterpret_cast<const char*>(data.data()),
                     static_cast<std::streamsize>(data.size()));
    }
    return static_cast<bool>(output);
}

std::uint64_t fnv1a64(const Bytes& data) {
    std::uint64_t hash = 1469598103934665603ull;
    for (std::uint8_t byte : data) {
        hash ^= byte;
        hash *= 1099511628211ull;
    }
    return hash;
}

} // namespace

namespace {

class AttemptLog {
  public:
    explicit AttemptLog(const std::string& path) : out_(path, std::ios::trunc) {
        if (!out_) {
            std::fprintf(stderr, "crash_minimize: cannot open log %s\n",
                         path.c_str());
            std::exit(1);
        }
    }

    void baseline(const std::string& input_path, std::size_t input_size,
                  const Verdict& verdict, const Condition& chosen,
                  bool nondeterministic) {
        out_ << "{\"event\":\"baseline\",\"input\":\""
             << json_escape(input_path) << "\",\"size\":" << input_size
             << ",\"deterministic\":"
             << (verdict.deterministic ? "true" : "false")
             << ",\"nondeterministic\":"
             << (nondeterministic ? "true" : "false")
             << ",\"all_runs_crash\":"
             << (verdict.all_crash ? "true" : "false")
             << ",\"condition\":{\"signature\":\""
             << json_escape(chosen.signature)
             << "\",\"exit\":" << chosen.exit_code
             << ",\"signal\":" << chosen.term_signal
             << ",\"timed_out\":" << (chosen.timed_out ? "true" : "false")
             << "},\"runs\":[" << runs_json(verdict.runs) << "]}\n";
        flush();
    }

    void round_start(int round, std::size_t size) {
        out_ << "{\"event\":\"round_start\",\"round\":" << round
             << ",\"size\":" << size << "}\n";
        flush();
    }

    void round_end(int round, std::size_t before, std::size_t after,
                   std::size_t accepted) {
        out_ << "{\"event\":\"round_end\",\"round\":" << round
             << ",\"size_before\":" << before
             << ",\"size_after\":" << after
             << ",\"accepted\":" << accepted << "}\n";
        flush();
    }

    void attempt(int round, std::size_t attempt_number,
                 std::string_view strategy, std::string_view detail,
                 std::size_t current_size, const Bytes& candidate,
                 const Verdict& verdict, const Condition& baseline,
                 std::string_view decision) {
        char hash_buffer[32];
        std::snprintf(hash_buffer, sizeof(hash_buffer), "%016llx",
                      static_cast<unsigned long long>(fnv1a64(candidate)));

        bool signature_matches =
            std::all_of(verdict.runs.begin(), verdict.runs.end(),
                        [&](const RunResult& run) {
                            return same_signature_as(run, baseline);
                        });
        bool exit_matches =
            std::all_of(verdict.runs.begin(), verdict.runs.end(),
                        [&](const RunResult& run) {
                            return same_exit_as(run, baseline);
                        });

        out_ << "{\"event\":\"attempt\",\"round\":" << round
             << ",\"attempt\":" << attempt_number
             << ",\"strategy\":\"" << json_escape(strategy)
             << "\",\"detail\":\"" << json_escape(detail)
             << "\",\"current_size\":" << current_size
             << ",\"candidate_size\":" << candidate.size()
             << ",\"candidate_fnv1a64\":\"" << hash_buffer
             << "\",\"deterministic\":"
             << (verdict.deterministic ? "true" : "false")
             << ",\"same_signature\":"
             << (signature_matches ? "true" : "false")
             << ",\"same_exit\":"
             << (exit_matches ? "true" : "false")
             << ",\"matches_baseline\":"
             << (verdict.matches_baseline ? "true" : "false")
             << ",\"verdict\":\"" << json_escape(decision)
             << "\",\"runs\":[" << runs_json(verdict.runs) << "]}\n";
        flush();
    }

    void summary(const std::string& report_path, std::size_t original_size,
                 std::size_t minimized_size, std::size_t attempts,
                 std::size_t accepted, bool nondeterministic) {
        out_ << "{\"event\":\"summary\",\"report\":\""
             << json_escape(report_path) << "\",\"original_size\":"
             << original_size << ",\"minimized_size\":" << minimized_size
             << ",\"attempts\":" << attempts << ",\"accepted\":" << accepted
             << ",\"nondeterministic\":"
             << (nondeterministic ? "true" : "false") << "}\n";
        flush();
    }

  private:
    static std::string runs_json(const std::vector<RunResult>& runs) {
        std::string json;
        for (std::size_t i = 0; i < runs.size(); ++i) {
            if (i != 0) {
                json += ',';
            }
            json += run_json(runs[i]);
        }
        return json;
    }

    void flush() {
        out_.flush();
        if (!out_) {
            std::fprintf(stderr, "crash_minimize: failed writing attempt log\n");
            std::exit(1);
        }
    }

    std::ofstream out_;
};

} // namespace

namespace {

class ProcessRunner {
  public:
    ProcessRunner(std::string target, std::string workdir, int timeout_ms)
        : target_(std::move(target)), workdir_(std::move(workdir)),
          timeout_ms_(timeout_ms) {}

    RunResult run(const std::string& input_path) {
        std::string stderr_path =
            (fs::path(workdir_) /
             ("run-" + std::to_string(::getpid()) + "-" +
              std::to_string(++counter_) + ".stderr"))
                .string();

        pid_t pid = ::fork();
        if (pid < 0) {
            std::perror("crash_minimize: fork");
            std::exit(1);
        }

        if (pid == 0) {
            int stdout_fd = ::open("/dev/null", O_WRONLY);
            if (stdout_fd >= 0) {
                ::dup2(stdout_fd, STDOUT_FILENO);
                ::close(stdout_fd);
            }
            int stderr_fd = ::open(stderr_path.c_str(),
                                   O_WRONLY | O_CREAT | O_TRUNC, 0600);
            if (stderr_fd < 0) {
                _exit(127);
            }
            ::dup2(stderr_fd, STDERR_FILENO);
            ::close(stderr_fd);

            ::execl(target_.c_str(), target_.c_str(), input_path.c_str(),
                    static_cast<char*>(nullptr));
            _exit(127);
        }

        int status = 0;
        bool timed_out = false;
        Clock::time_point deadline =
            Clock::now() + std::chrono::milliseconds(timeout_ms_);
        for (;;) {
            pid_t waited = ::waitpid(pid, &status, WNOHANG);
            if (waited == pid) {
                break;
            }
            if (waited < 0) {
                if (errno == EINTR) {
                    continue;
                }
                std::perror("crash_minimize: waitpid");
                ::kill(pid, SIGKILL);
                ::waitpid(pid, &status, 0);
                break;
            }
            if (Clock::now() >= deadline) {
                timed_out = true;
                ::kill(pid, SIGKILL);
                ::waitpid(pid, &status, 0);
                break;
            }
            std::this_thread::sleep_for(std::chrono::milliseconds(1));
        }

        RunResult result;
        result.timed_out = timed_out;
        if (!timed_out) {
            if (WIFEXITED(status)) {
                result.exit_code = WEXITSTATUS(status);
            } else if (WIFSIGNALED(status)) {
                result.term_signal = WTERMSIG(status);
            }
        }

        std::string stderr_text;
        {
            std::ifstream error_file(stderr_path, std::ios::binary);
            std::string chunk;
            while (error_file && stderr_text.size() < kMaxCapturedStderr) {
                std::size_t remaining =
                    kMaxCapturedStderr - stderr_text.size();
                chunk.assign(std::min<std::size_t>(remaining, 8192), '\0');
                error_file.read(chunk.data(),
                                static_cast<std::streamsize>(chunk.size()));
                chunk.resize(static_cast<std::size_t>(error_file.gcount()));
                stderr_text += chunk;
            }
        }
        ::unlink(stderr_path.c_str());

        result.signature = extract_signature(stderr_text, result);
        return result;
    }

  private:
    std::string target_;
    std::string workdir_;
    int timeout_ms_;
    std::size_t counter_ = 0;
};

struct Verdict {
    std::vector<RunResult> runs;
    bool any_crash = false;
    bool all_crash = true;
    bool deterministic = true;
    bool matches_baseline = false;
};

bool same_signature_as(const RunResult& run, const Condition& expected) {
    return run.signature == expected.signature;
}

bool same_exit_as(const RunResult& run, const Condition& expected) {
    return run.exit_code == expected.exit_code &&
           run.term_signal == expected.term_signal &&
           run.timed_out == expected.timed_out;
}

Verdict verify(ProcessRunner& runner, const std::string& input_path,
               int runs, const Condition* expected) {
    Verdict verdict;
    for (int i = 0; i < runs; ++i) {
        RunResult run = runner.run(input_path);
        if (crashed(run)) {
            verdict.any_crash = true;
        } else {
            verdict.all_crash = false;
        }
        if (!verdict.runs.empty() &&
            !same_condition(run, condition_of(verdict.runs.front()))) {
            verdict.deterministic = false;
        }
        verdict.runs.push_back(std::move(run));
    }

    if (expected != nullptr) {
        verdict.matches_baseline =
            verdict.all_crash && verdict.deterministic &&
            std::all_of(verdict.runs.begin(), verdict.runs.end(),
                        [&](const RunResult& run) {
                            return same_condition(run, *expected);
                        });
    }
    return verdict;
}

} // namespace

