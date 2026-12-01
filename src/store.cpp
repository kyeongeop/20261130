#include "fuzzlab/store.h"

#include "fuzzlab/sha256.h"

#include <algorithm>
#include <charconv>
#include <fstream>
#include <map>
#include <sstream>
#include <system_error>

namespace fuzzlab {
namespace {

std::string sanitize_field(std::string_view text) {
  std::string result;
  result.reserve(text.size());
  for (const char value : text) {
    if (value == '\t' || value == '\n' || value == '\r' || value == '\0') {
      result.push_back('_');
    } else if (value == '\\') {
      result += "\\\\";
    } else {
      result.push_back(value);
    }
  }
  return result;
}

std::string state_value(TaskState state) {
  return to_string(state);
}

std::optional<std::map<std::string, std::string>> parse_key_values(
    std::string_view text) {
  std::map<std::string, std::string> values;
  for (const auto& line : split(text, '\n')) {
    if (line.empty()) {
      continue;
    }
    const auto equals = line.find('=');
    if (equals == std::string::npos) {
      return std::nullopt;
    }
    values[line.substr(0, equals)] = line.substr(equals + 1U);
  }
  return values;
}

std::string get(const std::map<std::string, std::string>& values,
                std::string_view key, std::string fallback = {}) {
  const auto found = values.find(std::string(key));
  return found == values.end() ? std::move(fallback) : found->second;
}

int get_int(const std::map<std::string, std::string>& values,
            std::string_view key, int fallback = 0) {
  const auto text = get(values, key);
  if (text.empty()) {
    return fallback;
  }
  int value = fallback;
  const auto [end, error] =
      std::from_chars(text.data(), text.data() + text.size(), value);
  return error == std::errc() && end == text.data() + text.size() ? value
                                                                 : fallback;
}

std::int64_t get_i64(const std::map<std::string, std::string>& values,
                     std::string_view key, std::int64_t fallback = 0) {
  const auto text = get(values, key);
  std::int64_t value = fallback;
  return parse_i64(text, value) ? value : fallback;
}

std::uint64_t get_u64(const std::map<std::string, std::string>& values,
                      std::string_view key, std::uint64_t fallback = 0) {
  const auto text = get(values, key);
  std::uint64_t value = fallback;
  return parse_u64(text, value) ? value : fallback;
}

}  // namespace

std::string to_string(TaskState state) {
  switch (state) {
    case TaskState::Queued:
      return "queued";
    case TaskState::Running:
      return "running";
    case TaskState::Completed:
      return "completed";
    case TaskState::Failed:
      return "failed";
  }
  return "unknown";
}

std::optional<TaskState> parse_task_state(std::string_view text) {
  const auto value = lower_ascii(trim(text));
  if (value == "queued") {
    return TaskState::Queued;
  }
  if (value == "running") {
    return TaskState::Running;
  }
  if (value == "completed") {
    return TaskState::Completed;
  }
  if (value == "failed") {
    return TaskState::Failed;
  }
  return std::nullopt;
}

bool is_terminal(TaskState state) {
  return state == TaskState::Completed || state == TaskState::Failed;
}

std::string serialize_task(const TaskRecord& task) {
  std::ostringstream output;
  output << "id=" << task.id << '\n'
         << "state=" << state_value(task.state) << '\n'
         << "name=" << sanitize_field(task.name) << '\n'
         << "batch_key=" << task.batch_key << '\n'
         << "created_ms=" << task.created_ms << '\n'
         << "updated_ms=" << task.updated_ms << '\n'
         << "attempt=" << task.attempt << '\n'
         << "input_count=" << task.input_count << '\n'
         << "processed_count=" << task.processed_count << '\n'
         << "findings=" << task.findings << '\n'
         << "runs_per_input=" << task.runs_per_input << '\n'
         << "lease_ms=" << task.lease_ms << '\n'
         << "lease_until_ms=" << task.lease_until_ms << '\n'
         << "heartbeat_ms=" << task.heartbeat_ms << '\n'
         << "owner_instance=" << task.owner.instance_id << '\n'
         << "owner_pid=" << task.owner.pid << '\n'
         << "owner_boot=" << task.owner.boot_id << '\n'
         << "owner_start_ticks=" << task.owner.start_ticks << '\n'
         << "last_error=" << sanitize_field(task.last_error) << '\n';
  return output.str();
}

std::optional<TaskRecord> parse_task(std::string_view text) {
  const auto values = parse_key_values(text);
  if (!values) {
    return std::nullopt;
  }
  const auto parsed_state = parse_task_state(get(*values, "state"));
  const auto id = get(*values, "id");
  if (!parsed_state || id.empty()) {
    return std::nullopt;
  }
  TaskRecord task;
  task.id = id;
  task.state = *parsed_state;
  task.name = get(*values, "name");
  task.batch_key = get(*values, "batch_key");
  task.created_ms = get_i64(*values, "created_ms");
  task.updated_ms = get_i64(*values, "updated_ms");
  task.attempt = get_int(*values, "attempt");
  task.input_count = get_int(*values, "input_count");
  task.processed_count = get_int(*values, "processed_count");
  task.findings = get_int(*values, "findings");
  task.runs_per_input = get_int(*values, "runs_per_input", 10);
  task.lease_ms = get_i64(*values, "lease_ms");
  task.lease_until_ms = get_i64(*values, "lease_until_ms");
  task.heartbeat_ms = get_i64(*values, "heartbeat_ms");
  task.owner.instance_id = get(*values, "owner_instance");
  task.owner.pid = get_i64(*values, "owner_pid");
  task.owner.boot_id = get(*values, "owner_boot");
  task.owner.start_ticks = get_u64(*values, "owner_start_ticks");
  task.last_error = get(*values, "last_error");
  return task;
}

std::string serialize_progress(const ProgressRecord& record) {
  std::ostringstream output;
  output << (record.kind == ProgressKind::Started ? 'S' : 'D') << '\t'
         << record.index << '\t' << record.sha256 << '\t' << record.exit_code
         << '\t' << record.at_ms << '\t' << record.instance_id << '\n';
  return output.str();
}

std::optional<ProgressRecord> parse_progress(std::string_view text) {
  const auto fields = split(text, '\t');
  if (fields.size() != 6U) {
    return std::nullopt;
  }
  ProgressRecord record;
  if (fields[0] == "S") {
    record.kind = ProgressKind::Started;
  } else if (fields[0] == "D") {
    record.kind = ProgressKind::Done;
  } else {
    return std::nullopt;
  }
  std::int64_t index = 0;
  if (!parse_i64(fields[1], index)) {
    return std::nullopt;
  }
  record.index = static_cast<int>(index);
  record.sha256 = fields[2];
  std::int64_t exit_code = 0;
  if (!parse_i64(fields[3], exit_code)) {
    return std::nullopt;
  }
  record.exit_code = static_cast<int>(exit_code);
  if (!parse_i64(fields[4], record.at_ms)) {
    return std::nullopt;
  }
  record.instance_id = fields[5];
  return record;
}

LabStore::LabStore(std::filesystem::path root) : root_(std::move(root)) {}

void LabStore::initialize() {
  if (!ensure_directory(root_) || !ensure_directory(root_ / "tasks") ||
      !ensure_directory(root_ / "service")) {
    throw LabError("cannot initialize lab directory: " + root_.string());
  }
  FileLock lock(state_lock_path(), true);
  if (!lock.acquired()) {
    throw LabError("cannot lock lab state: " + state_lock_path().string());
  }
}

std::optional<TaskRecord> LabStore::read_task(std::string_view id) const {
  const auto value = read_file(state_path(id));
  return value ? parse_task(*value) : std::nullopt;
}

bool LabStore::write_task(const TaskRecord& task) const {
  return atomic_write_file(state_path(task.id), serialize_task(task));
}

std::vector<TaskRecord> LabStore::list_tasks() const {
  std::vector<TaskRecord> tasks;
  std::error_code error;
  const auto tasks_root = root_ / "tasks";
  if (!std::filesystem::is_directory(tasks_root, error)) {
    return tasks;
  }
  for (const auto& entry :
       std::filesystem::directory_iterator(tasks_root, error)) {
    if (error || !entry.is_directory()) {
      continue;
    }
    const auto id = entry.path().filename().string();
    if (id.empty() || id.front() == '.') {
      continue;
    }
    if (auto task = read_task(id)) {
      tasks.push_back(std::move(*task));
    }
  }
  std::sort(tasks.begin(), tasks.end(),
            [](const TaskRecord& left, const TaskRecord& right) {
              return left.created_ms != right.created_ms
                         ? left.created_ms < right.created_ms
                         : left.id < right.id;
            });
  return tasks;
}

std::vector<InputEntry> LabStore::read_manifest(std::string_view id) const {
  const auto text = read_file(task_dir(id) / "manifest.tsv");
  if (!text) {
    return {};
  }
  std::vector<InputEntry> entries;
  for (const auto& line : split(*text, '\n')) {
    if (line.empty()) {
      continue;
    }
    const auto fields = split(line, '\t');
    if (fields.size() != 4U) {
      continue;
    }
    InputEntry entry;
    std::int64_t index = 0;
    if (!parse_i64(fields[0], index) || index < 0) {
      continue;
    }
    entry.index = static_cast<int>(index);
    entry.sha256 = fields[1];
    if (!parse_u64(fields[2], entry.bytes)) {
      continue;
    }
    entry.display_name = fields[3];
    entry.relative_path =
        "inputs/" + fields[0] + "-" + entry.sha256.substr(0, 16);
    entries.push_back(std::move(entry));
  }
  std::sort(entries.begin(), entries.end(),
            [](const InputEntry& left, const InputEntry& right) {
              return left.index < right.index;
            });
  return entries;
}

std::vector<ProgressRecord> LabStore::read_progress(
    std::string_view id) const {
  const auto text = read_file(progress_path(id));
  if (!text) {
    return {};
  }
  std::vector<ProgressRecord> records;
  for (const auto& line : split(*text, '\n')) {
    if (line.empty()) {
      continue;
    }
    if (auto record = parse_progress(line)) {
      records.push_back(std::move(*record));
    }
  }
  return records;
}

bool LabStore::append_progress(std::string_view id,
                               const ProgressRecord& record) const {
  return append_file_durable(progress_path(id), serialize_progress(record));
}

std::filesystem::path LabStore::task_dir(std::string_view id) const {
  return root_ / "tasks" / std::string(id);
}

std::filesystem::path LabStore::state_path(std::string_view id) const {
  return task_dir(id) / "state";
}

std::filesystem::path LabStore::heartbeat_path(std::string_view id) const {
  return task_dir(id) / "heartbeat";
}

std::filesystem::path LabStore::progress_path(std::string_view id) const {
  return task_dir(id) / "progress.log";
}

std::filesystem::path LabStore::log_path(std::string_view id,
                                         int input_index) const {
  std::ostringstream name;
  name << "input-" << input_index << ".log";
  return task_dir(id) / "logs" / name.str();
}

std::filesystem::path LabStore::artifacts_path(std::string_view id) const {
  return task_dir(id) / "artifacts";
}

std::filesystem::path LabStore::input_path(std::string_view id,
                                           const InputEntry& entry) const {
  return task_dir(id) / entry.relative_path;
}

std::filesystem::path LabStore::state_lock_path() const {
  return root_ / "state.lock";
}

std::filesystem::path LabStore::service_lock_path() const {
  return root_ / "service.lock";
}

std::filesystem::path LabStore::service_lease_path() const {
  return root_ / "service" / "lease";
}

std::string LabStore::submit(std::string_view name,
                             const std::vector<BatchInput>& inputs,
                             int runs_per_input) {
  if (inputs.empty()) {
    throw LabError("a task requires at least one input");
  }
  if (runs_per_input <= 0) {
    throw LabError("runs-per-input must be positive");
  }

  struct PreparedInput {
    BatchInput input;
    std::string sha256;
    std::string content;
  };
  std::vector<PreparedInput> prepared;
  prepared.reserve(inputs.size());
  std::ostringstream batch_material;
  batch_material << inputs.size() << '\n';
  for (const auto& input : inputs) {
    auto content = read_file(input.path);
    if (!content) {
      throw LabError("cannot read input: " + input.path.string());
    }
    auto digest = sha256_hex(*content);
    batch_material << content->size() << ':' << digest << ';';
    prepared.push_back(
        PreparedInput{input, std::move(digest), std::move(*content)});
  }
  const auto batch_key = sha256_hex(batch_material.str());

  FileLock lock(state_lock_path(), true);
  if (!lock.acquired()) {
    throw LabError("cannot lock lab state");
  }
  for (const auto& existing : list_tasks()) {
    if (existing.batch_key == batch_key) {
      return existing.id;
    }
  }

  const auto now = now_millis();
  TaskRecord task;
  task.id = "task-" + std::to_string(now) + "-" + random_hex(8);
  task.state = TaskState::Queued;
  task.name = sanitize_field(name.empty() ? "batch" : name);
  task.batch_key = batch_key;
  task.created_ms = now;
  task.updated_ms = now;
  task.input_count = static_cast<int>(prepared.size());
  task.runs_per_input = runs_per_input;

  const auto tasks_root = root_ / "tasks";
  const auto temporary =
      tasks_root / (".tmp-" + task.id + "-" + random_hex(4));
  std::error_code error;
  if (!std::filesystem::create_directories(temporary / "inputs", error) ||
      !std::filesystem::create_directories(temporary / "logs", error) ||
      !std::filesystem::create_directories(temporary / "artifacts", error)) {
    std::filesystem::remove_all(temporary, error);
    throw LabError("cannot create task staging directory");
  }

  std::ostringstream manifest;
  for (std::size_t index = 0; index < prepared.size(); ++index) {
    const auto& item = prepared[index];
    manifest << index << '\t' << item.sha256 << '\t' << item.content.size()
             << '\t' << sanitize_field(item.input.display_name) << '\n';
    const auto destination =
        temporary / "inputs" /
        (std::to_string(index) + "-" + item.sha256.substr(0, 16));
    if (!write_file(destination, item.content)) {
      std::filesystem::remove_all(temporary, error);
      throw LabError("cannot persist input: " + item.input.path.string());
    }
  }
  if (!write_file(temporary / "manifest.tsv", manifest.str()) ||
      !write_file(temporary / "state", serialize_task(task)) ||
      !fsync_directory(temporary) || !fsync_directory(temporary / "inputs")) {
    std::filesystem::remove_all(temporary, error);
    throw LabError("cannot persist task metadata");
  }
  if (::rename(temporary.c_str(), task_dir(task.id).c_str()) != 0) {
    std::filesystem::remove_all(temporary, error);
    throw LabError("cannot publish task: " + task.id);
  }
  if (!fsync_directory(tasks_root)) {
    throw LabError("cannot sync tasks directory");
  }
  return task.id;
}

}  // namespace fuzzlab
