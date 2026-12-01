#include <cassert>
#include <cstdlib>
#include <cstdio>
#include <iostream>
#include <map>
#include <string>

#include "fuzzlab/base64.hpp"
#include "fuzzlab/priority_queue.hpp"
#include "fuzzlab/proto.hpp"
#include "fuzzlab/store.hpp"
#include "fuzzlab/util.hpp"

namespace {

int g_failures = 0;

#define CHECK(cond)                                                       \
  do {                                                                    \
    if (!(cond)) {                                                        \
      std::cerr << "CHECK failed: " #cond " at " __FILE__ ":"             \
                << __LINE__ << "\n";                                      \
      ++g_failures;                                                       \
    }                                                                     \
  } while (0)

void testBase64() {
  using fuzzlab::base64::decode;
  using fuzzlab::base64::encode;
  CHECK(encode("") == "");
  CHECK(encode("f") == "Zg==");
  CHECK(encode("fu") == "ZnU=");
  CHECK(encode("fuz") == "ZnV6");
  CHECK(encode("fuzzlab") == "ZnV6emxhYg==");
  std::string out;
  CHECK(decode("ZnV6emxhYg==", out) && out == "fuzzlab");
  CHECK(decode("Zg==", out) && out == "f");
  const std::string binary{'a', '\0', 'b', '\n', static_cast<char>(0xff)};
  CHECK(decode(encode(binary), out) && out == binary);
}

void testPriorityOrdering() {
  fuzzlab::PriorityQueue queue;
  queue.enqueue("low-1", 0, 1);
  queue.enqueue("high-1", 10, 2);
  queue.enqueue("high-2", 10, 3);
  queue.enqueue("bulk", -5, 4);

  CHECK(queue.dequeue() == "high-1");
  CHECK(queue.dequeue() == "high-2");
  CHECK(queue.dequeue() == "low-1");
  CHECK(queue.contains("bulk"));
  CHECK(queue.remove("bulk"));
  CHECK(!queue.remove("bulk"));
  CHECK(queue.empty());
}

void testProtoRoundTrip() {
  fuzzlab::proto::Message message;
  message.set("cmd", "submit");
  message.set("args", "-max_total_time=10 -artifact_prefix='out dir/'");
  message.set("empty", "");
  const std::string wire = message.encode();
  fuzzlab::proto::Message decoded;
  CHECK(fuzzlab::proto::Message::decode(wire, decoded));
  CHECK(decoded.get("cmd") == "submit");
  CHECK(decoded.get("args") == "-max_total_time=10 -artifact_prefix='out dir/'");
  CHECK(decoded.has("empty"));
}

void testTaskRoundTrip() {
  fuzzlab::Task task;
  task.id = "task-000007";
  task.name = "parser fuzz";
  task.binary = "/tmp/fuzz/parser_fuzzer";
  task.args = {"-runs=100", "-artifact_prefix=art/"};
  task.workDir = "/tmp/fuzzlab";
  task.priority = 3;
  task.state = fuzzlab::TaskState::Running;
  task.seq = 7;
  task.createdAt = 123456;
  task.updatedAt = 234567;
  task.memoryLimitBytes = 4096;
  task.pid = 4242;
  task.exitCode = 0;

  fuzzlab::Task parsed;
  CHECK(fuzzlab::parseTask(fuzzlab::serializeTask(task), parsed));
  CHECK(parsed.id == task.id);
  CHECK(parsed.name == task.name);
  CHECK(parsed.binary == task.binary);
  CHECK(parsed.args == task.args);
  CHECK(parsed.priority == 3);
  CHECK(parsed.state == fuzzlab::TaskState::Running);
  CHECK(parsed.seq == 7);
  CHECK(parsed.pid == 4242);
  CHECK(parsed.memoryLimitBytes == 4096);
}

void testStorePersistence() {
  const std::string dir =
      std::string(std::getenv("FUZZLAB_TEST_HOME")
                      ? std::getenv("FUZZLAB_TEST_HOME")
                      : "/tmp/fuzzlab-unit") +
      "/store";
  fuzzlab::util::removeAll(dir);
  fuzzlab::Store store(dir);
  std::string error;
  CHECK(store.init(error));

  fuzzlab::ResourceLimits limits{3, 1024ull * 1024 * 64, 15};
  CHECK(store.saveConfig(limits, error));
  const fuzzlab::ResourceLimits loaded = store.loadConfig(error);
  CHECK(loaded.maxConcurrent == 3);
  CHECK(loaded.memoryLimitBytes == 1024ull * 1024 * 64);
  CHECK(loaded.cpuSecondsPerTask == 15);

  fuzzlab::Task task;
  task.id = "task-000001";
  task.binary = "/bin/true";
  task.workDir = dir;
  task.state = fuzzlab::TaskState::Queued;
  std::map<std::string, fuzzlab::Task> tasks;
  tasks[task.id] = task;
  CHECK(store.saveTasks(tasks, error));
  const auto reloaded = store.loadTasks(error);
  CHECK(reloaded.size() == 1);
  CHECK(reloaded.at("task-000001").binary == "/bin/true");

  CHECK(store.saveSeq(99, error));
  CHECK(store.loadSeq(error) == 99);
}

void testSizeParsing() {
  bool ok = false;
  CHECK(fuzzlab::util::parseSize("2048", ok) == 2048 && ok);
  CHECK(fuzzlab::util::parseSize("64M", ok) == 64ull * 1024 * 1024 && ok);
  CHECK(fuzzlab::util::parseSize("2g", ok) == 2ull * 1024 * 1024 * 1024 &&
        ok);
  CHECK(!fuzzlab::util::parseSize("nonsense", ok) && !ok);
  CHECK(fuzzlab::util::splitArgs("-runs=10 -name 'a b' \"c d\"").size() == 4);
}

}  // namespace

int main() {
  testBase64();
  testPriorityOrdering();
  testProtoRoundTrip();
  testTaskRoundTrip();
  testStorePersistence();
  testSizeParsing();
  if (g_failures == 0) {
    std::cout << "all unit tests passed\n";
    return 0;
  }
  std::cerr << g_failures << " unit test failure(s)\n";
  return 1;
}
