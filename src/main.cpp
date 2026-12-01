#include "fuzzlab/process.hpp"
#include "fuzzlab/record.hpp"
#include "fuzzlab/replay.hpp"
#include "fuzzlab/snapshot.hpp"

#include <charconv>
#include <cstdlib>
#include <iostream>
#include <optional>
#include <stdexcept>
#include <string>
#include <string_view>
#include <vector>

namespace {

class UsageError : public std::runtime_error {
 public:
  using std::runtime_error::runtime_error;
};

void print_usage(std::ostream& output) {
  output
      << "fuzzlab - deterministic fuzzing run snapshots\n"
      << "\n"
      << "Usage:\n"
      << "  fuzzlab record -o DIR [--seed N] [--input PATH]...\n"
      << "                  [--env NAME=VALUE]... -- COMMAND [ARG]...\n"
      << "  fuzzlab replay DIR [--binary PATH] [--seed N]\n"
      << "                  [--env NAME=VALUE]... [--no-env-check]\n"
      << "                  [--check-only] [-- COMMAND [ARG]...]\n"
      << "  fuzzlab inspect DIR\n"
      << "\n"
      << "Replay exits 0 when conditions and results match, 2 when conditions\n"
      << "differ, and 3 when the replayed result differs. Differences are\n"
      << "printed before replay continues.\n";
}

std::uint64_t parse_uint64(const std::string& text,
                           std::string_view option_name) {
  std::uint64_t value = 0;
  const auto result =
      std::from_chars(text.data(), text.data() + text.size(), value, 10);
  if (text.empty() || result.ec != std::errc{} ||
      result.ptr != text.data() + text.size()) {
    throw UsageError("invalid value for " + std::string(option_name) + ": " +
                     text);
  }
  return value;
}

std::map<std::string, std::string> parse_environment_assignment(
    const std::string& assignment) {
  const auto separator = assignment.find('=');
  if (separator == std::string::npos || separator == 0) {
    throw UsageError("--env requires NAME=VALUE");
  }
  return {{assignment.substr(0, separator), assignment.substr(separator + 1)}};
}

std::string require_value(int& index, int argc, char** argv,
                          std::string_view option) {
  if (index + 1 >= argc) {
    throw UsageError("missing value for " + std::string(option));
  }
  return argv[++index];
}

int process_status(const fuzzlab::RunResult& result) {
  switch (result.kind) {
    case fuzzlab::ResultKind::Exited:
      return result.code;
    case fuzzlab::ResultKind::Signaled:
      return 128 + result.code;
    case fuzzlab::ResultKind::SpawnError:
      return 127;
    case fuzzlab::ResultKind::Unset:
      return 1;
  }
  return 1;
}

int run_record(int argc, char** argv) {
  fuzzlab::RecordOptions options;
  std::optional<std::uint64_t> requested_seed;
  bool command_separator = false;
  for (int index = 2; index < argc; ++index) {
    const std::string argument = argv[index];
    if (argument == "--") {
      options.command.assign(argv + index + 1, argv + argc);
      command_separator = true;
      break;
    }
    if (argument == "-h" || argument == "--help") {
      print_usage(std::cout);
      return 0;
    }
    if (argument == "-o" || argument == "--snapshot") {
      options.snapshot_dir = require_value(index, argc, argv, argument);
    } else if (argument == "--seed") {
      requested_seed =
          parse_uint64(require_value(index, argc, argv, argument), "--seed");
    } else if (argument == "--input") {
      options.inputs.emplace_back(require_value(index, argc, argv, argument));
    } else if (argument == "--env") {
      const auto assignment =
          parse_environment_assignment(require_value(index, argc, argv, argument));
      options.env_overrides.insert_or_assign(assignment.begin()->first,
                                             assignment.begin()->second);
    } else {
      throw UsageError("unknown record option: " + argument +
                       " (put the target command after --)");
    }
  }
  if (options.snapshot_dir.empty()) {
    throw UsageError("record requires -o DIR or --snapshot DIR");
  }
  if (!command_separator || options.command.empty()) {
    throw UsageError("record requires -- followed by a command");
  }

  const auto command_seed = fuzzlab::seed_from_command(options.command);
  options.seed = requested_seed.value_or(command_seed.value_or(0));
  if (requested_seed && command_seed && *requested_seed != *command_seed) {
    throw UsageError("--seed does not match the -seed= command argument");
  }

  auto snapshot = fuzzlab::record_snapshot(options);
  std::cout << "Snapshot: " << options.snapshot_dir.string() << '\n'
            << "Binary: " << snapshot.binary_path.string() << '\n'
            << "Binary SHA-256: " << snapshot.binary_sha256 << '\n'
            << "Command: " << fuzzlab::quote_command(snapshot.argv) << '\n'
            << "Random seed: " << snapshot.seed << '\n'
            << "Environment variables: " << snapshot.environment.size() << '\n'
            << "Input files: " << snapshot.inputs.size() << " in "
            << snapshot.roots.size() << " root(s)\n";

  snapshot.result = fuzzlab::execute_process(
      snapshot.binary_path, snapshot.argv, snapshot.environment, snapshot.cwd);
  fuzzlab::write_snapshot(options.snapshot_dir, snapshot);
  std::cout << "Recorded result: "
            << fuzzlab::describe_result(snapshot.result) << '\n';
  return process_status(snapshot.result);
}

int run_replay(int argc, char** argv) {
  if (argc < 3) {
    throw UsageError("replay requires a snapshot directory");
  }
  fuzzlab::ReplayOptions options;
  std::filesystem::path snapshot_dir = argv[2];
  bool have_snapshot = false;
  for (int index = 2; index < argc; ++index) {
    const std::string argument = argv[index];
    if (argument == "--") {
      options.command_override.assign(argv + index + 1, argv + argc);
      options.has_command_override = true;
      break;
    }
    if (argument == "-h" || argument == "--help") {
      print_usage(std::cout);
      return 0;
    }
    if (argument == "--binary") {
      options.binary =
          require_value(index, argc, argv, argument);
    } else if (argument == "--seed") {
      options.seed =
          parse_uint64(require_value(index, argc, argv, argument), "--seed");
    } else if (argument == "--env") {
      const auto assignment =
          parse_environment_assignment(require_value(index, argc, argv, argument));
      options.env_overrides.insert_or_assign(assignment.begin()->first,
                                             assignment.begin()->second);
    } else if (argument == "--no-env-check") {
      options.compare_environment = false;
    } else if (argument == "--check-only") {
      options.check_only = true;
    } else if (!argument.empty() && argument.front() == '-') {
      throw UsageError("unknown replay option: " + argument);
    } else if (!have_snapshot) {
      snapshot_dir = argument;
      have_snapshot = true;
    } else {
      throw UsageError("unexpected replay argument: " + argument);
    }
  }
  if (!have_snapshot) {
    throw UsageError("replay requires a snapshot directory");
  }

  const auto snapshot = fuzzlab::read_snapshot(snapshot_dir);
  std::cout << "Snapshot: " << snapshot_dir.string() << '\n'
            << "Recorded binary: " << snapshot.binary_path.string() << '\n'
            << "Recorded command: " << fuzzlab::quote_command(snapshot.argv)
            << '\n'
            << "Recorded seed: " << snapshot.seed << '\n';

  auto comparison =
      fuzzlab::compare_snapshot(snapshot, snapshot_dir, options);
  std::cout << fuzzlab::describe_differences(comparison);
  if (options.check_only) {
    std::cout << "Check only: replay was not executed.\n";
    return comparison.equal() ? 0 : 2;
  }
  std::cout << (comparison.equal()
                    ? "Conditions match; executing recorded run.\n"
                    : "Conditions differ; replay continues with the selected "
                      "snapshot values.\n");

  const auto prepared =
      fuzzlab::prepare_replay(snapshot, snapshot_dir, options);
  std::cout << "Replay binary: " << prepared.executable.string() << '\n'
            << "Replay command: " << fuzzlab::quote_command(prepared.argv)
            << '\n'
            << "Replay seed: "
            << fuzzlab::effective_seed(snapshot, options) << '\n';

  const auto result = fuzzlab::execute_process(
      prepared.executable, prepared.argv, prepared.environment, prepared.cwd);
  std::cout << "Replay result: " << fuzzlab::describe_result(result) << '\n';

  bool result_matches = false;
  if (snapshot.result.kind == fuzzlab::ResultKind::Unset) {
    std::cout << "Recorded result was not set; result comparison skipped.\n";
    result_matches = true;
  } else if (snapshot.result.kind == result.kind &&
             snapshot.result.code == result.code) {
    std::cout << "Replay result matches the recorded result.\n";
    result_matches = true;
  } else {
    std::cout << "[DIFFERENT] result\n"
              << "  recorded: " << fuzzlab::describe_result(snapshot.result)
              << '\n'
              << "  current:  " << fuzzlab::describe_result(result) << '\n';
  }

  if (!comparison.equal()) {
    return 2;
  }
  return result_matches ? 0 : 3;
}

int run_inspect(int argc, char** argv) {
  if (argc != 3) {
    throw UsageError("inspect requires exactly one snapshot directory");
  }
  if (std::string_view(argv[2]) == "-h" ||
      std::string_view(argv[2]) == "--help") {
    print_usage(std::cout);
    return 0;
  }
  const std::filesystem::path snapshot_dir = argv[2];
  const auto snapshot = fuzzlab::read_snapshot(snapshot_dir);
  std::cout << "Snapshot: " << snapshot_dir.string() << '\n'
            << "Seed: " << snapshot.seed << '\n'
            << "Working directory: " << snapshot.cwd.string() << '\n'
            << "Binary: " << snapshot.binary_path.string() << '\n'
            << "Binary SHA-256: " << snapshot.binary_sha256 << '\n'
            << "Command: " << fuzzlab::quote_command(snapshot.argv) << '\n'
            << "Environment variables: " << snapshot.environment.size() << '\n'
            << "Input roots: " << snapshot.roots.size() << '\n';
  for (std::size_t index = 0; index < snapshot.roots.size(); ++index) {
    const auto& root = snapshot.roots[index];
    std::cout << "  root[" << index << "] "
              << (root.directory ? "directory " : "file ") << root.source
              << " -> " << root.stored << '\n';
  }
  std::cout << "Input files: " << snapshot.inputs.size() << '\n';
  for (std::size_t index = 0; index < snapshot.inputs.size(); ++index) {
    const auto& input = snapshot.inputs[index];
    std::cout << "  input[" << index << "] " << input.source << " ("
              << input.size << " bytes) " << input.sha256 << '\n';
  }
  std::cout << "Result: " << fuzzlab::describe_result(snapshot.result) << '\n';
  return 0;
}

}  // namespace

int main(int argc, char** argv) {
  try {
    if (argc < 2) {
      print_usage(std::cerr);
      return 1;
    }
    const std::string command = argv[1];
    if (command == "-h" || command == "--help" || command == "help") {
      print_usage(std::cout);
      return 0;
    }
    if (command == "record") {
      return run_record(argc, argv);
    }
    if (command == "replay") {
      return run_replay(argc, argv);
    }
    if (command == "inspect") {
      return run_inspect(argc, argv);
    }
    throw UsageError("unknown command: " + command);
  } catch (const UsageError& error) {
    std::cerr << "error: " << error.what() << "\n\n";
    print_usage(std::cerr);
    return 1;
  } catch (const std::exception& error) {
    std::cerr << "error: " << error.what() << '\n';
    return 1;
  }
}
