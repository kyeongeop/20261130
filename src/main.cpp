#include "fuzzlab/common.h"
#include "fuzzlab/recovery.h"
#include "fuzzlab/runner.h"
#include "fuzzlab/store.h"

#include <unistd.h>

#include <algorithm>
#include <atomic>
#include <csignal>
#include <cstdlib>
#include <filesystem>
#include <iostream>
#include <map>
#include <sstream>
#include <string>
#include <vector>

namespace {

std::atomic<bool> g_stopping{false};

void handle_signal(int) { g_stopping.store(true); }

struct Options {
  std::filesystem::path root = "fuzzlab-data";
  std::string command;
  std::vector<std::string> arguments;
};

void print_usage() {
  std::cout
      << "fuzzlab - local libFuzzer task lab with crash recovery\n\n"
      << "Usage: fuzzlab [--root DIR] <command> [options]\n\n"
      << "Commands:\n"
      << "  init                         initialize a lab directory\n"
      << "  submit [--name N] [--runs N] <file-or-dir>...\n"
      << "                               enqueue one immutable input batch\n"
      << "  serve [--once] [--fuzzer PATH] [--lease-ms N] [--heartbeat-ms N]\n"
      << "        [--crash-after-consume N]\n"
      << "                               recover state and process queue\n"
      << "  recover [--json]             classify and requeue lost tasks\n"
      << "  status [--json]              show task lease and progress state\n\n"
      << "The default root is $FUZZLAB_HOME or ./fuzzlab-data.\n";
}

Options parse_options(int argc, char** argv) {
  Options options;
  if (const char* environment_root = std::getenv("FUZZLAB_HOME");
      environment_root != nullptr && *environment_root != '\0') {
    options.root = environment_root;
  }
  int index = 1;
  while (index < argc && std::string(argv[index]) == "--root") {
    if (index + 1 >= argc) {
      throw fuzzlab::LabError("--root requires a value");
    }
    options.root = argv[index + 1];
    index += 2;
  }
  if (index >= argc) {
    return options;
  }
  options.command = argv[index++];
  while (index < argc) {
    options.arguments.emplace_back(argv[index++]);
  }
  return options;
}

std::vector<std::filesystem::path> expand_inputs(
    const std::vector<std::string>& arguments) {
  std::vector<std::filesystem::path> paths;
  std::error_code error;
  for (const auto& argument : arguments) {
    const std::filesystem::path path(argument);
    if (std::filesystem::is_directory(path, error)) {
      std::vector<std::filesystem::path> directory_files;
      for (const auto& entry :
           std::filesystem::recursive_directory_iterator(path, error)) {
        if (error) {
          break;
        }
        if (entry.is_regular_file()) {
          directory_files.push_back(entry.path());
        }
      }
      std::sort(directory_files.begin(), directory_files.end());
      paths.insert(paths.end(), directory_files.begin(), directory_files.end());
    } else if (std::filesystem::is_regular_file(path, error)) {
      paths.push_back(path);
    } else {
      throw fuzzlab::LabError("input does not exist: " + path.string());
    }
  }
  if (paths.empty()) {
    throw fuzzlab::LabError("no regular input files found");
  }
  return paths;
}

std::string recovery_json(const fuzzlab::RecoveryReport& report) {
  std::ostringstream output;
  output << "{\"recovery\":{\"running\":" << report.counts.running
         << ",\"lost\":" << report.counts.lost
         << ",\"completed\":" << report.counts.completed
         << ",\"queued\":" << report.counts.queued
         << ",\"failed\":" << report.counts.failed
         << ",\"requeued\":" << report.counts.requeued << "},\"ids\":[";
  for (std::size_t index = 0; index < report.requeued_ids.size(); ++index) {
    if (index != 0U) {
      output << ',';
    }
    output << '"' << fuzzlab::json_escape(report.requeued_ids[index]) << '"';
  }
  output << "]}";
  return output.str();
}

void print_recovery(const fuzzlab::RecoveryReport& report, bool json) {
  if (json) {
    std::cout << recovery_json(report) << '\n';
    return;
  }
  std::cout << "recovery running=" << report.counts.running
            << " lost=" << report.counts.lost
            << " completed=" << report.counts.completed
            << " queued=" << report.counts.queued
            << " failed=" << report.counts.failed
            << " requeued=" << report.counts.requeued << '\n';
  for (const auto& id : report.requeued_ids) {
    std::cout << "requeued " << id << '\n';
  }
}

void print_status(const fuzzlab::LabStore& store, bool json) {
  const auto tasks = store.list_tasks();
  std::map<std::string, int> counts;
  for (const auto& task : tasks) {
    ++counts[fuzzlab::to_string(task.state)];
  }
  if (json) {
    std::cout << "{\"tasks\":[";
    bool first = true;
    for (const auto& task : tasks) {
      if (!first) {
        std::cout << ',';
      }
      first = false;
      std::cout << "{\"id\":\"" << fuzzlab::json_escape(task.id)
                << "\",\"state\":\"" << fuzzlab::to_string(task.state)
                << "\",\"name\":\"" << fuzzlab::json_escape(task.name)
                << "\",\"attempt\":" << task.attempt
                << ",\"processed\":" << task.processed_count
                << ",\"total\":" << task.input_count
                << ",\"findings\":" << task.findings
                << ",\"heartbeat_ms\":" << task.heartbeat_ms
                << ",\"lease_until_ms\":" << task.lease_until_ms
                << ",\"owner_pid\":" << task.owner.pid
                << ",\"last_error\":\""
                << fuzzlab::json_escape(task.last_error) << "\"}";
    }
    std::cout << "],\"counts\":{";
    bool first_count = true;
    for (const auto& [state, count] : counts) {
      if (!first_count) {
        std::cout << ',';
      }
      first_count = false;
      std::cout << '"' << fuzzlab::json_escape(state) << "\":" << count;
    }
    std::cout << "}}\n";
    return;
  }
  std::cout << "TASK ID                         STATE      ATTEMPT  PROGRESS  "
               "FINDINGS  PID\n";
  for (const auto& task : tasks) {
    std::cout << task.id << "  " << fuzzlab::to_string(task.state)
              << std::string(task.state == fuzzlab::TaskState::Running ? 5U : 7U,
                             ' ')
              << task.attempt << "        " << task.processed_count << "/"
              << task.input_count << "       " << task.findings << "         "
              << task.owner.pid << '\n';
  }
  if (tasks.empty()) {
    std::cout << "(no tasks)\n";
  }
}

}  // namespace

int main(int argc, char** argv) {
  try {
    const auto options = parse_options(argc, argv);
    if (options.command.empty() || options.command == "help" ||
        options.command == "--help" || options.command == "-h") {
      print_usage();
      return options.command.empty() ? 1 : 0;
    }
    if (options.command == "version" || options.command == "--version") {
      std::cout << "fuzzlab 0.1.0\n";
      return 0;
    }

    fuzzlab::LabStore store(options.root);
    store.initialize();

    if (options.command == "init") {
      std::cout << "initialized " << store.root().string() << '\n';
      return 0;
    }

    if (options.command == "submit") {
      std::string name = "batch";
      int runs = 10;
      std::vector<std::string> input_arguments;
      bool positional_only = false;
      for (std::size_t index = 0; index < options.arguments.size(); ++index) {
        const auto& argument = options.arguments[index];
        if (!positional_only && argument == "--") {
          positional_only = true;
        } else if (!positional_only && argument == "--name") {
          if (++index >= options.arguments.size()) {
            throw fuzzlab::LabError("--name requires a value");
          }
          name = options.arguments[index];
        } else if (!positional_only && argument == "--runs") {
          if (++index >= options.arguments.size()) {
            throw fuzzlab::LabError("--runs requires a value");
          }
          std::int64_t parsed = 0;
          if (!fuzzlab::parse_i64(options.arguments[index], parsed) ||
              parsed <= 0 || parsed > 100000000) {
            throw fuzzlab::LabError("invalid --runs value");
          }
          runs = static_cast<int>(parsed);
        } else if (!positional_only && argument.starts_with("--")) {
          throw fuzzlab::LabError("unknown submit option: " + argument);
        } else {
          input_arguments.push_back(argument);
        }
      }
      std::vector<fuzzlab::BatchInput> inputs;
      for (const auto& path : expand_inputs(input_arguments)) {
        inputs.push_back({path.filename().string(), path});
      }
      std::cout << store.submit(name, inputs, runs) << '\n';
      return 0;
    }

    if (options.command == "status") {
      const bool json = options.arguments.size() == 1U &&
                        options.arguments.front() == "--json";
      if (!options.arguments.empty() && !json) {
        throw fuzzlab::LabError("usage: status [--json]");
      }
      print_status(store, json);
      return 0;
    }

    if (options.command == "recover") {
      const bool json = options.arguments.size() == 1U &&
                        options.arguments.front() == "--json";
      if (!options.arguments.empty() && !json) {
        throw fuzzlab::LabError("usage: recover [--json]");
      }
      fuzzlab::FileLock service_lock(store.service_lock_path(), true);
      if (!service_lock.acquired()) {
        throw fuzzlab::LabError(
            "a live service owns this lab; use its startup recovery");
      }
      const auto report = fuzzlab::recover_tasks(store, fuzzlab::now_millis());
      print_recovery(report, json);
      return 0;
    }

    if (options.command == "serve") {
      fuzzlab::RunnerOptions runner_options;
#ifdef FUZZLAB_DEFAULT_FUZZER
      runner_options.fuzzer = FUZZLAB_DEFAULT_FUZZER;
#else
      runner_options.fuzzer = "build/fuzz_target";
#endif
      bool once = false;
      for (std::size_t index = 0; index < options.arguments.size(); ++index) {
        const auto& argument = options.arguments[index];
        if (argument == "--once") {
          once = true;
        } else if (argument == "--fuzzer") {
          if (++index >= options.arguments.size()) {
            throw fuzzlab::LabError("--fuzzer requires a path");
          }
          runner_options.fuzzer = options.arguments[index];
        } else if (argument == "--lease-ms") {
          if (++index >= options.arguments.size()) {
            throw fuzzlab::LabError("--lease-ms requires a value");
          }
          std::int64_t parsed = 0;
          if (!fuzzlab::parse_i64(options.arguments[index], parsed) ||
              parsed < 300) {
            throw fuzzlab::LabError("--lease-ms must be at least 300");
          }
          runner_options.lease_ms = parsed;
        } else if (argument == "--heartbeat-ms") {
          if (++index >= options.arguments.size()) {
            throw fuzzlab::LabError("--heartbeat-ms requires a value");
          }
          std::int64_t parsed = 0;
          if (!fuzzlab::parse_i64(options.arguments[index], parsed) ||
              parsed < 50) {
            throw fuzzlab::LabError("--heartbeat-ms must be at least 50");
          }
          runner_options.heartbeat_ms = parsed;
        } else if (argument == "--crash-after-consume") {
          if (++index >= options.arguments.size()) {
            throw fuzzlab::LabError("--crash-after-consume requires a value");
          }
          std::int64_t parsed = 0;
          if (!fuzzlab::parse_i64(options.arguments[index], parsed) ||
              parsed < 0) {
            throw fuzzlab::LabError("invalid --crash-after-consume value");
          }
          runner_options.crash_after_consume = static_cast<int>(parsed);
        } else {
          throw fuzzlab::LabError("unknown serve option: " + argument);
        }
      }
      if (runner_options.heartbeat_ms * 2 > runner_options.lease_ms) {
        throw fuzzlab::LabError(
            "heartbeat interval must be no more than half the lease");
      }
      if (runner_options.fuzzer.empty() ||
          ::access(runner_options.fuzzer.c_str(), X_OK) != 0) {
        throw fuzzlab::LabError("fuzzer is not executable: " +
                                runner_options.fuzzer.string());
      }

      fuzzlab::FileLock service_lock(store.service_lock_path(), true);
      if (!service_lock.acquired()) {
        std::cerr << "another service already owns " << store.root().string()
                  << '\n';
        return 2;
      }
      std::signal(SIGINT, handle_signal);
      std::signal(SIGTERM, handle_signal);
      const auto identity = fuzzlab::current_process_identity();
      fuzzlab::HeartbeatLoop heartbeat(store, identity,
                                       runner_options.lease_ms,
                                       runner_options.heartbeat_ms);
      heartbeat.start();
      const auto report = fuzzlab::recover_tasks(store, fuzzlab::now_millis());
      print_recovery(report, false);

      int exit_code = 0;
      while (!g_stopping.load()) {
        const auto next = fuzzlab::next_queued_task(store);
        if (!next) {
          if (once) {
            break;
          }
          fuzzlab::sleep_millis(200);
          continue;
        }
        const auto result =
            fuzzlab::run_task(store, next->id, identity, runner_options,
                              heartbeat);
        if (!result.error.empty()) {
          std::cerr << result.task_id << ": " << result.error << '\n';
          exit_code = 1;
        } else {
          std::cout << (result.completed ? "completed " : "processed ")
                    << result.task_id << " consumed=" << result.consumed
                    << " skipped=" << result.skipped
                    << " findings=" << result.findings << '\n';
        }
        if (once) {
          break;
        }
      }
      heartbeat.stop();
      return exit_code;
    }

    throw fuzzlab::LabError("unknown command: " + options.command);
  } catch (const std::exception& error) {
    std::cerr << "fuzzlab: " << error.what() << '\n';
    return 1;
  }
}
