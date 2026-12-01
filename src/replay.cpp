#include "fuzzlab/replay.hpp"

#include "fuzzlab/sha256.hpp"

#include <algorithm>
#include <map>
#include <optional>
#include <sstream>
#include <stdexcept>
#include <system_error>

namespace fuzzlab {
namespace {

std::filesystem::path normalize_path(const std::filesystem::path& path,
                                     const std::filesystem::path& base) {
  auto result = path.is_absolute() ? path : base / path;
  result = result.lexically_normal();
  std::error_code error;
  if (std::filesystem::exists(result, error) && !error) {
    const auto canonical = std::filesystem::weakly_canonical(result, error);
    if (!error) {
      return canonical;
    }
  }
  return result;
}

std::filesystem::path try_resolve(const std::string& program,
                                  const std::filesystem::path& base) {
  try {
    return resolve_executable(program, base);
  } catch (const std::exception&) {
    return normalize_path(program, base);
  }
}

std::filesystem::path candidate_binary(const RunSnapshot& snapshot,
                                       const ReplayOptions& options) {
  if (options.binary) {
    std::error_code error;
    const auto cwd = std::filesystem::current_path(error);
    return normalize_path(*options.binary, error ? snapshot.cwd : cwd);
  }
  if (options.has_command_override && !options.command_override.empty()) {
    return try_resolve(options.command_override.front(), snapshot.cwd);
  }
  return snapshot.binary_path;
}

std::string hash_or_error(const std::filesystem::path& path) {
  std::error_code error;
  const auto status = std::filesystem::symlink_status(path, error);
  if (error || !std::filesystem::exists(status)) {
    return "<missing>";
  }
  if (std::filesystem::is_symlink(status)) {
    return "<symbolic link>";
  }
  if (!std::filesystem::is_regular_file(status)) {
    return "<not a regular file>";
  }
  try {
    return sha256_file(path);
  } catch (const std::exception& failure) {
    return std::string("<unreadable: ") + failure.what() + ">";
  }
}

std::map<std::string, std::filesystem::path> scan_directory(
    const std::filesystem::path& root) {
  std::map<std::string, std::filesystem::path> files;
  std::error_code error;
  std::filesystem::recursive_directory_iterator iterator(
      root, std::filesystem::directory_options::none, error);
  if (error) {
    throw std::runtime_error("cannot enumerate " + root.string() + ": " +
                             error.message());
  }
  const std::filesystem::recursive_directory_iterator end;
  while (iterator != end) {
    const auto status = iterator->symlink_status(error);
    if (error) {
      throw std::runtime_error("cannot inspect " + iterator->path().string() +
                               ": " + error.message());
    }
    if (std::filesystem::is_symlink(status)) {
      throw std::runtime_error("symbolic link in input directory: " +
                               iterator->path().string());
    }
    if (std::filesystem::is_regular_file(status)) {
      files.emplace(iterator->path().lexically_relative(root).generic_string(),
                    iterator->path());
    } else if (!std::filesystem::is_directory(status)) {
      throw std::runtime_error("unsupported file type in input directory: " +
                               iterator->path().string());
    }
    iterator.increment(error);
    if (error) {
      throw std::runtime_error("cannot enumerate input directory: " +
                               error.message());
    }
  }
  return files;
}

void compare_environment(const RunSnapshot& snapshot,
                         const ReplayOptions& options,
                         Comparison& comparison) {
  auto recorded = snapshot.environment;
  recorded.erase("FUZZLAB_SEED");
  const auto recorded_seed_env = snapshot.environment.find("FUZZLAB_SEED");
  if (recorded_seed_env != snapshot.environment.end() &&
      recorded_seed_env->second != std::to_string(snapshot.seed)) {
    comparison.differences.push_back(
        {"environment.FUZZLAB_SEED", recorded_seed_env->second,
         std::to_string(snapshot.seed)});
  }

  auto current = current_environment();
  for (const auto& [name, value] : options.env_overrides) {
    current[name] = value;
  }
  current.erase("FUZZLAB_SEED");

  auto recorded_iterator = recorded.begin();
  auto current_iterator = current.begin();
  while (recorded_iterator != recorded.end() ||
         current_iterator != current.end()) {
    if (current_iterator == current.end() ||
        (recorded_iterator != recorded.end() &&
         recorded_iterator->first < current_iterator->first)) {
      comparison.differences.push_back(
          {"environment." + recorded_iterator->first,
           recorded_iterator->second, "<absent>"});
      ++recorded_iterator;
      continue;
    }
    if (recorded_iterator == recorded.end() ||
        current_iterator->first < recorded_iterator->first) {
      comparison.differences.push_back(
          {"environment." + current_iterator->first, "<absent>",
           current_iterator->second});
      ++current_iterator;
      continue;
    }
    if (recorded_iterator->second != current_iterator->second) {
      comparison.differences.push_back(
          {"environment." + recorded_iterator->first,
           recorded_iterator->second, current_iterator->second});
    }
    ++recorded_iterator;
    ++current_iterator;
  }
  if (!options.env_overrides.empty()) {
    comparison.notes.push_back(
        "explicit --env values were included in the environment comparison");
  }
}

void compare_inputs(const RunSnapshot& snapshot,
                    const std::filesystem::path& snapshot_dir,
                    Comparison& comparison) {
  for (std::size_t index = 0; index < snapshot.inputs.size(); ++index) {
    const auto& input = snapshot.inputs[index];
    const auto stored = snapshot_dir / input.stored;
    const auto actual = hash_or_error(stored);
    if (actual != input.sha256) {
      comparison.differences.push_back(
          {"snapshot.input[" + std::to_string(index) + "].sha256",
           input.sha256, actual});
    }
  }

  std::map<std::size_t, std::map<std::string, const InputFile*>> recorded_files;
  for (const auto& input : snapshot.inputs) {
    recorded_files[input.root].emplace(input.relative, &input);
  }

  for (std::size_t root_index = 0; root_index < snapshot.roots.size();
       ++root_index) {
    const auto& root = snapshot.roots[root_index];
    const auto source = std::filesystem::path(root.source);
    std::error_code error;
    const auto status = std::filesystem::symlink_status(source, error);
    if (error || !std::filesystem::exists(status)) {
      comparison.differences.push_back(
          {"input.root[" + std::to_string(root_index) + "]",
           root.source, "<missing>"});
      continue;
    }
    if (std::filesystem::is_symlink(status)) {
      comparison.differences.push_back(
          {"input.root[" + std::to_string(root_index) + "]",
           root.source, "<symbolic link>"});
      continue;
    }
    if (root.directory != std::filesystem::is_directory(status)) {
      comparison.differences.push_back(
          {"input.root[" + std::to_string(root_index) + "].type",
           root.directory ? "directory" : "file",
           std::filesystem::is_directory(status) ? "directory" : "file"});
      continue;
    }
    if (!root.directory) {
      const auto recorded = recorded_files[root_index];
      if (recorded.empty()) {
        continue;
      }
      const auto& input = *recorded.begin()->second;
      const auto current = hash_or_error(source);
      if (current != input.sha256) {
        comparison.differences.push_back(
            {"input[" + std::to_string(root_index) + "]." + input.relative,
             input.sha256, current});
      }
      continue;
    }

    std::map<std::string, std::filesystem::path> current_files;
    try {
      current_files = scan_directory(source);
    } catch (const std::exception& failure) {
      comparison.differences.push_back(
          {"input.root[" + std::to_string(root_index) + "]",
           root.source, failure.what()});
      continue;
    }
    for (const auto& [relative, input] : recorded_files[root_index]) {
      const auto current = current_files.find(relative);
      if (current == current_files.end()) {
        comparison.differences.push_back(
            {"input[" + std::to_string(root_index) + "]." + relative,
             "present", "<missing>"});
      } else {
        const auto current_hash = hash_or_error(current->second);
        if (current_hash != input->sha256) {
          comparison.differences.push_back(
              {"input[" + std::to_string(root_index) + "]." + relative,
               input->sha256, current_hash});
        }
      }
    }
    for (const auto& [relative, path] : current_files) {
      if (!recorded_files[root_index].contains(relative)) {
        comparison.differences.push_back(
            {"input[" + std::to_string(root_index) + "]." + relative,
             "<absent>", hash_or_error(path)});
      }
    }
  }
  if (!snapshot.inputs.empty()) {
    comparison.notes.push_back(
        "replay uses the stored copies under the snapshot, not the original "
        "input paths");
  }
}

}  // namespace

std::uint64_t effective_seed(const RunSnapshot& snapshot,
                             const ReplayOptions& options) {
  if (options.seed) {
    return *options.seed;
  }
  if (options.has_command_override) {
    if (const auto from_command = seed_from_command(options.command_override)) {
      return *from_command;
    }
  }
  return snapshot.seed;
}

Comparison compare_snapshot(const RunSnapshot& snapshot,
                            const std::filesystem::path& snapshot_dir,
                            const ReplayOptions& options) {
  Comparison comparison;
  std::error_code error;
  const auto current_cwd = std::filesystem::current_path(error);
  if (error) {
    comparison.differences.push_back(
        {"cwd", snapshot.cwd.string(), "<unavailable>"});
  } else if (current_cwd.lexically_normal() != snapshot.cwd.lexically_normal()) {
    comparison.differences.push_back(
        {"cwd", snapshot.cwd.string(), current_cwd.string()});
  }

  const auto binary = candidate_binary(snapshot, options);
  if (binary.lexically_normal() != snapshot.binary_path.lexically_normal()) {
    comparison.differences.push_back(
        {"binary.path", snapshot.binary_path.string(), binary.string()});
  }
  const auto binary_digest = hash_or_error(binary);
  if (binary_digest != snapshot.binary_sha256) {
    comparison.differences.push_back(
        {"binary.sha256", snapshot.binary_sha256, binary_digest});
    comparison.notes.push_back(
        "the binary digest differs; a matching crash is not guaranteed");
  }

  const auto& current_command =
      options.has_command_override ? options.command_override : snapshot.argv;
  if (current_command != snapshot.argv) {
    comparison.differences.push_back(
        {"command line", quote_command(snapshot.argv),
         quote_command(current_command)});
  }

  const auto current_seed = effective_seed(snapshot, options);
  if (current_seed != snapshot.seed) {
    comparison.differences.push_back(
        {"seed", std::to_string(snapshot.seed),
         std::to_string(current_seed)});
  }
  if (const auto recorded_command_seed = seed_from_command(snapshot.argv);
      recorded_command_seed && *recorded_command_seed != snapshot.seed) {
    comparison.differences.push_back(
        {"snapshot.command_seed", std::to_string(*recorded_command_seed),
         std::to_string(snapshot.seed)});
  }

  if (options.compare_environment) {
    compare_environment(snapshot, options, comparison);
  }
  compare_inputs(snapshot, snapshot_dir, comparison);
  return comparison;
}

namespace {

std::optional<std::filesystem::path> mapped_input_path(
    const std::string& argument, const RunSnapshot& snapshot,
    const std::filesystem::path& snapshot_dir) {
  const std::filesystem::path argument_path(argument);
  const auto absolute = (argument_path.is_absolute()
                             ? argument_path
                             : snapshot.cwd / argument_path)
                            .lexically_normal();
  for (std::size_t index = 0; index < snapshot.roots.size(); ++index) {
    const auto& root = snapshot.roots[index];
    const auto source =
        std::filesystem::path(root.source).lexically_normal();
    if (argument_path == std::filesystem::path(snapshot.roots[index].source) ||
        absolute == source) {
      return (snapshot_dir / root.stored).lexically_normal();
    }
    if (!root.directory) {
      continue;
    }
    const auto relative = absolute.lexically_relative(source);
    if (relative.empty() || relative.is_absolute()) {
      continue;
    }
    const auto first = relative.begin();
    if (first == relative.end() || *first == "..") {
      continue;
    }
    return (snapshot_dir / root.stored / relative).lexically_normal();
  }
  return std::nullopt;
}

void remap_input_arguments(std::vector<std::string>& argv,
                           const RunSnapshot& snapshot,
                           const std::filesystem::path& snapshot_dir) {
  for (std::size_t index = 1; index < argv.size(); ++index) {
    const auto mapped =
        mapped_input_path(argv[index], snapshot, snapshot_dir);
    if (!mapped) {
      continue;
    }
    argv[index] = mapped->string();
  }
}

void rewrite_seed_arguments(std::vector<std::string>& argv,
                            std::uint64_t seed) {
  const auto value = std::to_string(seed);
  for (std::size_t index = 1; index < argv.size(); ++index) {
    if (argv[index].rfind("-seed=", 0) == 0) {
      argv[index] = "-seed=" + value;
    } else if (argv[index].rfind("--seed=", 0) == 0) {
      argv[index] = "--seed=" + value;
    } else if ((argv[index] == "-seed" || argv[index] == "--seed") &&
               index + 1 < argv.size()) {
      argv[index + 1] = value;
      ++index;
    }
  }
}

}  // namespace

PreparedReplay prepare_replay(const RunSnapshot& snapshot,
                              const std::filesystem::path& snapshot_dir,
                              const ReplayOptions& options) {
  PreparedReplay prepared;
  prepared.argv =
      options.has_command_override ? options.command_override : snapshot.argv;
  if (prepared.argv.empty()) {
    throw std::runtime_error("replay command line is empty");
  }

  if (options.binary) {
    std::error_code error;
    const auto cwd = std::filesystem::current_path(error);
    prepared.executable =
        normalize_path(*options.binary, error ? snapshot.cwd : cwd);
  } else if (options.has_command_override) {
    prepared.executable =
        try_resolve(options.command_override.front(), snapshot.cwd);
  } else {
    prepared.executable = snapshot.binary_path;
  }

  if (options.binary && !options.has_command_override) {
    prepared.argv.front() = prepared.executable.string();
  }

  std::error_code error;
  auto absolute_snapshot = std::filesystem::absolute(snapshot_dir, error);
  if (error) {
    absolute_snapshot = snapshot_dir;
  }
  remap_input_arguments(prepared.argv, snapshot, absolute_snapshot);

  if (options.seed) {
    rewrite_seed_arguments(prepared.argv, *options.seed);
  }

  prepared.environment = snapshot.environment;
  for (const auto& [name, value] : options.env_overrides) {
    prepared.environment[name] = value;
  }
  prepared.environment["FUZZLAB_SEED"] =
      std::to_string(effective_seed(snapshot, options));

  const auto recorded_cwd = std::filesystem::symlink_status(snapshot.cwd, error);
  if (!error && std::filesystem::is_directory(recorded_cwd)) {
    prepared.cwd = snapshot.cwd;
  } else {
    prepared.cwd = std::filesystem::current_path(error);
    if (error) {
      prepared.cwd.clear();
    }
  }
  return prepared;
}

}  // namespace fuzzlab

