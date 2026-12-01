#include "fuzzlab/store.hpp"

#include <cerrno>
#include <fstream>
#include <sstream>
#include <utility>

#include "fuzzlab/base64.hpp"
#include "fuzzlab/log.hpp"
#include "fuzzlab/util.hpp"

namespace fuzzlab {
namespace {

std::string b64(const std::string& value) { return base64::encode(value); }

bool unb64(const std::string& value, std::string& out) {
  return base64::decode(value, out);
}

template <typename T>
std::string num(T value) {
  return std::to_string(static_cast<long long>(value));
}

void putField(std::ostringstream& out, const std::string& key,
              const std::string& value) {
  out << key << '=' << b64(value) << '\n';
}

bool getField(const std::map<std::string, std::string>& fields,
              const std::string& key, std::string& out) {
  auto it = fields.find(key);
  if (it == fields.end()) return false;
  return unb64(it->second, out);
}

}  // namespace

Store::Store(std::string workDir) : workDir_(std::move(workDir)) {}

bool Store::init(std::string& error) {
  if (!util::makeDirs(stateDir())) {
    error = "cannot create state dir " + stateDir();
    return false;
  }
  if (!util::makeDirs(workDir_ + "/tasks")) {
    error = "cannot create tasks dir";
    return false;
  }
  return true;
}

std::string serializeTask(const Task& task) {
  std::ostringstream out;
  out << "[task]\n";
  putField(out, "id", task.id);
  putField(out, "name", task.name);
  putField(out, "binary", task.binary);
  std::string args;
  for (std::size_t i = 0; i < task.args.size(); ++i) {
    if (i) args.push_back('\n');
    args += task.args[i];
  }
  putField(out, "args", args);
  putField(out, "corpus", task.corpusDir);
  putField(out, "workdir", task.workDir);
  putField(out, "priority", num(task.priority));
  putField(out, "state", num(static_cast<int>(task.state)));
  putField(out, "seq", num(task.seq));
  putField(out, "created", num(task.createdAt));
  putField(out, "updated", num(task.updatedAt));
  putField(out, "mem", num(task.memoryLimitBytes));
  putField(out, "pid", num(task.pid));
  putField(out, "exit", num(task.exitCode));
  putField(out, "reason", task.cancelReason);
  out << '\n';
  return out.str();
}

bool parseTask(const std::string& block, Task& out) {
  std::map<std::string, std::string> fields;
  std::istringstream in(block);
  std::string line;
  bool headerSeen = false;
  while (std::getline(in, line)) {
    if (line.empty()) continue;
    if (line == "[task]") {
      headerSeen = true;
      continue;
    }
    const std::size_t eq = line.find('=');
    if (eq == std::string::npos) return false;
    fields[line.substr(0, eq)] = line.substr(eq + 1);
  }
  if (!headerSeen) return false;

  Task task;
  std::string text;
  if (!getField(fields, "id", task.id) || task.id.empty()) return false;
  getField(fields, "name", task.name);
  if (!getField(fields, "binary", task.binary)) return false;
  if (getField(fields, "args", text) && !text.empty()) {
    std::size_t start = 0;
    while (true) {
      std::size_t nl = text.find('\n', start);
      task.args.push_back(text.substr(start, nl == std::string::npos
                                                ? std::string::npos
                                                : nl - start));
      if (nl == std::string::npos) break;
      start = nl + 1;
    }
  }
  getField(fields, "corpus", task.corpusDir);
  if (!getField(fields, "workdir", task.workDir)) return false;

  auto asInt = [&](const std::string& key, long long fallback) {
    auto it = fields.find(key);
    if (it == fields.end()) return fallback;
    std::string decoded;
    if (!unb64(it->second, decoded)) return fallback;
    try {
      return std::stoll(decoded);
    } catch (...) {
      return fallback;
    }
  };
  task.priority = static_cast<std::int32_t>(asInt("priority", 0));
  task.state = static_cast<TaskState>(asInt("state", 0));
  task.seq = static_cast<std::uint64_t>(asInt("seq", 0));
  task.createdAt = static_cast<std::uint64_t>(asInt("created", 0));
  task.updatedAt = static_cast<std::uint64_t>(asInt("updated", 0));
  task.memoryLimitBytes = static_cast<std::uint64_t>(asInt("mem", 0));
  task.pid = static_cast<pid_t>(asInt("pid", -1));
  task.exitCode = static_cast<int>(asInt("exit", 0));
  getField(fields, "reason", task.cancelReason);
  out = std::move(task);
  return true;
}

std::map<std::string, Task> Store::loadTasks(std::string& error) {
  std::map<std::string, Task> tasks;
  std::ifstream file(tasksFile());
  if (!file) return tasks;

  std::string block;
  std::string line;
  while (std::getline(file, line)) {
    if (line.empty()) {
      if (!block.empty()) {
        Task task;
        if (parseTask(block, task)) tasks[task.id] = std::move(task);
        else log::warn("skipping malformed task record");
        block.clear();
      }
      continue;
    }
    block += line;
    block.push_back('\n');
  }
  if (!block.empty()) {
    Task task;
    if (parseTask(block, task)) tasks[task.id] = std::move(task);
  }
  (void)error;
  return tasks;
}

bool Store::saveTasks(const std::map<std::string, Task>& tasks,
                      std::string& error) {
  std::ostringstream out;
  for (const auto& [id, task] : tasks) {
    (void)id;
    out << serializeTask(task);
  }
  const std::string target = tasksFile();
  const std::string tmp = target + ".tmp";
  if (!util::writeFile(tmp, out.str())) {
    error = "cannot write " + tmp;
    return false;
  }
  if (std::rename(tmp.c_str(), target.c_str()) != 0) {
    error = "rename tasks.db: " + util::errnoText(errno);
    return false;
  }
  return true;
}

ResourceLimits Store::loadConfig(std::string& error) {
  ResourceLimits limits;
  std::ifstream file(configFile());
  if (!file) return limits;
  std::string key;
  std::uint64_t value;
  while (file >> key >> value) {
    if (key == "max_concurrent")
      limits.maxConcurrent = static_cast<std::uint32_t>(value);
    else if (key == "memory_limit_bytes")
      limits.memoryLimitBytes = value;
    else if (key == "cpu_seconds_per_task")
      limits.cpuSecondsPerTask = static_cast<std::uint32_t>(value);
  }
  (void)error;
  return limits;
}

bool Store::saveConfig(const ResourceLimits& limits, std::string& error) {
  std::ostringstream out;
  out << "max_concurrent " << limits.maxConcurrent << '\n'
      << "memory_limit_bytes " << limits.memoryLimitBytes << '\n'
      << "cpu_seconds_per_task " << limits.cpuSecondsPerTask << '\n';
  if (!util::writeFile(configFile() + ".tmp", out.str())) {
    error = "cannot write config tmp";
    return false;
  }
  if (std::rename((configFile() + ".tmp").c_str(), configFile().c_str()) != 0) {
    error = "rename config: " + util::errnoText(errno);
    return false;
  }
  return true;
}

std::uint64_t Store::loadSeq(std::string& error) {
  std::ifstream file(stateDir() + "/seq");
  std::uint64_t seq = 0;
  if (file) file >> seq;
  (void)error;
  return seq;
}

bool Store::saveSeq(std::uint64_t seq, std::string& error) {
  if (!util::writeFile(stateDir() + "/seq.tmp", std::to_string(seq))) {
    error = "cannot write seq tmp";
    return false;
  }
  if (std::rename((stateDir() + "/seq.tmp").c_str(),
                  (stateDir() + "/seq").c_str()) != 0) {
    error = "rename seq: " + util::errnoText(errno);
    return false;
  }
  return true;
}

}  // namespace fuzzlab
