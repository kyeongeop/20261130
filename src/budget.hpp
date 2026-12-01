#pragma once

#include <cstdint>
#include <optional>
#include <string>

namespace covbudget {

// Per-round resource budgets.
//
// Every field is optional: a budget that is not set means "no limit for this
// round". The supervisor maps these limits onto libFuzzer flags where the
// fuzzer itself enforces the boundary (time, executions, RSS), and enforces
// the remaining boundaries itself (coverage increment stall).
struct Budget {
    // Wall-clock limit for a single round, in seconds.
    std::optional<std::uint64_t> max_total_time_sec;
    // Maximum number of fuzzer executions (input evaluations) per round.
    std::optional<std::uint64_t> max_executions;
    // Hard RSS ceiling for the fuzzer process, in MiB.
    std::optional<std::uint64_t> rss_limit_mb;
    // Stop a round if no new coverage-bearing sample is added within this
    // many seconds ("coverage increment" budget).
    std::optional<std::uint64_t> coverage_stall_sec;
    // Maximum per-input execution time, in seconds (libFuzzer timeout).
    std::optional<std::uint64_t> input_timeout_sec;

    bool empty() const noexcept;
    // Human-readable, stable rendering used in logs and checkpoints.
    std::string to_string() const;
};

// Why a round stopped. The values are part of the on-disk checkpoint format;
// keep the spelling stable and only append new entries.
enum class StopReason {
    Unknown,
    TimeBudget,        // max_total_time_sec reached (libFuzzer exits cleanly)
    ExecutionBudget,   // max_executions reached (libFuzzer exits cleanly)
    MemoryBudget,      // rss_limit_mb exceeded (libFuzzer OOM)
    CoverageStall,     // no new coverage within coverage_stall_sec
    Crash,             // ASan/UBSan finding, reproducer saved
    InputTimeout,      // a single input exceeded input_timeout_sec
    Signaled,          // external signal delivered while no budget was hit
    FailedToLaunch,    // fuzzer binary could not be started
    SupervisorError,   // internal error in the supervisor
};

const char* to_string(StopReason reason);
StopReason stop_reason_from_string(const std::string& text);

}  // namespace covbudget
