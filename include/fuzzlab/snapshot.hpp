#pragma once

#include <cstdint>
#include <filesystem>
#include <map>
#include <optional>
#include <string>
#include <vector>

namespace fuzzlab {

enum class ResultKind {
  Exited,
  Signaled,
  SpawnError,
  Unset,
};

struct RunResult {
  ResultKind kind = ResultKind::Unset;
  int code = 0;

  static RunResult exited(int code);
  static RunResult signaled(int signal);
  static RunResult spawn_error(int error);
};

struct InputFile {
  std::string source;
  std::string relative;
  std::string stored;
  std::string sha256;
  std::uint64_t size = 0;
  std::size_t root = 0;
};

struct InputRoot {
  std::string source;
  std::string stored;
  bool directory = false;
};

struct RunSnapshot {
  std::uint64_t seed = 0;
  std::filesystem::path cwd;
  std::filesystem::path binary_path;
  std::string binary_sha256;
  std::vector<std::string> argv;
  std::map<std::string, std::string> environment;
  std::vector<InputRoot> roots;
  std::vector<InputFile> inputs;
  RunResult result;
};

struct Difference {
  std::string condition;
  std::string recorded;
  std::string current;
};

struct Comparison {
  std::vector<Difference> differences;
  std::vector<std::string> notes;

  [[nodiscard]] bool equal() const { return differences.empty(); }
};

struct ReplayOptions {
  std::optional<std::filesystem::path> binary;
  std::optional<std::uint64_t> seed;
  std::map<std::string, std::string> env_overrides;
  std::vector<std::string> command_override;
  bool has_command_override = false;
  bool check_only = false;
  bool compare_environment = true;
};

std::filesystem::path manifest_path(const std::filesystem::path& snapshot_dir);
void write_snapshot(const std::filesystem::path& snapshot_dir,
                    const RunSnapshot& snapshot);
RunSnapshot read_snapshot(const std::filesystem::path& snapshot_dir);

std::map<std::string, std::string> current_environment();
std::string quote_command(const std::vector<std::string>& argv);
std::string describe_result(const RunResult& result);
std::string describe_differences(const Comparison& comparison);

std::optional<std::uint64_t> seed_from_command(
    const std::vector<std::string>& argv);
std::filesystem::path resolve_executable(const std::string& program,
                                         const std::filesystem::path& base);

Comparison compare_snapshot(const RunSnapshot& snapshot,
                            const std::filesystem::path& snapshot_dir,
                            const ReplayOptions& options);

}  // namespace fuzzlab

