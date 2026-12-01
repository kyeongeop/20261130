#pragma once

#include <cstdint>
#include <string>

namespace fuzzlab::cgroup {

// Returns true when the current process can create child cgroups under the
// unified v2 hierarchy. When false, callers enforce limits via rlimit.
bool available();

// Creates a per-task leaf cgroup with a memory maximum. Returns the cgroup
// path on success, or an empty string on failure.
std::string createTaskGroup(const std::string& taskId,
                            std::uint64_t memoryLimitBytes,
                            std::string& error);

// Moves the current process into the given leaf cgroup. Called in the child
// after fork, before exec.
bool join(const std::string& cgroupPath, std::string& error);

// Removes a leaf cgroup created by createTaskGroup. Missing paths are fine.
void removeTaskGroup(const std::string& cgroupPath);

std::string taskGroupRoot();

}  // namespace fuzzlab::cgroup
