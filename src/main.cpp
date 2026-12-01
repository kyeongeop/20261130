#include <cstdlib>
#include <iostream>
#include <string>

#include "archive_reader.h"
#include "common.h"
#include "evidence.h"
#include "ingest.h"
#include "log.h"

namespace fwctl {

namespace {

void print_usage() {
  std::cout
      << "fwctl - firmware inventory and release control\n"
      << '\n'
      << "usage:\n"
      << "  fwctl ingest <firmware-file> [--store DIR] [--segment-size N]\n"
      << "  fwctl retry --case DIR --request FILE [--store DIR]\n"
      << "  fwctl inspect --case DIR\n"
      << "  fwctl list-formats\n"
      << "  fwctl help\n"
      << '\n'
      << "Unknown container formats are not deleted: the original file,\n"
      << "segmented probe results and hashes are preserved as an evidence\n"
      << "case. Fill retry_request.txt with container_type and offset to\n"
      << "retry; failed retries keep every previous artifact.\n";
}

struct GlobalOptions {
  fs::path store = "evidence";
  LogLevel log_level = LogLevel::Info;
};

bool parse_store(int& index, int argc, char** argv, GlobalOptions& options) {
  if (index + 1 >= argc) {
    FWLOG(Error) << "--store requires a directory argument";
    return false;
  }
  options.store = argv[++index];
  return true;
}

int command_ingest(int argc, char** argv, GlobalOptions options) {
  std::string source;
  std::uintmax_t segment_size = kDefaultSegmentSize;
  for (int index = 0; index < argc; ++index) {
    const std::string arg = argv[index];
    if (arg == "--store") {
      if (!parse_store(index, argc, argv, options)) {
        return static_cast<int>(ExitCode::Usage);
      }
    } else if (arg == "--segment-size") {
      if (index + 1 >= argc) {
        FWLOG(Error) << "--segment-size requires a value";
        return static_cast<int>(ExitCode::Usage);
      }
      try {
        segment_size = static_cast<std::uintmax_t>(
            std::stoull(argv[++index], nullptr, 0));
      } catch (...) {
        FWLOG(Error) << "invalid segment size";
        return static_cast<int>(ExitCode::Usage);
      }
    } else if (arg.rfind("--", 0) == 0) {
      FWLOG(Error) << "unknown option: " << arg;
      return static_cast<int>(ExitCode::Usage);
    } else if (source.empty()) {
      source = arg;
    } else {
      FWLOG(Error) << "unexpected argument: " << arg;
      return static_cast<int>(ExitCode::Usage);
    }
  }
  if (source.empty()) {
    FWLOG(Error) << "ingest requires a firmware file path";
    return static_cast<int>(ExitCode::Usage);
  }
  CaseStore store(options.store);
  const IngestOutcome outcome =
      ingest_firmware(store, source, segment_size);
  std::cout << outcome.message << '\n';
  if (!outcome.case_dir.empty()) {
    std::cout << "case directory: " << outcome.case_dir << '\n';
  }
  return static_cast<int>(outcome.exit_code);
}

int command_retry(int argc, char** argv, GlobalOptions options) {
  fs::path case_dir;
  fs::path request_path;
  for (int index = 0; index < argc; ++index) {
    const std::string arg = argv[index];
    if (arg == "--case") {
      if (index + 1 >= argc) {
        FWLOG(Error) << "--case requires a directory";
        return static_cast<int>(ExitCode::Usage);
      }
      case_dir = argv[++index];
    } else if (arg == "--request") {
      if (index + 1 >= argc) {
        FWLOG(Error) << "--request requires a file";
        return static_cast<int>(ExitCode::Usage);
      }
      request_path = argv[++index];
    } else if (arg == "--store") {
      if (!parse_store(index, argc, argv, options)) {
        return static_cast<int>(ExitCode::Usage);
      }
    } else {
      FWLOG(Error) << "unknown option: " << arg;
      return static_cast<int>(ExitCode::Usage);
    }
  }
  if (case_dir.empty() || request_path.empty()) {
    FWLOG(Error) << "retry requires --case DIR --request FILE";
    return static_cast<int>(ExitCode::Usage);
  }
  CaseStore store(options.store);
  const RetryOutcome outcome = retry_case(store, case_dir, request_path);
  std::cout << outcome.message << '\n';
  if (!outcome.attempt_dir.empty()) {
    std::cout << "attempt directory: " << outcome.attempt_dir << '\n';
  }
  return static_cast<int>(outcome.exit_code);
}

int command_inspect(int argc, char** argv) {
  fs::path case_dir;
  for (int index = 0; index < argc; ++index) {
    const std::string arg = argv[index];
    if (arg == "--case") {
      if (index + 1 >= argc) {
        FWLOG(Error) << "--case requires a directory";
        return static_cast<int>(ExitCode::Usage);
      }
      case_dir = argv[++index];
    } else {
      FWLOG(Error) << "unknown option: " << arg;
      return static_cast<int>(ExitCode::Usage);
    }
  }
  if (case_dir.empty()) {
    FWLOG(Error) << "inspect requires --case DIR";
    return static_cast<int>(ExitCode::Usage);
  }
  CaseStore store("evidence");
  std::string error;
  const auto manifest = store.read_manifest(case_dir, &error);
  if (!manifest) {
    FWLOG(Error) << error;
    return static_cast<int>(ExitCode::NotFound);
  }
  std::cout << render_case_summary(*manifest);
  return static_cast<int>(ExitCode::Ok);
}

int command_list_formats() {
  for (const auto& format : supported_formats()) {
    std::cout << format.name << '\t' << format.description << '\n';
  }
  return static_cast<int>(ExitCode::Ok);
}

}  // namespace

}  // namespace fwctl

int main(int argc, char** argv) {
  if (argc < 2) {
    fwctl::print_usage();
    return static_cast<int>(fwctl::ExitCode::Usage);
  }
  fwctl::GlobalOptions globals;
  const std::string command = argv[1];
  if (command == "help" || command == "--help" || command == "-h") {
    fwctl::print_usage();
    return static_cast<int>(fwctl::ExitCode::Ok);
  }
  if (command == "ingest") {
    return fwctl::command_ingest(argc - 2, argv + 2, globals);
  }
  if (command == "retry") {
    return fwctl::command_retry(argc - 2, argv + 2, globals);
  }
  if (command == "inspect") {
    return fwctl::command_inspect(argc - 2, argv + 2);
  }
  if (command == "list-formats") {
    return fwctl::command_list_formats();
  }
  ::fwctl::log_message(::fwctl::LogLevel::Error,
                       "unknown command: " + command);
  fwctl::print_usage();
  return static_cast<int>(fwctl::ExitCode::Usage);
}
