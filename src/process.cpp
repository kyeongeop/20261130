#include "fuzzlab/process.hpp"

#include <cerrno>
#include <cstring>
#include <fcntl.h>
#include <sys/types.h>
#include <sys/wait.h>
#include <unistd.h>

#include <stdexcept>

namespace fuzzlab {

RunResult execute_process(const std::filesystem::path& executable,
                          const std::vector<std::string>& argv,
                          const std::map<std::string, std::string>& environment,
                          const std::filesystem::path& cwd) {
  std::vector<std::string> effective_argv = argv;
  if (effective_argv.empty()) {
    effective_argv.push_back(executable.string());
  }
  std::vector<char*> argv_pointers;
  argv_pointers.reserve(effective_argv.size() + 1);
  for (auto& argument : effective_argv) {
    argv_pointers.push_back(argument.data());
  }
  argv_pointers.push_back(nullptr);

  std::vector<std::string> environment_storage;
  environment_storage.reserve(environment.size());
  for (const auto& [name, value] : environment) {
    environment_storage.push_back(name + "=" + value);
  }
  std::vector<char*> environment_pointers;
  environment_pointers.reserve(environment_storage.size() + 1);
  for (auto& entry : environment_storage) {
    environment_pointers.push_back(entry.data());
  }
  environment_pointers.push_back(nullptr);

  int error_pipe[2];
  if (::pipe(error_pipe) != 0) {
    return RunResult::spawn_error(errno);
  }
  for (const int descriptor : error_pipe) {
    const int flags = ::fcntl(descriptor, F_GETFD);
    if (flags >= 0) {
      ::fcntl(descriptor, F_SETFD, flags | FD_CLOEXEC);
    }
  }

  const pid_t child = ::fork();
  if (child < 0) {
    const int error = errno;
    ::close(error_pipe[0]);
    ::close(error_pipe[1]);
    return RunResult::spawn_error(error);
  }

  if (child == 0) {
    ::close(error_pipe[0]);
    if (!cwd.empty() && ::chdir(cwd.c_str()) != 0) {
      const int error = errno;
      static_cast<void>(::write(error_pipe[1], &error, sizeof(error)));
      ::_exit(127);
    }
    ::execve(executable.c_str(), argv_pointers.data(),
             environment_pointers.data());
    const int error = errno;
    static_cast<void>(::write(error_pipe[1], &error, sizeof(error)));
    ::_exit(127);
  }

  ::close(error_pipe[1]);
  int child_error = 0;
  ssize_t received = 0;
  do {
    received = ::read(error_pipe[0], &child_error, sizeof(child_error));
  } while (received < 0 && errno == EINTR);
  ::close(error_pipe[0]);

  int status = 0;
  pid_t waited = 0;
  do {
    waited = ::waitpid(child, &status, 0);
  } while (waited < 0 && errno == EINTR);
  if (waited < 0) {
    return RunResult::spawn_error(errno);
  }
  if (received == static_cast<ssize_t>(sizeof(child_error))) {
    return RunResult::spawn_error(child_error);
  }
  if (WIFEXITED(status)) {
    return RunResult::exited(WEXITSTATUS(status));
  }
  if (WIFSIGNALED(status)) {
    return RunResult::signaled(WTERMSIG(status));
  }
  throw std::runtime_error("unexpected child process status");
}

}  // namespace fuzzlab
