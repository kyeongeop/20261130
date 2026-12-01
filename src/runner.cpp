#include "fuzzlab/runner.h"

#include "fuzzlab/recovery.h"
#include "fuzzlab/sha256.h"

#include <fcntl.h>
#include <signal.h>
#include <sys/prctl.h>
#include <sys/stat.h>
#include <sys/types.h>
#include <sys/wait.h>
#include <unistd.h>

#include <algorithm>
#include <cerrno>
#include <cstring>
#include <set>
#include <sstream>
#include <utility>
#include <vector>

namespace fuzzlab {
namespace {

std::set<int> started_indices(const std::vector<ProgressRecord>& records) {
  std::set<int> result;
  for (const auto& record : records) {
    if (record.kind == ProgressKind::Started) {
      result.insert(record.index);
    }
  }
  return result;
}

int completed_findings(const std::vector<ProgressRecord>& records) {
  int findings = 0;
  for (const auto& record : records) {
    if (record.kind == ProgressKind::Done && record.exit_code != 0) {
      ++findings;
    }
  }
  return findings;
}

void write_heartbeat(const LabStore& store, std::string_view task_id,
                     const ProcessIdentity& identity, Millis lease_ms) {
  if (task_id.empty()) {
    return;
  }
  std::ostringstream text;
  const auto now = now_millis();
  text << "ms=" << now << '\n'
       << "instance=" << identity.instance_id << '\n'
       << "lease_until_ms=" << now + lease_ms << '\n';
  atomic_write_file(store.heartbeat_path(task_id), text.str());
}

int execute_fuzzer(const RunnerOptions& options, const TaskRecord& task,
                   const std::filesystem::path& corpus_path,
                   const std::filesystem::path& log_path,
                   const std::filesystem::path& artifacts) {
  const int log_fd =
      ::open(log_path.c_str(), O_WRONLY | O_CREAT | O_TRUNC | O_CLOEXEC, 0600);
  if (log_fd < 0) {
    return 126;
  }
  const auto runs = "-runs=" + std::to_string(task.runs_per_input);
  const auto artifact_prefix = "-artifact_prefix=" + artifacts.string() + "/";
  const auto corpus_text = corpus_path.string();
  const auto fuzzer_text = options.fuzzer.string();
  const pid_t parent_pid = ::getpid();

  const pid_t child = ::fork();
  if (child < 0) {
    ::close(log_fd);
    return 127;
  }
  if (child == 0) {
    ::prctl(PR_SET_PDEATHSIG, SIGKILL);
    if (::getppid() != parent_pid) {
      ::_exit(127);
    }
    ::dup2(log_fd, STDOUT_FILENO);
    ::dup2(log_fd, STDERR_FILENO);
    if (log_fd > STDERR_FILENO) {
      ::close(log_fd);
    }
    ::setpgid(0, 0);
    ::execl(fuzzer_text.c_str(), fuzzer_text.c_str(), runs.c_str(),
            artifact_prefix.c_str(), corpus_text.c_str(),
            static_cast<char*>(nullptr));
    ::_exit(127);
  }
  ::close(log_fd);
  int status = 0;
  while (::waitpid(child, &status, 0) < 0) {
    if (errno != EINTR) {
      return 127;
    }
  }
  if (WIFEXITED(status)) {
    return WEXITSTATUS(status);
  }
  if (WIFSIGNALED(status)) {
    return 128 + WTERMSIG(status);
  }
  return 127;
}

bool update_task(LabStore& store, const TaskRecord& task) {
  FileLock lock(store.state_lock_path(), true);
  return lock.acquired() && store.write_task(task);
}

}  // namespace

HeartbeatLoop::HeartbeatLoop(const LabStore& store, ProcessIdentity identity,
                             Millis lease_ms, Millis heartbeat_ms)
    : store_(store),
      identity_(std::move(identity)),
      lease_ms_(lease_ms),
      heartbeat_ms_(heartbeat_ms),
      started_ms_(now_millis()) {}

HeartbeatLoop::~HeartbeatLoop() { stop(); }

void HeartbeatLoop::start() {
  if (thread_.joinable()) {
    return;
  }
  stopping_.store(false);
  ServiceLease lease;
  lease.owner = identity_;
  lease.started_ms = started_ms_;
  lease.heartbeat_ms = now_millis();
  lease.lease_ms = lease_ms_;
  write_service_lease(store_, lease);
  thread_ = std::thread([this] { run(); });
}

void HeartbeatLoop::stop() {
  stopping_.store(true);
  if (thread_.joinable()) {
    thread_.join();
  }
}

void HeartbeatLoop::set_task(std::string task_id) {
  {
    std::lock_guard<std::mutex> lock(task_mutex_);
    current_task_ = std::move(task_id);
  }
  std::string task;
  {
    std::lock_guard<std::mutex> lock(task_mutex_);
    task = current_task_;
  }
  write_heartbeat(store_, task, identity_, lease_ms_);
}

void HeartbeatLoop::clear_task() {
  std::lock_guard<std::mutex> lock(task_mutex_);
  current_task_.clear();
}

void HeartbeatLoop::run() {
  while (!stopping_.load()) {
    ServiceLease lease;
    lease.owner = identity_;
    lease.started_ms = started_ms_;
    lease.heartbeat_ms = now_millis();
    lease.lease_ms = lease_ms_;
    write_service_lease(store_, lease);
    std::string task;
    {
      std::lock_guard<std::mutex> lock(task_mutex_);
      task = current_task_;
    }
    write_heartbeat(store_, task, identity_, lease_ms_);
    sleep_millis(heartbeat_ms_);
  }
}

std::optional<TaskRecord> next_queued_task(const LabStore& store) {
  for (const auto& task : store.list_tasks()) {
    if (task.state == TaskState::Queued) {
      return task;
    }
  }
  return std::nullopt;
}

TaskRunResult run_task(LabStore& store, std::string task_id,
                       const ProcessIdentity& identity,
                       const RunnerOptions& options,
                       HeartbeatLoop& heartbeat) {
  TaskRunResult result;
  result.task_id = task_id;
  if (options.fuzzer.empty() || ::access(options.fuzzer.c_str(), X_OK) != 0) {
    result.error = "fuzzer is not executable: " + options.fuzzer.string();
    return result;
  }

  TaskRecord task;
  {
    FileLock lock(store.state_lock_path(), true);
    if (!lock.acquired()) {
      result.error = "cannot lock lab state";
      return result;
    }
    const auto current = store.read_task(task_id);
    if (!current || current->state != TaskState::Queued) {
      result.error = "task is not queued";
      return result;
    }
    task = *current;
    const auto now = now_millis();
    task.state = TaskState::Running;
    task.attempt += 1;
    task.owner = identity;
    task.lease_ms = options.lease_ms;
    task.lease_until_ms = now + options.lease_ms;
    task.heartbeat_ms = now;
    task.last_error.clear();
    task.updated_ms = now;
    if (!store.write_task(task)) {
      result.error = "cannot acquire task lease";
      return result;
    }
  }
  result.claimed = true;
  heartbeat.set_task(task.id);

  const auto entries = store.read_manifest(task.id);
  if (entries.empty() || static_cast<int>(entries.size()) != task.input_count) {
    result.error = "task input manifest is missing or incomplete";
    task.state = TaskState::Failed;
    task.last_error = result.error;
    task.updated_ms = now_millis();
    update_task(store, task);
    heartbeat.clear_task();
    return result;
  }

  auto progress = store.read_progress(task.id);
  auto started = started_indices(progress);
  task.findings = completed_findings(progress);
  task.processed_count = static_cast<int>(started.size());
  for (std::size_t index = 0; index < entries.size(); ++index) {
    if (entries[index].index != static_cast<int>(index)) {
      result.error = "task input manifest has a non-contiguous index";
      task.state = TaskState::Failed;
      task.last_error = result.error;
      task.updated_ms = now_millis();
      update_task(store, task);
      heartbeat.clear_task();
      return result;
    }
  }

  for (const auto& entry : entries) {
    if (started.contains(entry.index)) {
      ++result.skipped;
      continue;
    }
    const auto input_path = store.input_path(task.id, entry);
    if (sha256_file_hex(input_path.string()) != entry.sha256) {
      result.error = "input digest mismatch at index " +
                     std::to_string(entry.index);
      task.state = TaskState::Failed;
      task.last_error = result.error;
      task.updated_ms = now_millis();
      update_task(store, task);
      heartbeat.clear_task();
      return result;
    }
    const auto corpus_path =
        store.task_dir(task.id) / "corpus" / std::to_string(entry.index);
    const auto seed_path = corpus_path / "seed";
    const auto input_content = read_file(input_path);
    if (!input_content || !ensure_directory(corpus_path) ||
        !write_file(seed_path, *input_content)) {
      result.error = "cannot prepare corpus at index " +
                     std::to_string(entry.index);
      task.state = TaskState::Failed;
      task.last_error = result.error;
      task.updated_ms = now_millis();
      update_task(store, task);
      heartbeat.clear_task();
      return result;
    }

    ProgressRecord started_record;
    started_record.kind = ProgressKind::Started;
    started_record.index = entry.index;
    started_record.sha256 = entry.sha256;
    started_record.at_ms = now_millis();
    started_record.instance_id = identity.instance_id;
    if (!store.append_progress(task.id, started_record)) {
      result.error = "cannot commit consume intent at index " +
                     std::to_string(entry.index);
      task.state = TaskState::Failed;
      task.last_error = result.error;
      task.updated_ms = now_millis();
      update_task(store, task);
      heartbeat.clear_task();
      return result;
    }

    const int exit_code = execute_fuzzer(
        options, task, corpus_path, store.log_path(task.id, entry.index),
        store.artifacts_path(task.id));
    ++result.consumed;
    ProgressRecord done_record;
    done_record.kind = ProgressKind::Done;
    done_record.index = entry.index;
    done_record.sha256 = entry.sha256;
    done_record.exit_code = exit_code;
    done_record.at_ms = now_millis();
    done_record.instance_id = identity.instance_id;
    if (!store.append_progress(task.id, done_record)) {
      result.error = "cannot commit input result at index " +
                     std::to_string(entry.index);
      task.state = TaskState::Failed;
      task.last_error = result.error;
      task.updated_ms = now_millis();
      update_task(store, task);
      heartbeat.clear_task();
      return result;
    }
    if (exit_code != 0) {
      ++result.findings;
    }
    task.findings = completed_findings(store.read_progress(task.id));
    task.processed_count = static_cast<int>(started.size()) + result.consumed;
    task.updated_ms = now_millis();
    update_task(store, task);

    if (options.crash_after_consume > 0 &&
        result.consumed == options.crash_after_consume) {
      ::kill(::getpid(), SIGKILL);
    }
  }

  const auto final_progress = store.read_progress(task.id);
  task.processed_count = static_cast<int>(started_indices(final_progress).size());
  task.findings = completed_findings(final_progress);
  task.state = TaskState::Completed;
  task.updated_ms = now_millis();
  task.lease_until_ms = 0;
  task.heartbeat_ms = task.updated_ms;
  task.last_error.clear();
  if (!update_task(store, task)) {
    result.error = "cannot commit completed task";
    heartbeat.clear_task();
    return result;
  }
  result.completed = true;
  result.findings = task.findings;
  heartbeat.clear_task();
  return result;
}

}  // namespace fuzzlab
