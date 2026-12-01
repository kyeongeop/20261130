#pragma once

#include <atomic>
#include <map>
#include <mutex>
#include <string>

#include "fuzzlab/cgroup.hpp"
#include "fuzzlab/ipc.hpp"
#include "fuzzlab/priority_queue.hpp"
#include "fuzzlab/proto.hpp"
#include "fuzzlab/store.hpp"
#include "fuzzlab/types.hpp"

namespace fuzzlab {

class Scheduler {
 public:
  explicit Scheduler(Store& store);

  bool start(std::string& error);
  void run();
  void stop();

  proto::Message handle(const proto::Message& request);

 private:
  proto::Message submitTask(const proto::Message& request);
  proto::Message pauseTask(const proto::Message& request);
  proto::Message resumeTask(const proto::Message& request);
  proto::Message cancelTask(const proto::Message& request);
  proto::Message listTasks(const proto::Message& request);
  proto::Message taskInfo(const proto::Message& request);
  proto::Message setLimits(const proto::Message& request);
  proto::Message getLimits(const proto::Message& request);
  proto::Message removeRecord(const proto::Message& request);

  void reconcileAfterRestart();
  void terminateAllChildren();
  void reapChildren();
  void launchReadyTasks();
  bool launchTask(Task& task);
  bool spawnFuzzer(Task& task);
  void handleExit(Task& task, int status);
  bool requestPause(Task& task);
  bool requestResume(Task& task);
  bool requestCancel(Task& task, const std::string& reason);
  void cleanupCancelled(const Task& task);
  void persistLocked();
  void persistLimitsLocked();

  std::size_t activeCountLocked() const;
  std::uint64_t reservedMemoryLocked() const;
  Task* findLocked(const std::string& id);

  Store& store_;
  std::mutex mutex_;
  std::map<std::string, Task> tasks_;
  PriorityQueue queue_;
  ResourceLimits limits_;
  std::uint64_t nextSeq_ = 1;
  std::atomic<bool> running_{false};
  bool cgroupAvailable_ = false;
  ipc::Server server_;
};

}  // namespace fuzzlab
