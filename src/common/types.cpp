#include "fuzzlab/types.hpp"

namespace fuzzlab {

const char* toString(TaskState state) {
  switch (state) {
    case TaskState::Queued: return "QUEUED";
    case TaskState::Running: return "RUNNING";
    case TaskState::Paused: return "PAUSED";
    case TaskState::Cancelled: return "CANCELLED";
    case TaskState::Completed: return "COMPLETED";
    case TaskState::Failed: return "FAILED";
  }
  return "UNKNOWN";
}

bool parseTaskState(std::string_view text, TaskState& out) {
  if (text == "QUEUED") { out = TaskState::Queued; return true; }
  if (text == "RUNNING") { out = TaskState::Running; return true; }
  if (text == "PAUSED") { out = TaskState::Paused; return true; }
  if (text == "CANCELLED") { out = TaskState::Cancelled; return true; }
  if (text == "COMPLETED") { out = TaskState::Completed; return true; }
  if (text == "FAILED") { out = TaskState::Failed; return true; }
  return false;
}

}  // namespace fuzzlab
