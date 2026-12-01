#include "process.hpp"

#include <algorithm>
#include <cerrno>
#include <cstring>
#include <fcntl.h>
#include <spawn.h>
#include <stdexcept>
#include <sys/types.h>
#include <sys/wait.h>
#include <unistd.h>

extern char** environ;

namespace firmware_verifier {
namespace {

constexpr std::size_t kMaximumCapturedOutput = 16U * 1024U * 1024U;

void close_checked(int descriptor) {
  if (descriptor >= 0) {
    while (::close(descriptor) != 0 && errno == EINTR) {
    }
  }
}

}  // namespace

ProcessResult run_process(const std::vector<std::string>& arguments) {
  ProcessResult result;
  if (arguments.empty()) {
    result.output = "empty command";
    return result;
  }

  int pipe_descriptors[2] = {-1, -1};
  if (::pipe2(pipe_descriptors, O_CLOEXEC) != 0) {
    result.output = std::string("pipe2 failed: ") + std::strerror(errno);
    return result;
  }

  std::vector<char*> argv;
  argv.reserve(arguments.size() + 1);
  for (const auto& argument : arguments) {
    argv.push_back(const_cast<char*>(argument.c_str()));
  }
  argv.push_back(nullptr);

  posix_spawn_file_actions_t actions;
  posix_spawn_file_actions_init(&actions);
  posix_spawn_file_actions_adddup2(&actions, pipe_descriptors[1],
                                   STDOUT_FILENO);
  posix_spawn_file_actions_adddup2(&actions, pipe_descriptors[1],
                                   STDERR_FILENO);
  posix_spawn_file_actions_addclose(&actions, pipe_descriptors[0]);
  if (pipe_descriptors[1] != STDOUT_FILENO &&
      pipe_descriptors[1] != STDERR_FILENO) {
    posix_spawn_file_actions_addclose(&actions, pipe_descriptors[1]);
  }

  pid_t child = -1;
  const int spawn_error =
      ::posix_spawnp(&child, argv[0], &actions, nullptr, argv.data(), environ);
  posix_spawn_file_actions_destroy(&actions);
  close_checked(pipe_descriptors[1]);

  if (spawn_error != 0) {
    close_checked(pipe_descriptors[0]);
    result.output =
        std::string("cannot start ") + arguments[0] + ": " +
        std::strerror(spawn_error);
    return result;
  }

  result.started = true;
  char buffer[8192];
  bool truncated = false;
  while (true) {
    const ssize_t count = ::read(pipe_descriptors[0], buffer, sizeof(buffer));
    if (count > 0) {
      if (result.output.size() < kMaximumCapturedOutput) {
        const auto room = kMaximumCapturedOutput - result.output.size();
        result.output.append(buffer,
                             std::min(static_cast<std::size_t>(count), room));
      } else {
        truncated = true;
      }
    } else if (count == 0) {
      break;
    } else if (errno != EINTR) {
      result.output += "\nread from child failed: ";
      result.output += std::strerror(errno);
      break;
    }
  }
  close_checked(pipe_descriptors[0]);
  if (truncated) {
    result.output += "\n[output truncated by verifier]";
  }

  int status = 0;
  pid_t waited = -1;
  do {
    waited = ::waitpid(child, &status, 0);
  } while (waited < 0 && errno == EINTR);
  if (waited < 0) {
    result.exit_code = -1;
    result.output += "\nwaitpid failed: ";
    result.output += std::strerror(errno);
  } else if (WIFEXITED(status)) {
    result.exit_code = WEXITSTATUS(status);
  } else if (WIFSIGNALED(status)) {
    result.signal = WTERMSIG(status);
    result.exit_code = 128 + result.signal;
  } else {
    result.exit_code = -1;
  }
  return result;
}

TemporaryDirectory::TemporaryDirectory(const std::string& prefix) {
  auto pattern = (std::filesystem::temp_directory_path() /
                  (prefix + "-XXXXXX"))
                     .string();
  std::vector<char> writable(pattern.begin(), pattern.end());
  writable.push_back('\0');
  char* created = ::mkdtemp(writable.data());
  if (created == nullptr) {
    throw std::runtime_error("cannot create temporary directory: " +
                             std::string(std::strerror(errno)));
  }
  path_ = created;
}

TemporaryDirectory::~TemporaryDirectory() {
  if (!path_.empty()) {
    std::error_code ignored;
    std::filesystem::remove_all(path_, ignored);
  }
}

void write_binary_file(const std::filesystem::path& path,
                       const std::vector<unsigned char>& data) {
  const int descriptor =
      ::open(path.c_str(), O_WRONLY | O_CREAT | O_TRUNC | O_CLOEXEC, 0600);
  if (descriptor < 0) {
    throw std::runtime_error("cannot write temporary file " + path.string() +
                             ": " + std::strerror(errno));
  }
  std::size_t offset = 0;
  while (offset < data.size()) {
    const auto count =
        ::write(descriptor, data.data() + offset, data.size() - offset);
    if (count < 0) {
      if (errno == EINTR) {
        continue;
      }
      const auto message = std::string(std::strerror(errno));
      close_checked(descriptor);
      throw std::runtime_error("cannot write " + path.string() + ": " +
                               message);
    }
    offset += static_cast<std::size_t>(count);
  }
  close_checked(descriptor);
}

}  // namespace firmware_verifier
