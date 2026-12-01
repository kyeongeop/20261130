#include <cstdlib>
#include <iostream>
#include <string>
#include <vector>

#include "fuzzlab/ipc.hpp"
#include "fuzzlab/proto.hpp"

namespace {

std::string defaultWorkDir() {
  if (const char* env = std::getenv("FUZZLAB_HOME"); env && *env) {
    return env;
  }
  return std::string(std::getenv("HOME") ? std::getenv("HOME") : ".") +
         "/.local/share/fuzzlab";
}

std::string socketPath() {
  if (const char* env = std::getenv("FUZZLAB_SOCKET"); env && *env) {
    return env;
  }
  return defaultWorkDir() + "/daemon.sock";
}

bool call(fuzzlab::proto::Message request, fuzzlab::proto::Message& response) {
  fuzzlab::ipc::Client client;
  std::string error;
  if (!client.connect(socketPath(), error)) {
    std::cerr << "fuzzlab: cannot reach daemon: " << error
              << "\nstart it with: fuzzlabd\n";
    return false;
  }
  if (!client.roundTrip(request, response)) {
    std::cerr << "fuzzlab: daemon connection lost\n";
    return false;
  }
  return true;
}

bool ok(const fuzzlab::proto::Message& response) {
  return response.get("ok") == "1";
}

void usage() {
  std::cout <<
      R"(fuzzlab - local fuzzing task queue

usage:
  fuzzlab submit --binary PATH [--name NAME] [--args "FLAGS..."]
                 [--corpus DIR] [--priority N] [--mem SIZE]
  fuzzlab pause ID
  fuzzlab resume ID
  fuzzlab cancel ID [--reason TEXT]
  fuzzlab list
  fuzzlab info ID
  fuzzlab limits [--max-concurrent N] [--memory-limit SIZE]
                 [--cpu-seconds N]
  fuzzlab remove ID
  fuzzlab ping

environment:
  FUZZLAB_HOME     data directory (default ~/.local/share/fuzzlab)
  FUZZLAB_SOCKET   override daemon socket path
)";
}

std::string optValue(const std::vector<std::string>& args,
                     std::size_t& index, const std::string& flag) {
  if (index + 1 >= args.size()) {
    std::cerr << "fuzzlab: missing value for " << flag << "\n";
    std::exit(2);
  }
  return args[++index];
}

int submit(const std::vector<std::string>& args) {
  fuzzlab::proto::Message request;
  request.set("cmd", "submit");
  for (std::size_t i = 0; i < args.size(); ++i) {
    const std::string& flag = args[i];
    if (flag == "--binary") request.set("binary", optValue(args, i, flag));
    else if (flag == "--name") request.set("name", optValue(args, i, flag));
    else if (flag == "--args") request.set("args", optValue(args, i, flag));
    else if (flag == "--corpus") request.set("corpus", optValue(args, i, flag));
    else if (flag == "--priority")
      request.set("priority", optValue(args, i, flag));
    else if (flag == "--mem") request.set("mem", optValue(args, i, flag));
    else {
      std::cerr << "fuzzlab: unknown submit option " << flag << "\n";
      return 2;
    }
  }
  fuzzlab::proto::Message response;
  if (!call(request, response)) return 1;
  if (!ok(response)) {
    std::cerr << "fuzzlab: " << response.get("error") << "\n";
    return 1;
  }
  std::cout << "queued " << response.get("id") << " in "
            << response.get("task_dir") << "\n";
  return 0;
}

int simpleCommand(const std::string& command,
                  const std::vector<std::string>& args) {
  if (args.empty()) {
    std::cerr << "fuzzlab: task id required\n";
    return 2;
  }
  fuzzlab::proto::Message request;
  request.set("cmd", command);
  request.set("id", args[0]);
  for (std::size_t i = 1; i < args.size(); ++i) {
    if (args[i] == "--reason" && i + 1 < args.size()) {
      request.set("reason", args[++i]);
    }
  }
  fuzzlab::proto::Message response;
  if (!call(request, response)) return 1;
  if (!ok(response)) {
    std::cerr << "fuzzlab: " << response.get("error") << "\n";
    return 1;
  }
  std::cout << command << " -> " << response.get("state", "ok") << "\n";
  return 0;
}

int listTasks() {
  fuzzlab::proto::Message request;
  request.set("cmd", "list");
  fuzzlab::proto::Message response;
  if (!call(request, response)) return 1;
  std::cout << "queued=" << response.get("queued")
            << " running=" << response.get("running") << "\n";
  std::cout << response.get("tasks");
  return 0;
}

int info(const std::vector<std::string>& args) {
  if (args.empty()) {
    std::cerr << "fuzzlab: task id required\n";
    return 2;
  }
  fuzzlab::proto::Message request;
  request.set("cmd", "info");
  request.set("id", args[0]);
  fuzzlab::proto::Message response;
  if (!call(request, response)) return 1;
  if (!ok(response)) {
    std::cerr << "fuzzlab: " << response.get("error") << "\n";
    return 1;
  }
  for (const std::string key :
       {"id", "name", "state", "priority", "binary", "args", "pid",
        "exit_code", "memory", "created", "updated", "task_dir", "log",
        "reason"}) {
    const std::string value = response.get(key);
    if (!value.empty()) std::cout << key << "=" << value << "\n";
  }
  return 0;
}

int limits(const std::vector<std::string>& args) {
  fuzzlab::proto::Message request;
  request.set("cmd", args.empty() ? "get-limits" : "set-limits");
  for (std::size_t i = 0; i < args.size(); ++i) {
    const std::string& flag = args[i];
    if (flag == "--max-concurrent")
      request.set("max_concurrent", optValue(args, i, flag));
    else if (flag == "--memory-limit")
      request.set("memory_limit", optValue(args, i, flag));
    else if (flag == "--cpu-seconds")
      request.set("cpu_seconds_per_task", optValue(args, i, flag));
    else {
      std::cerr << "fuzzlab: unknown limits option " << flag << "\n";
      return 2;
    }
  }
  fuzzlab::proto::Message response;
  if (!call(request, response)) return 1;
  if (!ok(response)) {
    std::cerr << "fuzzlab: " << response.get("error") << "\n";
    return 1;
  }
  std::cout << "max_concurrent=" << response.get("max_concurrent") << "\n"
            << "memory_limit=" << response.get("memory_limit") << " ("
            << response.get("memory_limit_bytes") << " bytes)\n"
            << "cpu_seconds_per_task="
            << response.get("cpu_seconds_per_task") << "\n"
            << "enforcement=" << response.get("cgroup") << "\n";
  return 0;
}

}  // namespace

int main(int argc, char** argv) {
  if (argc < 2) {
    usage();
    return 2;
  }
  const std::string command = argv[1];
  std::vector<std::string> rest(argv + 2, argv + argc);

  if (command == "submit") return submit(rest);
  if (command == "pause" || command == "resume" || command == "cancel" ||
      command == "remove") {
    return simpleCommand(command, rest);
  }
  if (command == "list") return listTasks();
  if (command == "info") return info(rest);
  if (command == "limits") return limits(rest);
  if (command == "ping") {
    fuzzlab::proto::Message request;
    request.set("cmd", "ping");
    fuzzlab::proto::Message response;
    if (!call(request, response)) return 1;
    std::cout << response.get("pong") << "\n";
    return 0;
  }
  if (command == "--help" || command == "-h" || command == "help") {
    usage();
    return 0;
  }
  std::cerr << "fuzzlab: unknown command " << command << "\n";
  usage();
  return 2;
}
