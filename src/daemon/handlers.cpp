#include "fuzzlab/scheduler.hpp"

#include <filesystem>
#include <sstream>

#include "fuzzlab/log.hpp"
#include "fuzzlab/util.hpp"

namespace fuzzlab {

proto::Message Scheduler::submitTask(const proto::Message& request) {
  proto::Message response;
  const std::string binary = request.get("binary");
  if (binary.empty()) {
    response.set("ok", "0");
    response.set("error", "binary is required");
    return response;
  }
  if (!util::pathExists(binary)) {
    response.set("ok", "0");
    response.set("error", "binary not found: " + binary);
    return response;
  }

  std::error_code ec;
  std::filesystem::path resolved =
      std::filesystem::weakly_canonical(binary, ec);

  Task task;
  task.seq = nextSeq_++;
  task.id = util::newTaskId(task.seq);
  task.name = request.get("name", task.id);
  task.binary = ec ? binary : resolved.string();
  task.args = util::splitArgs(request.get("args"));
  task.corpusDir = request.get("corpus");
  task.workDir = store_.workDir();
  task.priority = std::stoi(request.get("priority", "0"));
  task.state = TaskState::Queued;
  task.createdAt = task.updatedAt = util::nowMillis();

  bool sizeOk = true;
  const std::string memText = request.get("mem", "");
  task.memoryLimitBytes =
      memText.empty() ? limits_.memoryLimitBytes
                      : util::parseSize(memText, sizeOk);
  if (!sizeOk) {
    response.set("ok", "0");
    response.set("error", "invalid memory size: " + memText);
    return response;
  }

  if (!util::makeDirs(task.taskDir()) ||
      !util::makeDirs(task.scratchDir()) ||
      !util::makeDirs(task.artifactDir()) ||
      !util::makeDirs(task.localCorpusDir()) ||
      !util::writeFile(task.logPath(), "")) {
    response.set("ok", "0");
    response.set("error", "cannot create task directory under " + task.taskDir());
    return response;
  }

  tasks_[task.id] = task;
  queue_.enqueue(task.id, task.priority, task.seq);

  std::string seqError;
  store_.saveSeq(nextSeq_ - 1, seqError);
  persistLocked();
  log::info("submitted " + task.id + " (" + task.name + ") priority=" +
            std::to_string(task.priority));

  response.set("ok", "1");
  response.set("id", task.id);
  response.set("state", toString(task.state));
  response.set("task_dir", task.taskDir());
  return response;
}

proto::Message Scheduler::listTasks(const proto::Message&) {
  proto::Message response;
  response.set("ok", "1");
  std::map<std::string, std::size_t> queuePosition;
  std::size_t position = 1;
  for (const auto& key : queue_.snapshot()) {
    queuePosition[key.id] = position++;
  }
  std::ostringstream body;
  for (const auto& [id, task] : tasks_) {
    const auto queuedAt = queuePosition.find(id);
    body << task.id << '\t' << toString(task.state) << '\t' << task.priority
         << '\t' << task.name << '\t' << util::formatTime(task.createdAt)
         << '\t'
         << (queuedAt == queuePosition.end() ? "-"
                                             : std::to_string(queuedAt->second))
         << '\n';
  }
  response.set("tasks", body.str());
  response.set("queued", std::to_string(queue_.size()));
  response.set("running", std::to_string(activeCountLocked()));
  return response;
}

proto::Message Scheduler::taskInfo(const proto::Message& request) {
  proto::Message response;
  Task* task = findLocked(request.get("id"));
  if (task == nullptr) {
    response.set("ok", "0");
    response.set("error", "no such task");
    return response;
  }
  response.set("ok", "1");
  response.set("id", task->id);
  response.set("name", task->name);
  response.set("state", toString(task->state));
  response.set("priority", std::to_string(task->priority));
  response.set("binary", task->binary);
  response.set("pid", std::to_string(task->pid));
  response.set("exit_code", std::to_string(task->exitCode));
  response.set("memory", util::formatSize(task->memoryLimitBytes));
  response.set("created", util::formatTime(task->createdAt));
  response.set("updated", util::formatTime(task->updatedAt));
  response.set("task_dir", task->taskDir());
  response.set("log", task->logPath());
  response.set("reason", task->cancelReason);
  std::ostringstream args;
  for (std::size_t i = 0; i < task->args.size(); ++i) {
    if (i) args << ' ';
    args << util::shellQuote(task->args[i]);
  }
  response.set("args", args.str());
  return response;
}

proto::Message Scheduler::getLimits(const proto::Message&) {
  proto::Message response;
  response.set("ok", "1");
  response.set("max_concurrent", std::to_string(limits_.maxConcurrent));
  response.set("memory_limit_bytes",
               std::to_string(limits_.memoryLimitBytes));
  response.set("memory_limit", util::formatSize(limits_.memoryLimitBytes));
  response.set("cpu_seconds_per_task",
               std::to_string(limits_.cpuSecondsPerTask));
  response.set("cgroup", cgroupAvailable_ ? "on" : "off (rlimit)");
  return response;
}

proto::Message Scheduler::setLimits(const proto::Message& request) {
  proto::Message response;
  if (request.has("max_concurrent")) {
    const int value = std::stoi(request.get("max_concurrent"));
    if (value < 1) {
      response.set("ok", "0");
      response.set("error", "max_concurrent must be >= 1");
      return response;
    }
    limits_.maxConcurrent = static_cast<std::uint32_t>(value);
  }
  if (request.has("memory_limit")) {
    bool ok = true;
    const std::uint64_t value =
        util::parseSize(request.get("memory_limit"), ok);
    if (!ok) {
      response.set("ok", "0");
      response.set("error", "invalid memory_limit");
      return response;
    }
    limits_.memoryLimitBytes = value;
  }
  if (request.has("cpu_seconds_per_task")) {
    limits_.cpuSecondsPerTask =
        static_cast<std::uint32_t>(std::stoul(
            request.get("cpu_seconds_per_task")));
  }
  persistLimitsLocked();
  log::info("resource limits updated: concurrency=" +
            std::to_string(limits_.maxConcurrent));
  return getLimits(request);
}

proto::Message Scheduler::removeRecord(const proto::Message& request) {
  proto::Message response;
  const std::string id = request.get("id");
  auto it = tasks_.find(id);
  if (it == tasks_.end()) {
    response.set("ok", "0");
    response.set("error", "no such task");
    return response;
  }
  if (it->second.state == TaskState::Running ||
      it->second.state == TaskState::Paused ||
      it->second.state == TaskState::Queued) {
    response.set("ok", "0");
    response.set("error", "cancel the task before removing its record");
    return response;
  }
  tasks_.erase(it);
  queue_.remove(id);
  persistLocked();
  response.set("ok", "1");
  return response;
}

}  // namespace fuzzlab
