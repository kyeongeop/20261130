#include "fuzzlab/scheduler.hpp"

#include <cerrno>
#include <csignal>
#include <sys/wait.h>
#include <unistd.h>

#include "fuzzlab/log.hpp"
#include "fuzzlab/util.hpp"

namespace fuzzlab {

proto::Message Scheduler::pauseTask(const proto::Message& request) {
  proto::Message response;
  Task* task = findLocked(request.get("id"));
  if (task == nullptr) {
    response.set("ok", "0");
    response.set("error", "no such task");
    return response;
  }
  if (task->state == TaskState::Queued) {
    queue_.remove(task->id);
    task->state = TaskState::Paused;
    task->updatedAt = util::nowMillis();
    persistLocked();
    response.set("ok", "1");
    response.set("state", toString(task->state));
    log::info("paused queued task " + task->id + " before launch");
    return response;
  }
  if (task->state != TaskState::Running) {
    response.set("ok", "0");
    response.set("error",
                 "task is " + std::string(toString(task->state)) +
                     ", only RUNNING/QUEUED tasks can pause");
    return response;
  }
  if (!requestPause(*task)) {
    response.set("ok", "0");
    response.set("error", "SIGSTOP delivery failed: " + util::errnoText(errno));
    return response;
  }
  task->state = TaskState::Paused;
  task->updatedAt = util::nowMillis();
  persistLocked();
  response.set("ok", "1");
  response.set("state", toString(task->state));
  log::info("paused " + task->id);
  return response;
}

proto::Message Scheduler::resumeTask(const proto::Message& request) {
  proto::Message response;
  Task* task = findLocked(request.get("id"));
  if (task == nullptr) {
    response.set("ok", "0");
    response.set("error", "no such task");
    return response;
  }
  if (task->state != TaskState::Paused) {
    response.set("ok", "0");
    response.set("error", "task is not paused");
    return response;
  }
  if (task->pid > 0) {
    if (!requestResume(*task)) {
      response.set("ok", "0");
      response.set("error",
                   "SIGCONT delivery failed: " + util::errnoText(errno));
      return response;
    }
    task->state = TaskState::Running;
  } else {
    task->state = TaskState::Queued;
    queue_.enqueue(task->id, task->priority, task->seq);
  }
  task->updatedAt = util::nowMillis();
  persistLocked();
  response.set("ok", "1");
  response.set("state", toString(task->state));
  log::info("resumed " + task->id);
  return response;
}

proto::Message Scheduler::cancelTask(const proto::Message& request) {
  proto::Message response;
  Task* task = findLocked(request.get("id"));
  if (task == nullptr) {
    response.set("ok", "0");
    response.set("error", "no such task");
    return response;
  }
  if (task->state == TaskState::Cancelled ||
      task->state == TaskState::Completed ||
      task->state == TaskState::Failed) {
    response.set("ok", "0");
    response.set("error", "task already finished");
    return response;
  }

  const std::string reason = request.get("reason", "user requested cancel");
  if (task->state == TaskState::Queued ||
      (task->state == TaskState::Paused && task->pid <= 0)) {
    queue_.remove(task->id);
    task->state = TaskState::Cancelled;
    task->cancelReason = reason;
    task->updatedAt = util::nowMillis();
    cleanupCancelled(*task);
    persistLocked();
  } else {
    task->state = TaskState::Cancelled;
    task->updatedAt = util::nowMillis();
    persistLocked();
    if (!requestCancel(*task, reason)) {
      response.set("ok", "0");
      response.set("error", "terminate failed: " + util::errnoText(errno));
      return response;
    }
    task->cancelReason = reason;
  }
  response.set("ok", "1");
  response.set("state", toString(task->state));
  log::info("cancel requested for " + task->id);
  return response;
}

bool Scheduler::requestPause(Task& task) {
  return ::kill(-task.pid, SIGSTOP) == 0 || errno == ESRCH;
}

bool Scheduler::requestResume(Task& task) {
  return ::kill(-task.pid, SIGCONT) == 0 || errno == ESRCH;
}

bool Scheduler::requestCancel(Task& task, const std::string& reason) {
  (void)reason;
  if (task.pid <= 0) return true;
  if (task.state == TaskState::Paused) {
    ::kill(-task.pid, SIGCONT);
  }
  if (::kill(-task.pid, SIGTERM) != 0 && errno != ESRCH) return false;

  for (int attempt = 0; attempt < 50; ++attempt) {
    int status = 0;
    pid_t waited = ::waitpid(task.pid, &status, WNOHANG);
    if (waited == task.pid) {
      handleExit(task, status);
      return true;
    }
    if (waited < 0) return errno == ECHILD;
    struct timespec ts {
      0, 100 * 1000 * 1000
    };
    nanosleep(&ts, nullptr);
  }
  if (::kill(-task.pid, SIGKILL) != 0 && errno != ESRCH) return false;
  int status = 0;
  ::waitpid(task.pid, &status, 0);
  handleExit(task, status);
  return true;
}

void Scheduler::cleanupCancelled(const Task& task) {
  if (util::pathExists(task.scratchDir()) &&
      !util::removeAll(task.scratchDir())) {
    log::warn("could not remove scratch dir " + task.scratchDir());
  } else {
    log::info("removed scratch " + task.scratchDir() + ", log retained at " +
              task.logPath());
  }
}

void Scheduler::reapChildren() {
  for (;;) {
    int status = 0;
    const pid_t pid = ::waitpid(-1, &status, WNOHANG);
    if (pid <= 0) return;
    for (auto& [id, task] : tasks_) {
      (void)id;
      if (task.pid == pid) {
        handleExit(task, status);
        break;
      }
    }
  }
}

void Scheduler::handleExit(Task& task, int status) {
  const bool cancelled = task.state == TaskState::Cancelled;
  if (WIFEXITED(status)) {
    task.exitCode = WEXITSTATUS(status);
    if (cancelled) task.state = TaskState::Cancelled;
    else if (task.exitCode == 0) task.state = TaskState::Completed;
    else task.state = TaskState::Failed;
  } else if (WIFSIGNALED(status)) {
    task.exitCode = 128 + WTERMSIG(status);
    task.state = cancelled ? TaskState::Cancelled : TaskState::Failed;
  }
  task.updatedAt = util::nowMillis();
  task.pid = -1;

  if (task.state == TaskState::Cancelled) cleanupCancelled(task);
  cgroup::removeTaskGroup(cgroup::taskGroupRoot() + "/" + task.id);
  persistLocked();
  log::info("task " + task.id + " exited -> " + toString(task.state) +
            " (code=" + std::to_string(task.exitCode) + ")");
}

}  // namespace fuzzlab
