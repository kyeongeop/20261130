#pragma once

#include "fuzzlab/common.h"
#include "fuzzlab/store.h"

#include <optional>
#include <string>
#include <vector>

namespace fuzzlab {

struct ServiceLease {
  ProcessIdentity owner;
  Millis started_ms = 0;
  Millis heartbeat_ms = 0;
  Millis lease_ms = 0;
};

struct RecoveryReport {
  RecoveryCounts counts;
  std::vector<std::string> requeued_ids;
  std::vector<std::string> still_running_ids;
};

bool write_service_lease(const LabStore& store, const ServiceLease& lease);
std::optional<ServiceLease> read_service_lease(const LabStore& store);

bool task_lease_is_live(const LabStore& store, const TaskRecord& task,
                        Millis now);
RecoveryReport recover_tasks(LabStore& store, Millis now);

}  // namespace fuzzlab
