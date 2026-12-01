#include "fuzzlab/snapshot.hpp"

#include <algorithm>
#include <charconv>
#include <cctype>
#include <cstdlib>
#include <fstream>
#include <iomanip>
#include <sstream>
#include <stdexcept>
#include <string_view>
#include <system_error>

extern char** environ;

namespace fuzzlab {
namespace {

constexpr std::string_view kFormat = "fuzzlab-run-snapshot";
constexpr int kVersion = 1;
constexpr std::size_t kMaximumEntries = 1'000'000;

bool value_safe(unsigned char byte) {
  return byte >= 0x20 && byte < 0x7f && byte != '%';
}

std::string encode_value(std::string_view value) {
  static constexpr char kHex[] = "0123456789abcdef";
  std::string encoded;
  encoded.reserve(value.size());
  for (const auto raw : value) {
    const auto byte = static_cast<unsigned char>(raw);
    if (value_safe(byte)) {
      encoded.push_back(raw);
    } else {
      encoded.push_back('%');
      encoded.push_back(kHex[byte >> 4U]);
      encoded.push_back(kHex[byte & 0x0fU]);
    }
  }
  return encoded;
}

int hex_digit(char value) {
  if (value >= '0' && value <= '9') {
    return value - '0';
  }
  if (value >= 'a' && value <= 'f') {
    return value - 'a' + 10;
  }
  if (value >= 'A' && value <= 'F') {
    return value - 'A' + 10;
  }
  return -1;
}

std::string decode_value(std::string_view encoded) {
  std::string decoded;
  decoded.reserve(encoded.size());
  for (std::size_t index = 0; index < encoded.size(); ++index) {
    if (encoded[index] != '%') {
      decoded.push_back(encoded[index]);
      continue;
    }
    if (index + 2 >= encoded.size()) {
      throw std::runtime_error("truncated percent escape in snapshot manifest");
    }
    const int high = hex_digit(encoded[index + 1]);
    const int low = hex_digit(encoded[index + 2]);
    if (high < 0 || low < 0) {
      throw std::runtime_error("invalid percent escape in snapshot manifest");
    }
    decoded.push_back(static_cast<char>((high << 4) | low));
    index += 2;
  }
  return decoded;
}

std::uint64_t parse_unsigned(const std::string& text,
                             std::string_view field) {
  std::uint64_t value = 0;
  const auto* begin = text.data();
  const auto* end = begin + text.size();
  const auto result = std::from_chars(begin, end, value, 10);
  if (text.empty() || result.ec != std::errc{} || result.ptr != end) {
    throw std::runtime_error("invalid unsigned integer for " +
                             std::string(field) + ": " + text);
  }
  return value;
}

std::size_t parse_count(const std::string& text, std::string_view field) {
  const auto value = parse_unsigned(text, field);
  if (value > kMaximumEntries) {
    throw std::runtime_error("entry count too large for " + std::string(field));
  }
  return static_cast<std::size_t>(value);
}

const std::string& required(const std::map<std::string, std::string>& fields,
                            const std::string& key) {
  const auto found = fields.find(key);
  if (found == fields.end()) {
    throw std::runtime_error("snapshot manifest is missing field: " + key);
  }
  return found->second;
}

bool is_sha256(std::string_view text) {
  return text.size() == 64 &&
         std::all_of(text.begin(), text.end(), [](char value) {
           return std::isxdigit(static_cast<unsigned char>(value)) != 0;
         });
}

bool is_safe_stored_path(const std::string& value) {
  if (value.empty() || value.rfind("inputs/", 0) != 0) {
    return false;
  }
  const std::filesystem::path path(value);
  if (path.is_absolute()) {
    return false;
  }
  for (const auto& part : path) {
    if (part == ".." || part == ".") {
      return false;
    }
  }
  return true;
}

std::pair<std::string, std::string> parse_line(const std::string& line,
                                               std::size_t line_number) {
  const auto separator = line.find('=');
  if (separator == std::string::npos || separator == 0) {
    throw std::runtime_error("invalid manifest line " +
                             std::to_string(line_number));
  }
  try {
    return {line.substr(0, separator), decode_value(line.substr(separator + 1))};
  } catch (const std::exception& error) {
    throw std::runtime_error("invalid manifest line " +
                             std::to_string(line_number) + ": " + error.what());
  }
}

std::string result_kind_name(ResultKind kind) {
  switch (kind) {
    case ResultKind::Exited:
      return "exit";
    case ResultKind::Signaled:
      return "signal";
    case ResultKind::SpawnError:
      return "spawn-error";
    case ResultKind::Unset:
      return "unset";
  }
  throw std::runtime_error("unknown result kind");
}

ResultKind parse_result_kind(const std::string& value) {
  if (value == "exit") {
    return ResultKind::Exited;
  }
  if (value == "signal") {
    return ResultKind::Signaled;
  }
  if (value == "spawn-error") {
    return ResultKind::SpawnError;
  }
  if (value == "unset") {
    return ResultKind::Unset;
  }
  throw std::runtime_error("invalid result kind in snapshot manifest: " + value);
}

bool safe_relative(const std::string& value) {
  if (value.empty()) {
    return false;
  }
  const std::filesystem::path path(value);
  if (path.is_absolute()) {
    return false;
  }
  for (const auto& part : path) {
    if (part == ".." || part == ".") {
      return false;
    }
  }
  return true;
}

}  // namespace

RunResult RunResult::exited(int exit_code) {
  return {ResultKind::Exited, exit_code};
}

RunResult RunResult::signaled(int signal) {
  return {ResultKind::Signaled, signal};
}

RunResult RunResult::spawn_error(int error) {
  return {ResultKind::SpawnError, error};
}

std::filesystem::path manifest_path(const std::filesystem::path& snapshot_dir) {
  return snapshot_dir / "snapshot.manifest";
}

void write_snapshot(const std::filesystem::path& snapshot_dir,
                    const RunSnapshot& snapshot) {
  if (snapshot.argv.empty()) {
    throw std::runtime_error("cannot write snapshot with an empty command line");
  }
  if (!is_sha256(snapshot.binary_sha256)) {
    throw std::runtime_error("binary digest is not a SHA-256 value");
  }
  std::error_code error;
  std::filesystem::create_directories(snapshot_dir, error);
  if (error) {
    throw std::runtime_error("cannot create snapshot directory: " +
                             error.message());
  }

  std::ostringstream output;
  output << "format=" << kFormat << '\n';
  output << "version=" << kVersion << '\n';
  output << "seed=" << snapshot.seed << '\n';
  output << "cwd=" << encode_value(snapshot.cwd.string()) << '\n';
  output << "binary.path=" << encode_value(snapshot.binary_path.string())
         << '\n';
  output << "binary.sha256=" << snapshot.binary_sha256 << '\n';
  output << "argv.count=" << snapshot.argv.size() << '\n';
  for (std::size_t index = 0; index < snapshot.argv.size(); ++index) {
    output << "argv." << index << '=' << encode_value(snapshot.argv[index])
           << '\n';
  }
  output << "env.count=" << snapshot.environment.size() << '\n';
  std::size_t env_index = 0;
  for (const auto& [name, value] : snapshot.environment) {
    output << "env." << env_index << ".name=" << encode_value(name) << '\n';
    output << "env." << env_index << ".value=" << encode_value(value) << '\n';
    ++env_index;
  }
  output << "root.count=" << snapshot.roots.size() << '\n';
  for (std::size_t index = 0; index < snapshot.roots.size(); ++index) {
    const auto& root = snapshot.roots[index];
    if (!is_safe_stored_path(root.stored)) {
      throw std::runtime_error("unsafe stored path for input root");
    }
    output << "root." << index << ".source=" << encode_value(root.source)
           << '\n';
    output << "root." << index << ".stored=" << encode_value(root.stored)
           << '\n';
    output << "root." << index << ".kind="
           << (root.directory ? "directory" : "file") << '\n';
  }
  output << "input.count=" << snapshot.inputs.size() << '\n';
  for (std::size_t index = 0; index < snapshot.inputs.size(); ++index) {
    const auto& input = snapshot.inputs[index];
    if (!is_sha256(input.sha256)) {
      throw std::runtime_error("input digest is not a SHA-256 value");
    }
    if (!safe_relative(input.relative)) {
      throw std::runtime_error("unsafe relative input path");
    }
    if (!is_safe_stored_path(input.stored)) {
      throw std::runtime_error("unsafe stored input path");
    }
    if (input.root >= snapshot.roots.size()) {
      throw std::runtime_error("input refers to an unknown root");
    }
    output << "input." << index << ".source=" << encode_value(input.source)
           << '\n';
    output << "input." << index << ".relative="
           << encode_value(input.relative) << '\n';
    output << "input." << index << ".stored=" << encode_value(input.stored)
           << '\n';
    output << "input." << index << ".sha256=" << input.sha256 << '\n';
    output << "input." << index << ".size=" << input.size << '\n';
    output << "input." << index << ".root=" << input.root << '\n';
  }
  output << "result.kind=" << result_kind_name(snapshot.result.kind) << '\n';
  output << "result.code=" << snapshot.result.code << '\n';

  const auto destination = manifest_path(snapshot_dir);
  auto temporary = destination;
  temporary += ".tmp";
  {
    std::ofstream stream(temporary, std::ios::binary | std::ios::trunc);
    if (!stream) {
      throw std::runtime_error("cannot write snapshot manifest: " +
                               temporary.string());
    }
    stream << output.str();
    if (!stream) {
      throw std::runtime_error("failed while writing snapshot manifest");
    }
  }
  std::filesystem::rename(temporary, destination, error);
  if (error) {
    throw std::runtime_error("cannot install snapshot manifest: " +
                             error.message());
  }
}

RunSnapshot read_snapshot(const std::filesystem::path& snapshot_dir) {
  std::ifstream input(manifest_path(snapshot_dir), std::ios::binary);
  if (!input) {
    throw std::runtime_error("cannot open snapshot manifest: " +
                             manifest_path(snapshot_dir).string());
  }

  std::map<std::string, std::string> fields;
  std::string line;
  std::size_t line_number = 0;
  while (std::getline(input, line)) {
    ++line_number;
    if (!line.empty() && line.back() == '\r') {
      line.pop_back();
    }
    if (line.empty()) {
      continue;
    }
    auto [key, value] = parse_line(line, line_number);
    const auto [iterator, inserted] = fields.emplace(key, std::move(value));
    static_cast<void>(iterator);
    if (!inserted) {
      throw std::runtime_error("duplicate manifest field: " + key);
    }
  }
  if (!input.eof()) {
    throw std::runtime_error("failed while reading snapshot manifest");
  }

  if (required(fields, "format") != kFormat) {
    throw std::runtime_error("unsupported snapshot format");
  }
  if (parse_unsigned(required(fields, "version"), "version") != kVersion) {
    throw std::runtime_error("unsupported snapshot version");
  }

  RunSnapshot snapshot;
  snapshot.seed = parse_unsigned(required(fields, "seed"), "seed");
  snapshot.cwd = required(fields, "cwd");
  snapshot.binary_path = required(fields, "binary.path");
  snapshot.binary_sha256 = required(fields, "binary.sha256");
  if (snapshot.cwd.empty() || snapshot.binary_path.empty()) {
    throw std::runtime_error("snapshot has an empty cwd or binary path");
  }
  if (!is_sha256(snapshot.binary_sha256)) {
    throw std::runtime_error("invalid binary digest in snapshot manifest");
  }

  const auto argv_count = parse_count(required(fields, "argv.count"), "argv.count");
  if (argv_count == 0) {
    throw std::runtime_error("snapshot command line is empty");
  }
  snapshot.argv.reserve(argv_count);
  for (std::size_t index = 0; index < argv_count; ++index) {
    snapshot.argv.push_back(
        required(fields, "argv." + std::to_string(index)));
  }

  const auto env_count = parse_count(required(fields, "env.count"), "env.count");
  for (std::size_t index = 0; index < env_count; ++index) {
    const auto prefix = "env." + std::to_string(index);
    const auto name = required(fields, prefix + ".name");
    const auto value = required(fields, prefix + ".value");
    if (name.empty() || name.find('=') != std::string::npos ||
        name.find('\0') != std::string::npos) {
      throw std::runtime_error("invalid environment variable name in snapshot");
    }
    if (!snapshot.environment.emplace(name, value).second) {
      throw std::runtime_error("duplicate environment variable in snapshot: " +
                               name);
    }
  }

  const auto root_count =
      parse_count(required(fields, "root.count"), "root.count");
  snapshot.roots.reserve(root_count);
  for (std::size_t index = 0; index < root_count; ++index) {
    const auto prefix = "root." + std::to_string(index);
    InputRoot root;
    root.source = required(fields, prefix + ".source");
    root.stored = required(fields, prefix + ".stored");
    const auto kind = required(fields, prefix + ".kind");
    if (kind != "file" && kind != "directory") {
      throw std::runtime_error("invalid input root kind in snapshot");
    }
    root.directory = kind == "directory";
    if (!is_safe_stored_path(root.stored)) {
      throw std::runtime_error("unsafe stored path in snapshot root");
    }
    snapshot.roots.push_back(std::move(root));
  }

  const auto input_count =
      parse_count(required(fields, "input.count"), "input.count");
  snapshot.inputs.reserve(input_count);
  for (std::size_t index = 0; index < input_count; ++index) {
    const auto prefix = "input." + std::to_string(index);
    InputFile file;
    file.source = required(fields, prefix + ".source");
    file.relative = required(fields, prefix + ".relative");
    file.stored = required(fields, prefix + ".stored");
    file.sha256 = required(fields, prefix + ".sha256");
    file.size = parse_unsigned(required(fields, prefix + ".size"),
                               prefix + ".size");
    const auto root_index = parse_count(required(fields, prefix + ".root"),
                                        prefix + ".root");
    if (root_index >= snapshot.roots.size()) {
      throw std::runtime_error("input refers to an unknown root in snapshot");
    }
    file.root = root_index;
    if (!is_sha256(file.sha256)) {
      throw std::runtime_error("invalid input digest in snapshot manifest");
    }
    if (!safe_relative(file.relative) || !is_safe_stored_path(file.stored)) {
      throw std::runtime_error("unsafe input path in snapshot manifest");
    }
    snapshot.inputs.push_back(std::move(file));
  }

  snapshot.result.kind =
      parse_result_kind(required(fields, "result.kind"));
  const auto result_code =
      parse_unsigned(required(fields, "result.code"), "result.code");
  if (result_code > 0x7fffffffU) {
    throw std::runtime_error("result code out of range in snapshot");
  }
  snapshot.result.code = static_cast<int>(result_code);
  return snapshot;
}

std::map<std::string, std::string> current_environment() {
  std::map<std::string, std::string> environment;
  for (char** entry = ::environ; entry != nullptr && *entry != nullptr;
       ++entry) {
    const std::string_view item(*entry);
    const auto separator = item.find('=');
    if (separator == std::string_view::npos || separator == 0) {
      continue;
    }
    environment.emplace(std::string(item.substr(0, separator)),
                        std::string(item.substr(separator + 1)));
  }
  return environment;
}

std::string quote_command(const std::vector<std::string>& argv) {
  std::ostringstream output;
  for (std::size_t index = 0; index < argv.size(); ++index) {
    if (index != 0) {
      output << ' ';
    }
    const auto& argument = argv[index];
    const bool simple = !argument.empty() &&
                        std::all_of(argument.begin(), argument.end(), [](char c) {
                          return std::isalnum(static_cast<unsigned char>(c)) != 0 ||
                                 std::string_view("_./:=+,-").find(c) !=
                                     std::string_view::npos;
                        });
    if (simple) {
      output << argument;
      continue;
    }
    output << '\'';
    for (const auto value : argument) {
      if (value == '\'') {
        output << "'\\''";
      } else {
        output << value;
      }
    }
    output << '\'';
  }
  return output.str();
}

std::string describe_result(const RunResult& result) {
  switch (result.kind) {
    case ResultKind::Exited:
      return "exit " + std::to_string(result.code);
    case ResultKind::Signaled: {
      std::string name;
      switch (result.code) {
        case 2:
          name = "SIGINT";
          break;
        case 4:
          name = "SIGILL";
          break;
        case 6:
          name = "SIGABRT";
          break;
        case 8:
          name = "SIGFPE";
          break;
        case 9:
          name = "SIGKILL";
          break;
        case 11:
          name = "SIGSEGV";
          break;
        case 15:
          name = "SIGTERM";
          break;
        default:
          break;
      }
      std::string text = "signal " + std::to_string(result.code);
      if (!name.empty()) {
        text += " (" + name + ")";
      }
      return text;
    }
    case ResultKind::SpawnError:
      return "spawn error " + std::to_string(result.code);
    case ResultKind::Unset:
      return "not recorded";
  }
  return "unknown result";
}

namespace {

std::string visible(std::string_view value) {
  std::string output;
  output.reserve(value.size());
  for (const auto raw : value) {
    switch (raw) {
      case '\n':
        output += "\\n";
        break;
      case '\r':
        output += "\\r";
        break;
      case '\t':
        output += "\\t";
        break;
      default:
        output.push_back(raw);
        break;
    }
  }
  return output;
}

}  // namespace

std::string describe_differences(const Comparison& comparison) {
  if (comparison.equal()) {
    return "All recorded conditions match.\n";
  }

  std::ostringstream output;
  output << "Condition differences: " << comparison.differences.size()
         << '\n';
  for (const auto& difference : comparison.differences) {
    output << "[DIFFERENT] " << difference.condition << '\n';
    output << "  recorded: " << visible(difference.recorded) << '\n';
    output << "  current:  " << visible(difference.current) << '\n';
  }
  for (const auto& note : comparison.notes) {
    output << "[NOTE] " << note << '\n';
  }
  return output.str();
}

std::optional<std::uint64_t> seed_from_command(
    const std::vector<std::string>& argv) {
  for (std::size_t index = 1; index < argv.size(); ++index) {
    std::string_view value;
    if (argv[index].rfind("-seed=", 0) == 0) {
      value = std::string_view(argv[index]).substr(6);
    } else if (argv[index].rfind("--seed=", 0) == 0) {
      value = std::string_view(argv[index]).substr(7);
    } else if ((argv[index] == "-seed" || argv[index] == "--seed") &&
               index + 1 < argv.size()) {
      value = argv[++index];
    } else {
      continue;
    }
    std::uint64_t seed = 0;
    const auto result =
        std::from_chars(value.data(), value.data() + value.size(), seed);
    if (result.ec == std::errc{} && result.ptr == value.data() + value.size()) {
      return seed;
    }
  }
  return std::nullopt;
}

std::filesystem::path resolve_executable(const std::string& program,
                                         const std::filesystem::path& base) {
  if (program.empty()) {
    throw std::runtime_error("empty executable name");
  }
  const std::filesystem::path candidate(program);
  std::error_code error;
  if (candidate.has_parent_path()) {
    auto resolved = candidate.is_absolute() ? candidate : base / candidate;
    resolved = resolved.lexically_normal();
    if (!std::filesystem::is_regular_file(resolved, error) || error) {
      throw std::runtime_error("executable does not exist: " + resolved.string());
    }
    const auto canonical = std::filesystem::weakly_canonical(resolved, error);
    return error ? resolved : canonical;
  }

  const char* path_value = std::getenv("PATH");
  const std::string search = path_value == nullptr ? "" : path_value;
  std::size_t start = 0;
  while (start <= search.size()) {
    const auto separator = search.find(':', start);
    const auto component =
        search.substr(start, separator == std::string::npos
                                ? std::string::npos
                                : separator - start);
    const auto directory =
        component.empty() ? base : std::filesystem::path(component);
    const auto resolved = (directory / candidate).lexically_normal();
    error.clear();
    if (std::filesystem::is_regular_file(resolved, error) && !error) {
      const auto canonical = std::filesystem::weakly_canonical(resolved, error);
      return error ? resolved : canonical;
    }
    if (separator == std::string::npos) {
      break;
    }
    start = separator + 1;
  }
  throw std::runtime_error("cannot find executable on PATH: " + program);
}

}  // namespace fuzzlab

