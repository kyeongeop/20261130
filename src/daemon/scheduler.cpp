#include "fuzzlab/scheduler.hpp"

#include <array>
#include <cerrno>
#include <csignal>
#include <cstdlib>
#include <fcntl.h>
#include <vector>
#include <sys/resource.h>
#include <sys/stat.h>
#include <sys/wait.h>
#include <unistd.h>

#include "fuzzlab/log.hpp"
#include "fuzzlab/util.hpp"

namespace fuzzlab {
namespace {

volatile std::sig_atomic_t g_sigTerm = 0;

void termHandler(int) { g_sigTerm = 1; }

void installSignalHandlers() {
  struct sigaction sa {};
  sa.sa_handler = termHandler;
  sigemptyset(&sa.sa_mask);
  sigaction(SIGTERM, &sa, nullptr);
  sigaction(SIGINT, &sa, nullptr);

  struct sigaction ignore {};
  ignore.sa_handler = SIG_IGN;
  sigemptyset(&ignore.sa_mask);
  sigaction(SIGPIPE, &ignore, nullptr);
}

}  // namespace

Scheduler::Scheduler(Store& store) : store_(store) {}

bool Scheduler::start(std::string& error) {
  installSignalHandlers();
  limits_ = store_.loadConfig(error);
  nextSeq_ = store_.loadSeq(error) + 1;
  tasks_ = store_.loadTasks(error);

  cgroupAvailable_ = cgroup::available();
  if (cgroupAvailable_) {
    log::info("cgroup v2 memory enforcement enabled at " +
              cgroup::taskGroupRoot());
  } else {
    log::info("cgroup v2 unavailable, enforcing memory with RLIMIT_AS");
  }

  reconcileAfterRestart();

  for (const auto& [id, task] : tasks_) {
    if (task.state == TaskState::Queued) {
      queue_.enqueue(id, task.priority, task.seq);
    }
  }

  if (!server_.listen(store_.socketPath(), error)) return false;
  persistLocked();
  running_ = true;
  log::info("scheduler started, " + std::to_string(queue_.size()) +
            " queued task(s)");
  return true;
}

void Scheduler::reconcileAfterRestart() {
  for (auto& [id, task] : tasks_) {
    if (task.state == TaskState::Running || task.state == TaskState::Paused) {
      task.state = TaskState::Failed;
      task.exitCode = -1;
      task.cancelReason = "interrupted by daemon restart";
      task.updatedAt = util::nowMillis();
      task.pid = -1;
      log::warn("task " + id + " was active when the daemon stopped");
    }
  }
}

void Scheduler::run() {
  while (running_ && !g_sigTerm) {
    {
      std::lock_guard lock(mutex_);
      reapChildren();
      launchReadyTasks();
    }

    for (int processed = 0; processed < 16; ++processed) {
      int connFd = server_.acceptConn();
      if (connFd < 0) break;
      proto::Message request;
      if (ipc::recvMessage(connFd, request)) {
        proto::Message response;
        {
          std::lock_guard lock(mutex_);
          response = handle(request);
        }
        if (!ipc::sendMessage(connFd, response)) {
          log::warn("failed to send IPC response");
        }
      }
      ::close(connFd);
    }
    struct timespec ts {
      0, 200 * 1000 * 1000
    };
    nanosleep(&ts, nullptr);
  }

  std::lock_guard lock(mutex_);
  terminateAllChildren();
  persistLocked();
  server_.close();
  log::info("scheduler stopped");
}

void Scheduler::terminateAllChildren() {
  std::vector<std::string> live;
  for (auto& [id, task] : tasks_) {
    if ((task.state == TaskState::Running ||
         task.state == TaskState::Paused) &&
        task.pid > 0) {
      live.push_back(id);
    }
  }
  for (const std::string& id : live) {
    Task& task = tasks_.at(id);
    task.cancelReason = "daemon shutting down";
    task.state = TaskState::Cancelled;
    requestCancel(task, task.cancelReason);
  }
  persistLocked();
}

void Scheduler::stop() {
  running_ = false;
  g_sigTerm = 1;
}

proto::Message Scheduler::handle(const proto::Message& request) {
  const std::string cmd = request.get("cmd");
  if (cmd == "submit") return submitTask(request);
  if (cmd == "pause") return pauseTask(request);
  if (cmd == "resume") return resumeTask(request);
  if (cmd == "cancel") return cancelTask(request);
  if (cmd == "list") return listTasks(request);
  if (cmd == "info") return taskInfo(request);
  if (cmd == "set-limits") return setLimits(request);
  if (cmd == "get-limits") return getLimits(request);
  if (cmd == "remove") return removeRecord(request);
  if (cmd == "ping") {
    proto::Message ok;
    ok.set("ok", "1");
    ok.set("pong", "fuzzlabd");
    return ok;
  }
  proto::Message err;
  err.set("ok", "0");
  err.set("error", "unknown command: " + cmd);
  return err;
}

void Scheduler::persistLocked() {
  std::string error;
  if (!store_.saveTasks(tasks_, error)) {
    log::error("persist tasks: " + error);
  }
}

void Scheduler::persistLimitsLocked() {
  std::string error;
  if (!store_.saveConfig(limits_, error)) {
    log::error("persist limits: " + error);
  }
}

Task* Scheduler::findLocked(const std::string& id) {
  auto it = tasks_.find(id);
  return it == tasks_.end() ? nullptr : &it->second;
}

std::size_t Scheduler::activeCountLocked() const {
  std::size_t count = 0;
  for (const auto& [id, task] : tasks_) {
    (void)id;
    if (task.state == TaskState::Running) ++count;
  }
  return count;
}

std::uint64_t Scheduler::reservedMemoryLocked() const {
  std::uint64_t total = 0;
  for (const auto& [id, task] : tasks_) {
    (void)id;
    if (task.state == TaskState::Running) {
      total += task.memoryLimitBytes;
    }
  }
  return total;
}

}  // namespace fuzzlab
