#include "fuzzlab/scheduler.hpp"

#include <cerrno>
#include <csignal>
#include <cstdlib>
#include <fcntl.h>
#include <sys/resource.h>
#include <sys/stat.h>
#include <unistd.h>
#include <vector>

#include "fuzzlab/log.hpp"
#include "fuzzlab/util.hpp"

namespace fuzzlab {
namespace {

std::vector<char*> buildArgv(const Task& task) {
  std::vector<char*> argv;
  argv.push_back(const_cast<char*>(task.binary.c_str()));
  for (const std::string& arg : task.args) {
    argv.push_back(const_cast<char*>(arg.c_str()));
  }
  argv.push_back(nullptr);
  return argv;
}

}  // namespace

void Scheduler::launchReadyTasks() {
  while (activeCountLocked() < limits_.maxConcurrent &&
         !queue_.empty()) {
    const std::string id = queue_.frontId();
    Task* task = findLocked(id);
    if (task == nullptr) {
      queue_.dequeue();
      continue;
    }
    const std::uint64_t projected =
        reservedMemoryLocked() + task->memoryLimitBytes;
    if (limits_.memoryLimitBytes > 0 &&
        projected > limits_.memoryLimitBytes) {
      log::info("memory cap blocks " + id + " (projected " +
                util::formatSize(projected) + " > cap " +
                util::formatSize(limits_.memoryLimitBytes) + ")");
      return;
    }
    queue_.dequeue();
    if (!launchTask(*task)) {
      task->state = TaskState::Failed;
      task->cancelReason = "failed to spawn fuzzer";
      task->updatedAt = util::nowMillis();
      task->pid = -1;
      persistLocked();
    }
  }
}

bool Scheduler::launchTask(Task& task) {
  task.state = TaskState::Running;
  task.updatedAt = util::nowMillis();
  if (!spawnFuzzer(task)) {
    return false;
  }
  persistLocked();
  log::info("launched " + task.id + " pid=" + std::to_string(task.pid) +
            " priority=" + std::to_string(task.priority));
  return true;
}

bool Scheduler::spawnFuzzer(Task& task) {
  std::string cgroupError;
  std::string cgroupPath;
  if (cgroupAvailable_) {
    cgroupPath =
        cgroup::createTaskGroup(task.id, task.memoryLimitBytes, cgroupError);
    if (cgroupPath.empty()) log::warn(cgroupError);
  }

  const pid_t pid = ::fork();
  if (pid < 0) {
    log::error("fork failed: " + util::errnoText(errno));
    cgroup::removeTaskGroup(cgroupPath);
    return false;
  }

  if (pid == 0) {
    if (::setpgid(0, 0) != 0) {
      std::_Exit(127);
    }

    if (cgroupAvailable_ && !cgroupPath.empty()) {
      std::string joinError;
      if (!cgroup::join(cgroupPath, joinError)) {
        log::warn(joinError);
      }
    }

    if (!cgroupAvailable_ && task.memoryLimitBytes > 0) {
      const rlim_t limit = static_cast<rlim_t>(task.memoryLimitBytes);
      const rlimit memLimit{limit, limit};
      ::setrlimit(RLIMIT_AS, &memLimit);
      ::setrlimit(RLIMIT_DATA, &memLimit);
    }
    if (limits_.cpuSecondsPerTask > 0) {
      const rlim_t cpu = limits_.cpuSecondsPerTask;
      const rlimit cpuLimit{cpu, cpu};
      ::setrlimit(RLIMIT_CPU, &cpuLimit);
    }
    const rlimit coreLimit{0, 0};
    ::setrlimit(RLIMIT_CORE, &coreLimit);

    const int logFd =
        ::open(task.logPath().c_str(), O_WRONLY | O_CREAT | O_APPEND, 0644);
    if (logFd >= 0) {
      ::dup2(logFd, STDOUT_FILENO);
      ::dup2(logFd, STDERR_FILENO);
      if (logFd > STDERR_FILENO) ::close(logFd);
    }
    if (::chdir(task.scratchDir().c_str()) != 0) {
      std::_Exit(127);
    }

    std::vector<char*> argv = buildArgv(task);
    ::execv(task.binary.c_str(), argv.data());
    std::_Exit(127);
  }

  ::setpgid(pid, pid);
  task.pid = pid;
  return true;
}

}  // namespace fuzzlab
