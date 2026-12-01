#pragma once

#include "fuzzlab/common.h"
#include "fuzzlab/store.h"

#include <atomic>
#include <filesystem>
#include <mutex>
#include <optional>
#include <string>
#include <thread>

namespace fuzzlab {

struct RunnerOptions {
  std::filesystem::path fuzzer;
  Millis lease_ms = 4000;
  Millis heartbeat_ms = 1000;
  int crash_after_consume = 0;
};

struct TaskRunResult {
  std::string task_id;
  bool completed = false;
  bool claimed = false;
  int consumed = 0;
  int skipped = 0;
  int findings = 0;
  std::string error;
};

class HeartbeatLoop {
 public:
  HeartbeatLoop(const LabStore& store, ProcessIdentity identity,
                Millis lease_ms, Millis heartbeat_ms);
  ~HeartbeatLoop();
  HeartbeatLoop(const HeartbeatLoop&) = delete;
  HeartbeatLoop& operator=(const HeartbeatLoop&) = delete;

  void start();
  void stop();
  void set_task(std::string task_id);
  void clear_task();

 private:
  void run();

  const LabStore& store_;
  ProcessIdentity identity_;
  Millis lease_ms_;
  Millis heartbeat_ms_;
  Millis started_ms_;
  std::atomic<bool> stopping_{false};
  std::thread thread_;
  std::mutex task_mutex_;
  std::string current_task_;
};

std::optional<TaskRecord> next_queued_task(const LabStore& store);

TaskRunResult run_task(LabStore& store, std::string task_id,
                       const ProcessIdentity& identity,
                       const RunnerOptions& options,
                       HeartbeatLoop& heartbeat);

}  // namespace fuzzlab
