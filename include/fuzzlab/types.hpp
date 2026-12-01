#pragma once

#include <cstdint>
#include <string>
#include <string_view>
#include <sys/types.h>
#include <vector>

namespace fuzzlab {

enum class TaskState : std::uint8_t {
  Queued = 0,
  Running = 1,
  Paused = 2,
  Cancelled = 3,
  Completed = 4,
  Failed = 5,
};

const char* toString(TaskState state);
bool parseTaskState(std::string_view text, TaskState& out);

struct ResourceLimits {
  std::uint32_t maxConcurrent = 2;
  std::uint64_t memoryLimitBytes = 512ull * 1024 * 1024;
  std::uint32_t cpuSecondsPerTask = 0;
};

struct Task {
  std::string id;
  std::string name;
  std::string binary;
  std::vector<std::string> args;
  std::string corpusDir;
  std::string workDir;
  std::int32_t priority = 0;
  TaskState state = TaskState::Queued;
  std::uint64_t seq = 0;
  std::uint64_t createdAt = 0;
  std::uint64_t updatedAt = 0;
  std::uint64_t memoryLimitBytes = 0;
  pid_t pid = -1;
  int exitCode = 0;
  std::string cancelReason;

  std::string taskDir() const { return workDir + "/tasks/" + id; }
  std::string logPath() const { return taskDir() + "/fuzzer.log"; }
  std::string scratchDir() const { return taskDir() + "/scratch"; }
  std::string artifactDir() const { return taskDir() + "/artifacts"; }
  std::string localCorpusDir() const { return taskDir() + "/corpus"; }
};

}  // namespace fuzzlab
