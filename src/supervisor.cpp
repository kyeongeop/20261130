#include "supervisor.hpp"

#include <signal.h>
#include <fcntl.h>
#include <unistd.h>

#include <algorithm>
#include <chrono>
#include <ctime>
#include <filesystem>
#include <iostream>
#include <thread>

namespace covbudget {

namespace fs = std::filesystem;

namespace {

std::atomic<bool> g_stop_requested{false};

extern "C" void handle_stop_signal(int) {
    g_stop_requested.store(true, std::memory_order_relaxed);
}

std::int64_t unix_now() {
    return std::chrono::duration_cast<std::chrono::seconds>(
               std::chrono::system_clock::now().time_since_epoch())
        .count();
}

std::string join(const std::vector<std::string>& parts,
                 const std::string& separator) {
    std::string result;
    for (std::size_t i = 0; i < parts.size(); ++i) {
        if (i) result += separator;
        result += parts[i];
    }
    return result;
}

}  // namespace

void Supervisor::install_signal_handlers() {
    struct sigaction action {};
    action.sa_handler = handle_stop_signal;
    sigemptyset(&action.sa_mask);
    action.sa_flags = 0;
    ::sigaction(SIGINT, &action, nullptr);
    ::sigaction(SIGTERM, &action, nullptr);
    // A second Ctrl-C reverts to the default disposition via the kernel only
    // after this handler sets the flag; the polling loop escalates quickly.
}

bool Supervisor::stop_requested() noexcept {
    return g_stop_requested.load(std::memory_order_relaxed);
}

Supervisor::Supervisor(LabConfig config) : config_(std::move(config)) {}

void Supervisor::prepare_directories() const {
    fs::create_directories(config_.corpus_dir);
    fs::create_directories(config_.artifacts_dir);
    fs::create_directories(config_.checkpoint_dir);

    // Merge a read-only seed corpus into the working corpus up front. libFuzzer
    // would do this itself, but copying keeps resume behavior independent of
    // the seed directory remaining present.
    if (!config_.seed_corpus_dir.empty() &&
        fs::exists(config_.seed_corpus_dir)) {
        for (const auto& entry :
             fs::recursive_directory_iterator(config_.seed_corpus_dir)) {
            if (!entry.is_regular_file()) continue;
            fs::path destination =
                fs::path(config_.corpus_dir) / entry.path().filename();
            std::error_code error;
            fs::copy_file(entry.path(), destination,
                          fs::copy_options::skip_existing, error);
        }
    }
}

std::vector<std::string> Supervisor::build_argv() const {
    std::vector<std::string> argv;
    argv.push_back(config_.fuzzer_binary);

    auto add = [&](const std::string& flag) { argv.push_back(flag); };
    const Budget& budget = config_.budget;
    if (budget.max_total_time_sec) {
        add("-max_total_time=" +
            std::to_string(*budget.max_total_time_sec));
    }
    if (budget.max_executions) {
        add("-runs=" + std::to_string(*budget.max_executions));
    }
    if (budget.rss_limit_mb) {
        add("-rss_limit_mb=" +
            std::to_string(*budget.rss_limit_mb));
    }
    if (budget.input_timeout_sec) {
        add("-timeout=" +
            std::to_string(*budget.input_timeout_sec));
    }
    add("-artifact_prefix=" + config_.artifacts_dir + "/");
    add("-print_final_stats=1");
    add("-print_pcs=0");
    for (const std::string& extra : config_.extra_fuzzer_args) {
        add(extra);
    }
    add(config_.corpus_dir);
    return argv;
}

std::vector<ArtifactRecord> Supervisor::scan_artifacts() const {
    std::vector<ArtifactRecord> artifacts;
    std::error_code error;
    if (!fs::exists(config_.artifacts_dir, error)) return artifacts;
    for (const auto& entry : fs::directory_iterator(
             config_.artifacts_dir, error)) {
        if (!entry.is_regular_file()) continue;
        std::string kind =
            classify_artifact_name(entry.path().filename().string());
        if (kind.empty()) continue;
        artifacts.push_back(
            ArtifactRecord{entry.path().string(), std::move(kind)});
    }
    std::sort(artifacts.begin(), artifacts.end(),
              [](const ArtifactRecord& left, const ArtifactRecord& right) {
                  return left.path < right.path;
              });
    return artifacts;
}

void Supervisor::drain_output(Subprocess& process, bool flush_all) {
    if (pipe_eof_) return;
    bool eof = false;
    while (true) {
        std::string chunk = process.read_available(eof);
        if (!chunk.empty()) {
            if (fuzzer_log_fd_ >= 0) {
                [[maybe_unused]] ssize_t written =
                    ::write(fuzzer_log_fd_, chunk.data(), chunk.size());
            }
            log_buffer_.append(chunk);

            std::size_t newline;
            while ((newline = log_buffer_.find('\n')) !=
                   std::string::npos) {
                std::string line = log_buffer_.substr(0, newline);
                bool parsed = parser_.feed_line(line);
                // Surface only actionable/structured lines on the console to
                // keep the supervisor output bounded; the full stream is on
                // disk in the per-round fuzzer log.
                if (!parsed &&
                    (line.find("ERROR:") != std::string::npos ||
                     line.find("WARNING:") != std::string::npos ||
                     line.find("SUMMARY:") != std::string::npos)) {
                    std::cout << "    " << line << '\n';
                }
                log_buffer_.erase(0, newline + 1);
            }
        }
        if (eof || !flush_all) break;
    }
    if (eof) pipe_eof_ = true;
}

StopReason Supervisor::classify_exit(
    const ProcessExit& exit_status, StopReason budget_reason) const {
    // A budget the supervisor itself enforced (currently coverage stall or an
    // external signal) takes precedence over the raw exit code.
    if (budget_reason != StopReason::Unknown) return budget_reason;

    if (exit_status.signaled) {
        return StopReason::Signaled;
    }
    switch (exit_status.code) {
        case 0:
            // Clean exit means either -max_total_time or -runs was reached.
            if (config_.budget.max_executions &&
                parser_.stats().executions >=
                    *config_.budget.max_executions) {
                return StopReason::ExecutionBudget;
            }
            return StopReason::TimeBudget;
        case 1:
        case 76:  // sanitizer finding / leak
            return StopReason::Crash;
        case 71:
            return StopReason::MemoryBudget;
        case 75:
            return StopReason::InputTimeout;
        case 77:
        case 72:
            // libFuzzer's graceful signal exit.
            return StopReason::Signaled;
        case 127:
            return StopReason::FailedToLaunch;
        default:
            return StopReason::SupervisorError;
    }
}

RoundOutcome Supervisor::run_round(
    Checkpoint& checkpoint, const std::string& checkpoint_path) {
    prepare_directories();
    parser_ = FuzzerLogParser{};
    log_buffer_.clear();
    pipe_eof_ = false;

    std::string log_path = config_.checkpoint_dir +
                           "/round-" +
                           std::to_string(checkpoint.completed_rounds + 1) +
                           "-fuzzer.log";
    fuzzer_log_fd_ =
        ::open(log_path.c_str(),
               O_WRONLY | O_CREAT | O_TRUNC | O_CLOEXEC, 0644);
    std::cout << "[supervisor] fuzzer log: " << log_path << '\n';

    const std::uint64_t round_index = checkpoint.completed_rounds + 1;
    std::cout << "[supervisor] round " << round_index << " budgets: "
              << config_.budget.to_string() << '\n';
    std::cout << "[supervisor] argv: " << join(build_argv(), " ") << '\n';

    RoundOutcome outcome;
    std::int64_t started = unix_now();
    auto start_clock = std::chrono::steady_clock::now();

    Subprocess process;
    try {
        process = Subprocess::spawn(build_argv());
    } catch (const std::exception& error) {
        outcome.reason = StopReason::FailedToLaunch;
        outcome.exit.code = 127;
        outcome.wall_time_sec = 0;
        if (fuzzer_log_fd_ >= 0) {
            ::close(fuzzer_log_fd_);
            fuzzer_log_fd_ = -1;
        }
        return outcome;
    }

    const auto& budget = config_.budget;
    std::uint64_t seen_feature_edges = 0;
    std::optional<std::chrono::steady_clock::time_point> last_coverage;
    StopReason budget_reason = StopReason::Unknown;
    constexpr auto poll_interval = std::chrono::milliseconds(100);

    while (process.running()) {
        auto poll_started = std::chrono::steady_clock::now();
        drain_output(process);

        // Reap first: once libFuzzer exits on its own budget (time/runs/OOM)
        // its exit status is authoritative and must not be overridden by a
        // supervisor-side threshold observed in the same poll.
        if (auto exited = process.try_wait()) {
            drain_output(process, true);
            outcome.exit = *exited;
            break;
        }
        if (!process.running()) break;

        const FuzzerStats& stats = parser_.stats();
        auto now = std::chrono::steady_clock::now();
        std::uint64_t elapsed_sec =
            std::chrono::duration_cast<std::chrono::seconds>(now -
                                                             start_clock)
                .count();

        // Track the most recent moment libFuzzer discovered a new feature
        // edge. Corpus entry counts can shrink during minimization (REDUCE),
        // so feature edges are the reliable coverage-increment signal.
        if (!last_coverage) {
            last_coverage = now;
        } else if (stats.feature_edges > seen_feature_edges) {
            last_coverage = now;
        }
        seen_feature_edges = std::max(seen_feature_edges,
                                      stats.feature_edges);

        if (budget_reason == StopReason::Unknown) {
            if (stop_requested()) {
                budget_reason = StopReason::Signaled;
            } else if (budget.coverage_stall_sec && last_coverage) {
                std::uint64_t quiet_sec =
                    std::chrono::duration_cast<std::chrono::seconds>(
                        now - *last_coverage)
                        .count();
                if (quiet_sec >= *budget.coverage_stall_sec) {
                    budget_reason = StopReason::CoverageStall;
                }
            }
        }

        // Supervisor-side backstop in case the in-fuzzer time limit is
        // unavailable or stalls inside a long-running input.
        if (budget_reason == StopReason::Unknown &&
            budget.max_total_time_sec &&
            elapsed_sec >= *budget.max_total_time_sec + 5) {
            budget_reason = StopReason::TimeBudget;
        }

        if (budget_reason != StopReason::Unknown) {
            std::cout << "[supervisor] budget threshold reached: "
                      << to_string(budget_reason) << ", stopping gracefully\n";
            outcome.exit = process.terminate();
            drain_output(process, true);
            break;
        }
        // Sleep for the remainder of the polling window. When the child kept
        // producing output the read itself consumed time, so recompute.
        auto spent = std::chrono::duration_cast<std::chrono::milliseconds>(
            std::chrono::steady_clock::now() - poll_started);
        if (spent < poll_interval) {
            std::this_thread::sleep_for(poll_interval - spent);
        }
    }

    auto end_clock = std::chrono::steady_clock::now();
    outcome.wall_time_sec =
        std::chrono::duration_cast<std::chrono::seconds>(end_clock -
                                                         start_clock)
            .count();
    outcome.stats = parser_.stats();
    outcome.artifacts = scan_artifacts();
    outcome.reason = classify_exit(outcome.exit, budget_reason);

    RoundRecord record;
    record.round = round_index;
    record.stop_reason = to_string(outcome.reason);
    record.started_unix_sec = started;
    record.ended_unix_sec = unix_now();
    record.wall_time_sec = outcome.wall_time_sec;
    record.exit_code = outcome.exit.code;
    record.stats = outcome.stats;
    record.artifacts = outcome.artifacts;

    checkpoint.fuzzer_binary = config_.fuzzer_binary;
    checkpoint.corpus_dir = config_.corpus_dir;
    checkpoint.artifacts_dir = config_.artifacts_dir;
    checkpoint.completed_rounds = round_index;
    checkpoint.total_executions += outcome.stats.executions;
    checkpoint.total_new_units += outcome.stats.new_units_added;
    checkpoint.total_artifacts += outcome.artifacts.size();
    checkpoint.updated_unix_sec = unix_now();
    checkpoint.rounds.push_back(std::move(record));
    checkpoint_write_atomic(checkpoint_path, checkpoint);

    if (fuzzer_log_fd_ >= 0) {
        ::close(fuzzer_log_fd_);
        fuzzer_log_fd_ = -1;
    }

    std::cout << "[supervisor] round " << round_index
              << " stopped: " << to_string(outcome.reason)
              << " exit=" << outcome.exit.code
              << " execs=" << outcome.stats.executions
              << " corpus=" << outcome.stats.corpus_entries
              << " artifacts=" << outcome.artifacts.size() << '\n';
    return outcome;
}

}  // namespace covbudget
