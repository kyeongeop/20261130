#pragma once

#include <sys/types.h>

#include <optional>
#include <string>
#include <vector>

namespace covbudget {

// Result after a child process has been reaped.
struct ProcessExit {
    // Normalized libFuzzer-style exit code. Signal terminations are encoded
    // as 128 + signal so callers can reason about a single integer.
    int code = 0;
    bool signaled = false;
    int signal = 0;
};

// RAII wrapper around a forked child process whose stderr is redirected to a
// pipe that the supervisor reads while budgets are being enforced.
class Subprocess {
public:
    Subprocess() = default;
    ~Subprocess();

    Subprocess(const Subprocess&) = delete;
    Subprocess& operator=(const Subprocess&) = delete;
    Subprocess(Subprocess&& other) noexcept;
    Subprocess& operator=(Subprocess&& other) noexcept;

    // Fork and execve the given argv. The child keeps stdin closed and
    // inherits stdout; stderr is replaced by a pipe. Throws on failure.
    static Subprocess spawn(const std::vector<std::string>& argv);

    // Non-blocking read of available stderr bytes; empty when nothing is
    // ready. Sets eof when the pipe has been closed by the child.
    std::string read_available(bool& eof);

    // Non-blocking reap. Returns nullopt while the child is still running.
    std::optional<ProcessExit> try_wait();

    // Graceful stop: SIGTERM first, escalating to SIGKILL after grace
    // milliseconds. Always reaps the child and returns its exit state.
    ProcessExit terminate(int grace_ms = 3000);

    pid_t pid() const noexcept { return pid_; }
    bool running() const noexcept { return pid_ > 0; }

private:
    pid_t pid_ = -1;
    int stderr_fd_ = -1;
};

}  // namespace covbudget
