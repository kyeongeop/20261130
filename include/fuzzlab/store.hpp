#pragma once

#include <map>
#include <string>

#include "fuzzlab/types.hpp"

namespace fuzzlab {

class Store {
 public:
  explicit Store(std::string workDir);

  bool init(std::string& error);

  std::string workDir() const { return workDir_; }
  std::string stateDir() const { return workDir_ + "/state"; }
  std::string tasksFile() const { return stateDir() + "/tasks.db"; }
  std::string configFile() const { return stateDir() + "/config"; }
  std::string daemonLog() const { return workDir_ + "/daemon.log"; }
  std::string socketPath() const { return workDir_ + "/daemon.sock"; }

  std::map<std::string, Task> loadTasks(std::string& error);
  bool saveTasks(const std::map<std::string, Task>& tasks, std::string& error);

  ResourceLimits loadConfig(std::string& error);
  bool saveConfig(const ResourceLimits& limits, std::string& error);

  std::uint64_t loadSeq(std::string& error);
  bool saveSeq(std::uint64_t seq, std::string& error);

 private:
  std::string workDir_;
};

std::string serializeTask(const Task& task);
bool parseTask(const std::string& block, Task& out);

}  // namespace fuzzlab
