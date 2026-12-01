#pragma once

#include <atomic>
#include <cstdint>
#include <string>
#include <vector>

#include "budget.hpp"
#include "checkpoint.hpp"
#include "config.hpp"
#include "log_parser.hpp"
#include "subprocess.hpp"

namespace covbudget {

// Outcome of running a single round.
struct RoundOutcome {
    StopReason reason = StopReason::Unknown;
    ProcessExit exit;
    FuzzerStats stats;
    std::vector<ArtifactRecord> artifacts;
    std::uint64_t wall_time_sec = 0;
};

class Supervisor {
public:
    explicit Supervisor(LabConfig config);

    // Install process-wide SIGINT/SIGTERM handlers that request a graceful
    // stop of the currently running round.
    static void install_signal_handlers();
    static bool stop_requested() noexcept;

    // Execute one budgeted round against the existing corpus. The checkpoint
    // is updated in place and written to checkpoint_path before returning, so
    // every completed or interrupted round remains recoverable.
    RoundOutcome run_round(Checkpoint& checkpoint,
                           const std::string& checkpoint_path);

    const LabConfig& config() const noexcept { return config_; }

private:
    LabConfig config_;
    FuzzerLogParser parser_;
    std::string log_buffer_;
    bool pipe_eof_ = false;
    int fuzzer_log_fd_ = -1;

    std::vector<std::string> build_argv() const;
    void prepare_directories() const;
    std::vector<ArtifactRecord> scan_artifacts() const;
    StopReason classify_exit(const ProcessExit& exit_status,
                             StopReason budget_reason) const;
    void drain_output(Subprocess& process, bool flush_all = false);
};

}  // namespace covbudget
