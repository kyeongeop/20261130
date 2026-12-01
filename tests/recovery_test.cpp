#include "fuzzlab/common.h"
#include "fuzzlab/recovery.h"
#include "fuzzlab/sha256.h"
#include "fuzzlab/store.h"

#include <filesystem>
#include <iostream>
#include <stdexcept>
#include <string>
#include <vector>

namespace {

void require(bool condition, const std::string& message) {
  if (!condition) {
    throw std::runtime_error(message);
  }
}

class TemporaryDirectory {
 public:
  TemporaryDirectory() {
    path_ = std::filesystem::temp_directory_path() /
            ("fuzzlab-recovery-" + fuzzlab::random_hex(8));
    if (!std::filesystem::create_directories(path_)) {
      throw std::runtime_error("cannot create test directory");
    }
  }
  ~TemporaryDirectory() {
    std::error_code error;
    std::filesystem::remove_all(path_, error);
  }
  const std::filesystem::path& path() const { return path_; }

 private:
  std::filesystem::path path_;
};

void test_sha256() {
  require(fuzzlab::sha256_hex("") ==
              "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
          "empty SHA-256 mismatch");
  require(fuzzlab::sha256_hex("abc") ==
              "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
          "abc SHA-256 mismatch");
  require(fuzzlab::sha256_hex(std::string(55, 'x')) ==
              "d5e285683cd4efc02d021a5c62014694958901005d6f71e89e0989fac77e4072",
          "55-byte SHA-256 mismatch");
  require(fuzzlab::sha256_hex(std::string(56, 'x')) ==
              "04c26261370ee7541549d16dee320c723e3fd14671e66a099afe0a377c16888e",
          "56-byte SHA-256 mismatch");
  require(fuzzlab::sha256_hex(std::string(64, 'x')) ==
              "7ce100971f64e7001e8fe5a51973ecdfe1ced42befe7ee8d5fd6219506b5393c",
          "64-byte SHA-256 mismatch");
  require(fuzzlab::sha256_hex(std::string(1000, 'x')) ==
              "44f8354494a5ba03ba1792a8d3e9c534c47a9181980fde7a3f44b06ef2ae7c7f",
          "long SHA-256 mismatch");
}

void test_recovery() {
  TemporaryDirectory temporary;
  const auto first_path = temporary.path() / "first";
  const auto second_path = temporary.path() / "second";
  const auto third_path = temporary.path() / "third";
  require(fuzzlab::write_file(first_path, "first-input"), "write first");
  require(fuzzlab::write_file(second_path, "second-input"), "write second");
  require(fuzzlab::write_file(third_path, "third-input"), "write third");

  fuzzlab::LabStore store(temporary.path() / "lab");
  store.initialize();
  const std::vector<fuzzlab::BatchInput> first_batch = {
      {"first", first_path}};
  const auto lost_id = store.submit("lost", first_batch, 1);
  require(store.submit("lost-again", first_batch, 1) == lost_id,
          "identical batch was not deduplicated");

  const auto completed_id =
      store.submit("completed", {{"second", second_path}}, 1);
  const auto queued_id = store.submit("queued", {{"third", third_path}}, 1);

  const auto now = fuzzlab::now_millis();
  auto lost = *store.read_task(lost_id);
  lost.state = fuzzlab::TaskState::Running;
  lost.attempt = 1;
  lost.owner.pid = 2000000000;
  lost.owner.boot_id = "different-boot";
  lost.owner.start_ticks = 1;
  lost.owner.instance_id = "dead-instance";
  lost.lease_ms = 400;
  lost.heartbeat_ms = now - 1000;
  lost.lease_until_ms = now - 600;
  require(store.write_task(lost), "write lost task");
  fuzzlab::ProgressRecord started;
  started.kind = fuzzlab::ProgressKind::Started;
  started.index = 0;
  started.sha256 = fuzzlab::sha256_hex("first-input");
  started.at_ms = now - 1000;
  started.instance_id = "dead-instance";
  require(store.append_progress(lost_id, started), "write progress");

  auto completed = *store.read_task(completed_id);
  completed.state = fuzzlab::TaskState::Completed;
  completed.processed_count = 1;
  completed.updated_ms = now;
  require(store.write_task(completed), "write completed task");

  fuzzlab::ServiceLease lease;
  lease.owner = fuzzlab::current_process_identity();
  lease.started_ms = now;
  lease.heartbeat_ms = now;
  lease.lease_ms = 1000;
  require(fuzzlab::write_service_lease(store, lease), "write service lease");
  const auto loaded_lease = fuzzlab::read_service_lease(store);
  require(loaded_lease && loaded_lease->owner.pid == lease.owner.pid,
          "service lease round-trip failed");

  const auto report = fuzzlab::recover_tasks(store, now);
  require(report.counts.lost == 1, "lost task was not classified");
  require(report.counts.completed == 1, "completed task was not classified");
  require(report.counts.queued == 1, "queued task was not classified");
  require(report.counts.requeued == 1, "lost task was not requeued");
  require(report.requeued_ids.size() == 1U &&
              report.requeued_ids.front() == lost_id,
          "wrong task was requeued");

  const auto recovered = *store.read_task(lost_id);
  require(recovered.state == fuzzlab::TaskState::Queued,
          "lost task state is not queued");
  require(recovered.processed_count == 1,
          "recovery did not preserve consume ledger count");
  require(store.read_task(completed_id)->state ==
              fuzzlab::TaskState::Completed,
          "completed task changed during recovery");
  require(store.read_task(queued_id)->state == fuzzlab::TaskState::Queued,
          "queued task changed during recovery");

  const auto second_report = fuzzlab::recover_tasks(store, now);
  require(second_report.counts.lost == 0,
          "recovery requeued the same task twice");
  require(second_report.counts.queued == 2,
          "recovered task did not remain queued");
}

void test_live_and_expired_lease() {
  TemporaryDirectory temporary;
  const auto input_path = temporary.path() / "live";
  require(fuzzlab::write_file(input_path, "live-input"), "write live input");
  fuzzlab::LabStore store(temporary.path() / "lab");
  store.initialize();
  const auto task_id =
      store.submit("live", {{"live", input_path}}, 1);

  auto task = *store.read_task(task_id);
  task.state = fuzzlab::TaskState::Running;
  task.attempt = 1;
  task.owner = fuzzlab::current_process_identity();
  task.lease_ms = 5000;
  task.heartbeat_ms = fuzzlab::now_millis();
  task.lease_until_ms = task.heartbeat_ms + task.lease_ms;
  require(store.write_task(task), "write live task");

  const auto live_report =
      fuzzlab::recover_tasks(store, fuzzlab::now_millis());
  require(live_report.counts.running == 1,
          "live task was not classified as running");
  require(live_report.counts.lost == 0, "live task was incorrectly lost");
  require(store.read_task(task_id)->state == fuzzlab::TaskState::Running,
          "live task state changed");

  task.heartbeat_ms = fuzzlab::now_millis() - 6000;
  task.lease_until_ms = task.heartbeat_ms + task.lease_ms;
  require(store.write_task(task), "write expired task");
  const auto expired_report =
      fuzzlab::recover_tasks(store, fuzzlab::now_millis());
  require(expired_report.counts.lost == 1,
          "expired task was not classified as lost");
  require(expired_report.counts.requeued == 1,
          "expired task was not requeued");
  require(store.read_task(task_id)->state == fuzzlab::TaskState::Queued,
          "expired task did not return to the queue");
}

}  // namespace

int main() {
  try {
    test_sha256();
    test_recovery();
    test_live_and_expired_lease();
    std::cout << "recovery_test: ok\n";
    return 0;
  } catch (const std::exception& error) {
    std::cerr << "recovery_test: " << error.what() << '\n';
    return 1;
  }
}
