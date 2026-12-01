#include "fuzzlab/recovery.h"

#include <algorithm>
#include <map>
#include <set>
#include <sstream>

namespace fuzzlab {
namespace {

std::optional<std::map<std::string, std::string>> parse_fields(
    std::string_view text) {
  std::map<std::string, std::string> fields;
  for (const auto& line : split(text, '\n')) {
    if (line.empty()) {
      continue;
    }
    const auto equals = line.find('=');
    if (equals == std::string::npos) {
      return std::nullopt;
    }
    fields[line.substr(0, equals)] = line.substr(equals + 1U);
  }
  return fields;
}

Millis heartbeat_from_file(const LabStore& store, const TaskRecord& task) {
  const auto text = read_file(store.heartbeat_path(task.id));
  if (!text) {
    return 0;
  }
  const auto fields = parse_fields(*text);
  if (!fields) {
    return 0;
  }
  const auto found = fields->find("ms");
  const auto instance = fields->find("instance");
  std::int64_t value = 0;
  if (found == fields->end() || !parse_i64(found->second, value) ||
      (instance != fields->end() && !task.owner.instance_id.empty() &&
       instance->second != task.owner.instance_id)) {
    return 0;
  }
  return value;
}

int started_input_count(const std::vector<ProgressRecord>& records) {
  std::set<int> indices;
  for (const auto& record : records) {
    if (record.kind == ProgressKind::Started) {
      indices.insert(record.index);
    }
  }
  return static_cast<int>(indices.size());
}

}  // namespace

bool write_service_lease(const LabStore& store, const ServiceLease& lease) {
  std::ostringstream output;
  output << "instance=" << lease.owner.instance_id << '\n'
         << "pid=" << lease.owner.pid << '\n'
         << "boot_id=" << lease.owner.boot_id << '\n'
         << "start_ticks=" << lease.owner.start_ticks << '\n'
         << "started_ms=" << lease.started_ms << '\n'
         << "heartbeat_ms=" << lease.heartbeat_ms << '\n'
         << "lease_until_ms=" << lease.heartbeat_ms + lease.lease_ms << '\n'
         << "lease_ms=" << lease.lease_ms << '\n';
  return atomic_write_file(store.service_lease_path(), output.str());
}

std::optional<ServiceLease> read_service_lease(const LabStore& store) {
  const auto text = read_file(store.service_lease_path());
  if (!text) {
    return std::nullopt;
  }
  const auto fields = parse_fields(*text);
  if (!fields) {
    return std::nullopt;
  }
  ServiceLease lease;
  const auto value = [&fields](std::string_view key) {
    const auto found = fields->find(std::string(key));
    return found == fields->end() ? std::string{} : found->second;
  };
  lease.owner.instance_id = value("instance");
  lease.owner.boot_id = value("boot_id");
  std::int64_t pid = 0;
  if (parse_i64(value("pid"), pid)) {
    lease.owner.pid = pid;
  }
  parse_u64(value("start_ticks"), lease.owner.start_ticks);
  parse_i64(value("started_ms"), lease.started_ms);
  parse_i64(value("heartbeat_ms"), lease.heartbeat_ms);
  parse_i64(value("lease_ms"), lease.lease_ms);
  return lease;
}

bool task_lease_is_live(const LabStore& store, const TaskRecord& task,
                        Millis now) {
  if (task.state != TaskState::Running || task.owner.pid <= 0) {
    return false;
  }
  const auto file_heartbeat = heartbeat_from_file(store, task);
  const auto heartbeat = std::max(task.heartbeat_ms, file_heartbeat);
  const auto lease_ms = task.lease_ms > 0 ? task.lease_ms : 4000;
  const auto lease_until = std::max(task.lease_until_ms, heartbeat + lease_ms);
  return heartbeat > 0 && lease_until > now && process_is_alive(task.owner);
}

RecoveryReport recover_tasks(LabStore& store, Millis now) {
  RecoveryReport report;
  FileLock lock(store.state_lock_path(), true);
  if (!lock.acquired()) {
    throw LabError("cannot lock lab state during recovery");
  }
  for (auto task : store.list_tasks()) {
    switch (task.state) {
      case TaskState::Queued:
        ++report.counts.queued;
        break;
      case TaskState::Failed:
        ++report.counts.failed;
        break;
      case TaskState::Completed:
        ++report.counts.completed;
        break;
      case TaskState::Running:
        if (task_lease_is_live(store, task, now)) {
          ++report.counts.running;
          report.still_running_ids.push_back(task.id);
          break;
        }
        ++report.counts.lost;
        task.last_error =
            "recovered after stale lease; unfinished inputs will resume";
        task.state = TaskState::Queued;
        task.processed_count =
            started_input_count(store.read_progress(task.id));
        task.updated_ms = now;
        task.lease_until_ms = 0;
        task.heartbeat_ms = 0;
        task.owner = {};
        if (!store.write_task(task)) {
          throw LabError("cannot requeue lost task: " + task.id);
        }
        ++report.counts.requeued;
        report.requeued_ids.push_back(task.id);
        break;
    }
  }
  return report;
}

}  // namespace fuzzlab
