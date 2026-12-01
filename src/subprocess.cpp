#include "subprocess.hpp"

#include <fcntl.h>
#include <signal.h>
#include <unistd.h>
#include <wait.h>

#include <cerrno>
#include <chrono>
#include <cstring>
#include <stdexcept>
#include <thread>

namespace covbudget {

namespace {

void close_fd(int& fd) {
    if (fd >= 0) {
        ::close(fd);
        fd = -1;
    }
}

}  // namespace

Subprocess Subprocess::spawn(const std::vector<std::string>& argv) {
    if (argv.empty()) {
        throw std::invalid_argument("cannot spawn empty argv");
    }

    int pipefd[2];
    if (::pipe(pipefd) != 0) {
        throw std::runtime_error(std::string("pipe failed: ") +
                                 std::strerror(errno));
    }

    pid_t pid = ::fork();
    if (pid < 0) {
        int saved = errno;
        close_fd(pipefd[0]);
        close_fd(pipefd[1]);
        throw std::runtime_error(std::string("fork failed: ") +
                                 std::strerror(saved));
    }

    if (pid == 0) {
        // Child: wire stderr to the pipe, drop stdin, then exec.
        ::dup2(pipefd[1], STDERR_FILENO);
        close_fd(pipefd[0]);
        close_fd(pipefd[1]);
        int devnull = ::open("/dev/null", O_RDONLY);
        if (devnull >= 0) {
            ::dup2(devnull, STDIN_FILENO);
            ::close(devnull);
        }

        std::vector<char*> raw;
        raw.reserve(argv.size() + 1);
        for (const std::string& argument : argv) {
            raw.push_back(const_cast<char*>(argument.c_str()));
        }
        raw.push_back(nullptr);
        ::execv(raw[0], raw.data());
        // Only reached on failure. Keep the message tiny: the parent
        // classifies a missing binary through the exit status instead.
        const char message[] = "exec failed\n";
        [[maybe_unused]] ssize_t written =
            ::write(STDERR_FILENO, message, sizeof(message) - 1);
        ::_exit(127);
    }

    // Parent.
    Subprocess process;
    process.pid_ = pid;
    process.stderr_fd_ = pipefd[0];
    close_fd(pipefd[1]);

    int flags = ::fcntl(process.stderr_fd_, F_GETFL, 0);
    ::fcntl(process.stderr_fd_, F_SETFL, flags | O_NONBLOCK);
    return process;
}

Subprocess::Subprocess(Subprocess&& other) noexcept
    : pid_(other.pid_), stderr_fd_(other.stderr_fd_) {
    other.pid_ = -1;
    other.stderr_fd_ = -1;
}

Subprocess& Subprocess::operator=(Subprocess&& other) noexcept {
    if (this != &other) {
        if (pid_ > 0) {
            ::kill(pid_, SIGKILL);
            int status = 0;
            ::waitpid(pid_, &status, 0);
        }
        close_fd(stderr_fd_);
        pid_ = other.pid_;
        stderr_fd_ = other.stderr_fd_;
        other.pid_ = -1;
        other.stderr_fd_ = -1;
    }
    return *this;
}

std::string Subprocess::read_available(bool& eof) {
    eof = false;
    // A closed descriptor means the pipe was fully consumed and closed, so
    // report EOF to prevent callers in flush-mode from spinning forever.
    if (stderr_fd_ < 0) {
        eof = true;
        return {};
    }

    std::string output;
    char buffer[4096];
    while (true) {
        ssize_t count =
            ::read(stderr_fd_, buffer, sizeof(buffer));
        if (count > 0) {
            output.append(buffer, static_cast<std::size_t>(count));
            // Keep reading whatever is already buffered, but cap a single
            // poll so the supervisor still enforces budgets promptly.
            if (output.size() >= (1u << 20)) break;
            continue;
        }
        if (count == 0) {
            eof = true;
            close_fd(stderr_fd_);
            break;
        }
        if (errno == EAGAIN || errno == EWOULDBLOCK) {
            // No bytes ready right now: the caller must sleep before polling
            // again, otherwise the loop spins at 100% CPU.
            break;
        }
        if (errno == EINTR) continue;
        eof = true;
        close_fd(stderr_fd_);
        break;
    }
    return output;
}

std::optional<ProcessExit> Subprocess::try_wait() {
    if (pid_ <= 0) return ProcessExit{};
    int status = 0;
    pid_t result = ::waitpid(pid_, &status, WNOHANG);
    if (result == 0) return std::nullopt;
    if (result < 0) {
        pid_ = -1;
        close_fd(stderr_fd_);
        throw std::runtime_error(std::string("waitpid failed: ") +
                                 std::strerror(errno));
    }

    ProcessExit exit_status;
    if (WIFEXITED(status)) {
        exit_status.code = WEXITSTATUS(status);
    } else if (WIFSIGNALED(status)) {
        exit_status.signaled = true;
        exit_status.signal = WTERMSIG(status);
        exit_status.code = 128 + exit_status.signal;
    }
    pid_ = -1;
    close_fd(stderr_fd_);
    return exit_status;
}

ProcessExit Subprocess::terminate(int grace_ms) {
    if (pid_ > 0) {
        ::kill(pid_, SIGTERM);
        auto deadline = std::chrono::steady_clock::now() +
                        std::chrono::milliseconds(grace_ms);
        bool escalated = false;
        while (pid_ > 0) {
            // Reap first: a graceful libFuzzer shutdown usually completes
            // well inside the grace window.
            if (auto exited = try_wait()) return *exited;
            if (!escalated &&
                std::chrono::steady_clock::now() >= deadline) {
                ::kill(pid_, SIGKILL);
                escalated = true;
            }
            std::this_thread::sleep_for(std::chrono::milliseconds(25));
        }
    }
    if (auto exited = try_wait()) return *exited;
    return ProcessExit{.code = -1, .signaled = true, .signal = SIGKILL};
}

Subprocess::~Subprocess() {
    if (pid_ > 0) {
        ::kill(pid_, SIGKILL);
        int status = 0;
        ::waitpid(pid_, &status, 0);
    }
    close_fd(stderr_fd_);
}

}  // namespace covbudget
