#pragma once

#include "fuzzlab/common.h"

#include <filesystem>
#include <optional>
#include <stdexcept>
#include <string>
#include <vector>

namespace fuzzlab {

class LabError : public std::runtime_error {
 public:
  using std::runtime_error::runtime_error;
};

enum class TaskState {
  Queued,
  Running,
  Completed,
  Failed,
};

std::string to_string(TaskState state);
std::optional<TaskState> parse_task_state(std::string_view text);
bool is_terminal(TaskState state);

struct TaskRecord {
  std::string id;
  TaskState state = TaskState::Queued;
  std::string name;
  std::string batch_key;
  Millis created_ms = 0;
  Millis updated_ms = 0;
  int attempt = 0;
  int input_count = 0;
  int processed_count = 0;
  int findings = 0;
  int runs_per_input = 10;
  Millis lease_ms = 0;
  Millis lease_until_ms = 0;
  Millis heartbeat_ms = 0;
  ProcessIdentity owner;
  std::string last_error;
};

struct InputEntry {
  int index = 0;
  std::string sha256;
  std::uint64_t bytes = 0;
  std::string display_name;
  std::string relative_path;
};

enum class ProgressKind {
  Started,
  Done,
};

struct ProgressRecord {
  ProgressKind kind = ProgressKind::Started;
  int index = 0;
  std::string sha256;
  int exit_code = 0;
  Millis at_ms = 0;
  std::string instance_id;
};

struct RecoveryCounts {
  int running = 0;
  int lost = 0;
  int completed = 0;
  int queued = 0;
  int failed = 0;
  int requeued = 0;
};

struct BatchInput {
  std::string display_name;
  std::filesystem::path path;
};

class LabStore {
 public:
  explicit LabStore(std::filesystem::path root);

  void initialize();
  const std::filesystem::path& root() const { return root_; }

  std::string submit(std::string_view name,
                     const std::vector<BatchInput>& inputs,
                     int runs_per_input);

  std::optional<TaskRecord> read_task(std::string_view id) const;
  bool write_task(const TaskRecord& task) const;
  std::vector<TaskRecord> list_tasks() const;
  std::vector<InputEntry> read_manifest(std::string_view id) const;
  std::vector<ProgressRecord> read_progress(std::string_view id) const;
  bool append_progress(std::string_view id, const ProgressRecord& record) const;

  std::filesystem::path task_dir(std::string_view id) const;
  std::filesystem::path state_path(std::string_view id) const;
  std::filesystem::path heartbeat_path(std::string_view id) const;
  std::filesystem::path progress_path(std::string_view id) const;
  std::filesystem::path log_path(std::string_view id, int input_index) const;
  std::filesystem::path artifacts_path(std::string_view id) const;
  std::filesystem::path input_path(std::string_view id,
                                   const InputEntry& entry) const;

  std::filesystem::path state_lock_path() const;
  std::filesystem::path service_lock_path() const;
  std::filesystem::path service_lease_path() const;

 private:
  std::filesystem::path root_;
};

std::string serialize_task(const TaskRecord& task);
std::optional<TaskRecord> parse_task(std::string_view text);
std::string serialize_progress(const ProgressRecord& record);
std::optional<ProgressRecord> parse_progress(std::string_view text);

}  // namespace fuzzlab
