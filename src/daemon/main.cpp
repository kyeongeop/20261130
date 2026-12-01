#include <cerrno>
#include <cstdio>
#include <csignal>
#include <cstdlib>
#include <fcntl.h>
#include <sys/stat.h>
#include <string>
#include <unistd.h>

#include "fuzzlab/log.hpp"
#include "fuzzlab/scheduler.hpp"
#include "fuzzlab/store.hpp"
#include "fuzzlab/util.hpp"

namespace {

std::string defaultWorkDir() {
  if (const char* env = std::getenv("FUZZLAB_HOME"); env && *env) {
    return env;
  }
  return std::string(std::getenv("HOME") ? std::getenv("HOME") : ".") +
         "/.local/share/fuzzlab";
}

void daemonize() {
  pid_t pid = ::fork();
  if (pid < 0) std::_Exit(1);
  if (pid > 0) std::_Exit(0);
  if (::setsid() < 0) std::_Exit(1);

  pid = ::fork();
  if (pid < 0) std::_Exit(1);
  if (pid > 0) std::_Exit(0);

  if (::chdir("/") != 0) std::_Exit(1);
  ::umask(0077);
  const int devNull = ::open("/dev/null", O_RDWR);
  if (devNull >= 0) {
    ::dup2(devNull, STDIN_FILENO);
    ::dup2(devNull, STDOUT_FILENO);
    ::dup2(devNull, STDERR_FILENO);
    if (devNull > STDERR_FILENO) ::close(devNull);
  }
}

}  // namespace

int main(int argc, char** argv) {
  bool foreground = false;
  std::string workDir = defaultWorkDir();
  for (int i = 1; i < argc; ++i) {
    const std::string arg = argv[i];
    if (arg == "--foreground" || arg == "-f") {
      foreground = true;
    } else if (arg == "--work-dir" && i + 1 < argc) {
      workDir = argv[++i];
    } else if (arg == "--help") {
      std::printf("usage: fuzzlabd [--foreground] [--work-dir DIR]\n");
      return 0;
    }
  }

  fuzzlab::Store store(workDir);
  std::string error;
  if (!store.init(error)) {
    std::fprintf(stderr, "init failed: %s\n", error.c_str());
    return 1;
  }

  if (!foreground) daemonize();
  fuzzlab::log::setFile(store.daemonLog());
  fuzzlab::log::info("starting fuzzlabd, work dir " + workDir);

  fuzzlab::Scheduler scheduler(store);
  if (!scheduler.start(error)) {
    fuzzlab::log::error("start failed: " + error);
    return 1;
  }
  scheduler.run();
  return 0;
}
