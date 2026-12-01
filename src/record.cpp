#include "fuzzlab/record.hpp"

#include "fuzzlab/sha256.hpp"

#include <algorithm>
#include <cctype>
#include <fstream>
#include <iomanip>
#include <sstream>
#include <stdexcept>
#include <system_error>

namespace fuzzlab {
namespace {

std::string safe_name(const std::filesystem::path& path) {
  std::string name = path.filename().string();
  if (name.empty()) {
    name = "input";
  }
  for (char& value : name) {
    const auto byte = static_cast<unsigned char>(value);
    if (!std::isalnum(byte) && value != '.' && value != '_' && value != '-') {
      value = '_';
    }
  }
  return name;
}

std::string stored_root_name(std::size_t index,
                             const std::filesystem::path& source) {
  std::ostringstream name;
  name << "inputs/" << std::setw(4) << std::setfill('0') << index << '-'
       << safe_name(source);
  return name.str();
}

std::filesystem::path normalize_existing(const std::filesystem::path& path) {
  std::error_code error;
  const auto absolute = std::filesystem::absolute(path, error);
  if (error) {
    throw std::runtime_error("cannot resolve path " + path.string() + ": " +
                             error.message());
  }
  const auto canonical = std::filesystem::weakly_canonical(absolute, error);
  if (error) {
    throw std::runtime_error("cannot resolve path " + path.string() + ": " +
                             error.message());
  }
  if (!std::filesystem::exists(canonical)) {
    throw std::runtime_error("input does not exist: " + path.string());
  }
  return canonical;
}

std::uint64_t snapshot_file_size(const std::filesystem::path& path) {
  std::error_code error;
  const auto size = std::filesystem::file_size(path, error);
  if (error) {
    throw std::runtime_error("cannot read size of " + path.string() + ": " +
                             error.message());
  }
  return size;
}

void copy_and_hash(const std::filesystem::path& source,
                   const std::filesystem::path& destination,
                   InputFile& input) {
  const auto before = sha256_file(source);
  const auto size = snapshot_file_size(source);
  std::error_code error;
  std::filesystem::create_directories(destination.parent_path(), error);
  if (error) {
    throw std::runtime_error("cannot create input directory: " +
                             error.message());
  }
  std::filesystem::copy_file(source, destination,
                             std::filesystem::copy_options::overwrite_existing,
                             error);
  if (error) {
    throw std::runtime_error("cannot copy input " + source.string() + ": " +
                             error.message());
  }
  const auto copied = sha256_file(destination);
  if (before != copied || snapshot_file_size(source) != size ||
      snapshot_file_size(destination) != size) {
    throw std::runtime_error("input changed while being snapshotted: " +
                             source.string());
  }
  input.sha256 = copied;
  input.size = size;
}

std::vector<std::filesystem::path> directory_files(
    const std::filesystem::path& source) {
  std::vector<std::filesystem::path> files;
  std::error_code error;
  std::filesystem::recursive_directory_iterator iterator(
      source, std::filesystem::directory_options::none, error);
  if (error) {
    throw std::runtime_error("cannot enumerate input directory " +
                             source.string() + ": " + error.message());
  }
  const std::filesystem::recursive_directory_iterator end;
  while (iterator != end) {
    const auto status = iterator->symlink_status(error);
    if (error) {
      throw std::runtime_error("cannot inspect input " +
                               iterator->path().string() + ": " +
                               error.message());
    }
    if (std::filesystem::is_symlink(status)) {
      throw std::runtime_error("symbolic links are not supported in input "
                               "directories: " +
                               iterator->path().string());
    }
    if (std::filesystem::is_regular_file(status)) {
      files.push_back(iterator->path());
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
  std::sort(files.begin(), files.end(),
            [&source](const auto& left, const auto& right) {
              return left.lexically_relative(source).generic_string() <
                     right.lexically_relative(source).generic_string();
            });
  return files;
}

void add_input_root(const RecordOptions& options, RunSnapshot& snapshot,
                    const std::filesystem::path& source_root) {
  std::error_code error;
  const auto status = std::filesystem::status(source_root, error);
  if (error) {
    throw std::runtime_error("cannot inspect input " + source_root.string() +
                             ": " + error.message());
  }

  InputRoot root;
  root.source = source_root.string();
  root.stored = stored_root_name(snapshot.roots.size(), source_root);
  root.directory = std::filesystem::is_directory(status);
  if (!root.directory && !std::filesystem::is_regular_file(status)) {
    throw std::runtime_error("input is not a regular file or directory: " +
                             source_root.string());
  }
  const std::size_t root_index = snapshot.roots.size();
  snapshot.roots.push_back(root);
  const auto stored_root =
      options.snapshot_dir / std::filesystem::path(root.stored);

  if (!root.directory) {
    InputFile input;
    input.source = root.source;
    input.relative = source_root.filename().generic_string();
    input.stored = root.stored;
    input.root = root_index;
    copy_and_hash(source_root, stored_root, input);
    snapshot.inputs.push_back(std::move(input));
    return;
  }

  std::filesystem::create_directories(stored_root, error);
  if (error) {
    throw std::runtime_error("cannot create stored input directory: " +
                             error.message());
  }
  for (const auto& source : directory_files(source_root)) {
    const auto relative = source.lexically_relative(source_root);
    InputFile input;
    input.source = source.string();
    input.relative = relative.generic_string();
    input.stored =
        (std::filesystem::path(root.stored) / relative).generic_string();
    input.root = root_index;
    copy_and_hash(source, options.snapshot_dir / input.stored, input);
    snapshot.inputs.push_back(std::move(input));
  }
}

void ensure_empty_destination(const std::filesystem::path& snapshot_dir) {
  std::error_code error;
  const auto status = std::filesystem::symlink_status(snapshot_dir, error);
  if (error && error != std::errc::no_such_file_or_directory) {
    throw std::runtime_error("cannot inspect snapshot destination: " +
                             error.message());
  }
  if (std::filesystem::exists(status)) {
    if (!std::filesystem::is_directory(status)) {
      throw std::runtime_error("snapshot destination is not a directory: " +
                               snapshot_dir.string());
    }
    if (!std::filesystem::is_empty(snapshot_dir, error) || error) {
      throw std::runtime_error(
          "snapshot destination already exists and is not empty: " +
          snapshot_dir.string());
    }
  }
  error.clear();
  std::filesystem::create_directories(snapshot_dir, error);
  if (error) {
    throw std::runtime_error("cannot create snapshot destination: " +
                             error.message());
  }
}

}  // namespace

RunSnapshot record_snapshot(const RecordOptions& options) {
  if (options.command.empty()) {
    throw std::runtime_error("record requires a command after --");
  }
  if (const auto command_seed = seed_from_command(options.command);
      command_seed && *command_seed != options.seed) {
    throw std::runtime_error("--seed does not match the -seed= argument");
  }

  std::error_code error;
  const auto cwd = std::filesystem::current_path(error);
  if (error) {
    throw std::runtime_error("cannot determine current directory: " +
                             error.message());
  }
  const auto executable =
      resolve_executable(options.command.front(), cwd);

  ensure_empty_destination(options.snapshot_dir);

  RunSnapshot snapshot;
  snapshot.seed = options.seed;
  snapshot.cwd = cwd;
  snapshot.binary_path = executable;
  snapshot.binary_sha256 = sha256_file(executable);
  snapshot.argv = options.command;
  snapshot.environment = current_environment();
  for (const auto& [name, value] : options.env_overrides) {
    if (name.empty() || name.find('=') != std::string::npos) {
      throw std::runtime_error("invalid environment variable name: " + name);
    }
    snapshot.environment[name] = value;
  }
  snapshot.environment["FUZZLAB_SEED"] = std::to_string(options.seed);

  for (const auto& input : options.inputs) {
    add_input_root(options, snapshot, normalize_existing(input));
  }

  write_snapshot(options.snapshot_dir, snapshot);
  return snapshot;
}

}  // namespace fuzzlab
