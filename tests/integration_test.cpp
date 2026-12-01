#include "fuzzlab/common.h"

#include <fcntl.h>
#include <signal.h>
#include <sys/wait.h>
#include <unistd.h>

#include <cstdlib>
#include <filesystem>
#include <fstream>
#include <iostream>
#include <iterator>
#include <set>
#include <stdexcept>
#include <string>
#include <vector>

namespace {

void require(bool condition, const std::string& message) {
  if (!condition) {
    throw std::runtime_error(message);
  }
}

class TemporaryDirectory {
 public:
  TemporaryDirectory() {
    path_ = std::filesystem::temp_directory_path() /
            ("fuzzlab-integration-" + fuzzlab::random_hex(8));
    if (!std::filesystem::create_directories(path_)) {
      throw std::runtime_error("cannot create test directory");
    }
  }
  ~TemporaryDirectory() {
    std::error_code error;
    std::filesystem::remove_all(path_, error);
  }
  const std::filesystem::path& path() const { return path_; }

 private:
  std::filesystem::path path_;
};

struct ProcessResult {
  int status = 0;
  bool signaled = false;
  int signal = 0;
};

ProcessResult run(const std::vector<std::string>& arguments,
                  const std::filesystem::path& output_path) {
  require(!arguments.empty(), "empty process command");
  const pid_t child = ::fork();
  if (child < 0) {
    throw std::runtime_error("fork failed");
  }
  if (child == 0) {
    const int output =
        ::open(output_path.c_str(), O_WRONLY | O_CREAT | O_TRUNC, 0600);
    if (output < 0) {
      ::_exit(125);
    }
    ::dup2(output, STDOUT_FILENO);
    ::dup2(output, STDERR_FILENO);
    if (output > STDERR_FILENO) {
      ::close(output);
    }
    std::vector<char*> argv;
    argv.reserve(arguments.size() + 1U);
    for (const auto& argument : arguments) {
      argv.push_back(const_cast<char*>(argument.c_str()));
    }
    argv.push_back(nullptr);
    ::execv(argv[0], argv.data());
    ::_exit(126);
  }

  int status = 0;
  while (::waitpid(child, &status, 0) < 0) {
    if (errno != EINTR) {
      throw std::runtime_error("waitpid failed");
    }
  }
  ProcessResult result;
  result.status = status;
  result.signaled = WIFSIGNALED(status);
  result.signal = result.signaled ? WTERMSIG(status) : 0;
  return result;
}

pid_t spawn(const std::vector<std::string>& arguments,
            const std::filesystem::path& output_path) {
  require(!arguments.empty(), "empty process command");
  const pid_t child = ::fork();
  if (child < 0) {
    throw std::runtime_error("fork failed");
  }
  if (child == 0) {
    const int output =
        ::open(output_path.c_str(), O_WRONLY | O_CREAT | O_TRUNC, 0600);
    if (output < 0) {
      ::_exit(125);
    }
    ::dup2(output, STDOUT_FILENO);
    ::dup2(output, STDERR_FILENO);
    if (output > STDERR_FILENO) {
      ::close(output);
    }
    std::vector<char*> argv;
    argv.reserve(arguments.size() + 1U);
    for (const auto& argument : arguments) {
      argv.push_back(const_cast<char*>(argument.c_str()));
    }
    argv.push_back(nullptr);
    ::execv(argv[0], argv.data());
    ::_exit(126);
  }
  return child;
}

ProcessResult wait_for(pid_t child) {
  int status = 0;
  while (::waitpid(child, &status, 0) < 0) {
    if (errno != EINTR) {
      throw std::runtime_error("waitpid failed");
    }
  }
  ProcessResult result;
  result.status = status;
  result.signaled = WIFSIGNALED(status);
  result.signal = result.signaled ? WTERMSIG(status) : 0;
  return result;
}

std::string read_text(const std::filesystem::path& path) {
  std::ifstream input(path);
  require(static_cast<bool>(input), "cannot read " + path.string());
  return std::string(std::istreambuf_iterator<char>(input),
                     std::istreambuf_iterator<char>());
}

std::vector<std::string> lines(const std::string& text) {
  std::vector<std::string> result;
  std::size_t begin = 0;
  while (begin < text.size()) {
    const auto end = text.find('\n', begin);
    if (end == std::string::npos) {
      result.push_back(text.substr(begin));
      break;
    }
    result.push_back(text.substr(begin, end - begin));
    begin = end + 1U;
  }
  return result;
}

bool wait_for_lines(const std::filesystem::path& path, std::size_t minimum,
                    std::int64_t timeout_ms) {
  const auto deadline = fuzzlab::now_millis() + timeout_ms;
  while (fuzzlab::now_millis() < deadline) {
    if (std::filesystem::exists(path) && lines(read_text(path)).size() >= minimum) {
      return true;
    }
    fuzzlab::sleep_millis(20);
  }
  return false;
}

int fake_fuzzer(int argc, char** argv) {
  if (argc < 4 || std::string(argv[1]).rfind("-runs=", 0) != 0) {
    return 0;
  }
  const char* log = std::getenv("FUZZLAB_TEST_LOG");
  if (log == nullptr) {
    return 0;
  }
  std::ofstream output(log, std::ios::app);
  output << argv[3] << '\n';
  output.flush();
  if (const char* delay = std::getenv("FUZZLAB_TEST_DELAY_MS");
      delay != nullptr) {
    std::int64_t milliseconds = 0;
    if (fuzzlab::parse_i64(delay, milliseconds)) {
      fuzzlab::sleep_millis(milliseconds);
    }
  }
  return 0;
}

}  // namespace

int main(int argc, char** argv) {
  if (argc > 1) {
    return fake_fuzzer(argc, argv);
  }

  try {
    TemporaryDirectory temporary;
    const std::vector<std::filesystem::path> inputs = {
        temporary.path() / "a", temporary.path() / "b",
        temporary.path() / "c"};
    require(fuzzlab::write_file(inputs[0], "alpha"), "write alpha");
    require(fuzzlab::write_file(inputs[1], "beta"), "write beta");
    require(fuzzlab::write_file(inputs[2], "gamma"), "write gamma");

    const auto lab = std::filesystem::absolute(FUZZLAB_BIN).string();
    const auto test_binary =
        std::filesystem::absolute(FUZZLAB_TEST_BIN).string();
    const auto root = (temporary.path() / "lab").string();
    const auto fuzzer_log = temporary.path() / "fuzzer.log";
    const auto submit_output = temporary.path() / "submit.out";
    const auto crash_output = temporary.path() / "crash.out";
    const auto resume_output = temporary.path() / "resume.out";
    require(::setenv("FUZZLAB_TEST_LOG", fuzzer_log.c_str(), 1) == 0,
            "setenv failed");

    const auto submitted =
        run({lab, "--root", root, "submit", "--runs", "1", "--name", "crash",
             inputs[0].string(), inputs[1].string(), inputs[2].string()},
            submit_output);
    require(!submitted.signaled && WEXITSTATUS(submitted.status) == 0,
            "submit failed: " + read_text(submit_output));
    const auto task_lines = lines(read_text(submit_output));
    require(task_lines.size() == 1U, "submit did not return one task id");
    const auto task_id = task_lines.front();

    const auto crashed =
        run({lab, "--root", root, "serve", "--once", "--fuzzer", test_binary,
             "--crash-after-consume", "1", "--lease-ms", "3000",
             "--heartbeat-ms", "500"},
            crash_output);
    require(crashed.signaled && crashed.signal == SIGKILL,
            "fault injection did not terminate the service");

    const auto resumed =
        run({lab, "--root", root, "serve", "--once", "--fuzzer", test_binary,
             "--lease-ms", "3000", "--heartbeat-ms", "500"},
            resume_output);
    const auto resume_text = read_text(resume_output);
    require(!resumed.signaled && WEXITSTATUS(resumed.status) == 0,
            "resume failed: " + resume_text);
    require(resume_text.find("lost=1") != std::string::npos &&
                resume_text.find("requeued=1") != std::string::npos,
            "startup did not report lost/requeued task: " + resume_text);

    const auto consumed_lines = lines(read_text(fuzzer_log));
    require(consumed_lines.size() == 3U,
            "expected exactly three consumed inputs after recovery");
    const std::set<std::string> unique_consumed(consumed_lines.begin(),
                                                consumed_lines.end());
    require(unique_consumed.size() == 3U,
            "an input was consumed more than once after recovery");
    for (const auto& input : {"/corpus/0", "/corpus/1", "/corpus/2"}) {
      bool found = false;
      for (const auto& line : consumed_lines) {
        found = found || line.find(input) != std::string::npos;
      }
      require(found, std::string("missing consumed input index ") + input);
    }

    const auto status_output = temporary.path() / "status.out";
    const auto status =
        run({lab, "--root", root, "status", "--json"}, status_output);
    require(!status.signaled && WEXITSTATUS(status.status) == 0,
            "status failed");
    const auto status_text = read_text(status_output);
    require(status_text.find("\"state\":\"completed\"") != std::string::npos,
            "task did not complete after recovery: " + status_text);
    require(status_text.find("\"total\":3") != std::string::npos,
            "status lost the immutable batch size");

    const auto resubmit_output = temporary.path() / "resubmit.out";
    const auto resubmitted =
        run({lab, "--root", root, "submit", "--runs", "1",
             inputs[0].string(), inputs[1].string(), inputs[2].string()},
            resubmit_output);
    require(!resubmitted.signaled && WEXITSTATUS(resubmitted.status) == 0,
            "resubmit failed");
    require(lines(read_text(resubmit_output)).front() == task_id,
            "identical batch created a second task");

    const auto progress =
        lines(read_text(std::filesystem::path(root) / "tasks" / task_id /
                        "progress.log"));
    int starts = 0;
    int completions = 0;
    for (const auto& line : progress) {
      starts += line.starts_with("S\t") ? 1 : 0;
      completions += line.starts_with("D\t") ? 1 : 0;
    }
    require(starts == 3 && completions == 3,
            "progress ledger is not exactly-once per input");

    const std::vector<std::filesystem::path> in_flight_inputs = {
        temporary.path() / "d", temporary.path() / "e",
        temporary.path() / "f"};
    require(fuzzlab::write_file(in_flight_inputs[0], "delta"),
            "write delta");
    require(fuzzlab::write_file(in_flight_inputs[1], "epsilon"),
            "write epsilon");
    require(fuzzlab::write_file(in_flight_inputs[2], "zeta"), "write zeta");
    const auto in_flight_log = temporary.path() / "fuzzer-in-flight.log";
    const auto in_flight_submit = temporary.path() / "submit-in-flight.out";
    const auto in_flight_start = temporary.path() / "start-in-flight.out";
    const auto in_flight_resume = temporary.path() / "resume-in-flight.out";
    require(::setenv("FUZZLAB_TEST_LOG", in_flight_log.c_str(), 1) == 0,
            "setenv in-flight log failed");
    require(::setenv("FUZZLAB_TEST_DELAY_MS", "3000", 1) == 0,
            "setenv delay failed");

    const auto in_flight_submitted =
        run({lab, "--root", root, "submit", "--runs", "1", "--name",
             "in-flight", in_flight_inputs[0].string(),
             in_flight_inputs[1].string(), in_flight_inputs[2].string()},
            in_flight_submit);
    require(!in_flight_submitted.signaled &&
                WEXITSTATUS(in_flight_submitted.status) == 0,
            "in-flight submit failed");
    const auto in_flight_task = lines(read_text(in_flight_submit)).front();

    const pid_t running_service =
        spawn({lab, "--root", root, "serve", "--once", "--fuzzer", test_binary,
               "--lease-ms", "3000", "--heartbeat-ms", "500"},
              in_flight_start);
    require(wait_for_lines(in_flight_log, 1U, 3000),
            "fuzzer did not start before timeout");
    require(::kill(running_service, SIGKILL) == 0,
            "cannot kill in-flight service");
    const auto in_flight_crashed = wait_for(running_service);
    require(in_flight_crashed.signaled &&
                in_flight_crashed.signal == SIGKILL,
            "in-flight service did not die from SIGKILL");
    require(::unsetenv("FUZZLAB_TEST_DELAY_MS") == 0,
            "unsetenv delay failed");

    const auto in_flight_resumed =
        run({lab, "--root", root, "serve", "--once", "--fuzzer", test_binary,
             "--lease-ms", "3000", "--heartbeat-ms", "500"},
            in_flight_resume);
    require(!in_flight_resumed.signaled &&
                WEXITSTATUS(in_flight_resumed.status) == 0,
            "in-flight resume failed: " + read_text(in_flight_resume));
    require(read_text(in_flight_resume).find("lost=1") != std::string::npos,
            "in-flight task was not classified as lost");
    const auto in_flight_consumed = lines(read_text(in_flight_log));
    require(in_flight_consumed.size() == 3U,
            "in-flight input was consumed again after recovery");
    const std::set<std::string> in_flight_unique(in_flight_consumed.begin(),
                                                 in_flight_consumed.end());
    require(in_flight_unique.size() == 3U,
            "in-flight batch contained duplicate consumption");
    const auto in_flight_progress =
        lines(read_text(std::filesystem::path(root) / "tasks" /
                        in_flight_task / "progress.log"));
    int in_flight_starts = 0;
    int in_flight_completions = 0;
    for (const auto& line : in_flight_progress) {
      in_flight_starts += line.starts_with("S\t") ? 1 : 0;
      in_flight_completions += line.starts_with("D\t") ? 1 : 0;
    }
    require(in_flight_starts == 3 && in_flight_completions == 2,
            "resume did not skip only the in-flight input");

    std::cout << "integration_test: ok\n";
    return 0;
  } catch (const std::exception& error) {
    std::cerr << "integration_test: " << error.what() << '\n';
    return 1;
  }
}
