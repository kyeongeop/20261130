#include "budget.hpp"

#include <stdexcept>

namespace covbudget {

bool Budget::empty() const noexcept {
    return !max_total_time_sec && !max_executions && !rss_limit_mb &&
           !coverage_stall_sec && !input_timeout_sec;
}

std::string Budget::to_string() const {
    auto render = [](const char* name,
                     const std::optional<std::uint64_t>& value) {
        std::string part = name;
        part += '=';
        part += value ? std::to_string(*value) : std::string("inf");
        return part;
    };
    std::string result;
    result += render("time_sec", max_total_time_sec);
    result += ' ';
    result += render("execs", max_executions);
    result += ' ';
    result += render("rss_mb", rss_limit_mb);
    result += ' ';
    result += render("stall_sec", coverage_stall_sec);
    result += ' ';
    result += render("input_timeout_sec", input_timeout_sec);
    return result;
}

const char* to_string(StopReason reason) {
    switch (reason) {
        case StopReason::Unknown: return "unknown";
        case StopReason::TimeBudget: return "time_budget";
        case StopReason::ExecutionBudget: return "execution_budget";
        case StopReason::MemoryBudget: return "memory_budget";
        case StopReason::CoverageStall: return "coverage_stall";
        case StopReason::Crash: return "crash";
        case StopReason::InputTimeout: return "input_timeout";
        case StopReason::Signaled: return "signaled";
        case StopReason::FailedToLaunch: return "failed_to_launch";
        case StopReason::SupervisorError: return "supervisor_error";
    }
    return "unknown";
}

StopReason stop_reason_from_string(const std::string& text) {
    for (int candidate = 0; candidate <= static_cast<int>(
                                    StopReason::SupervisorError);
         ++candidate) {
        auto reason = static_cast<StopReason>(candidate);
        if (text == to_string(reason)) return reason;
    }
    throw std::invalid_argument("unknown stop reason: " + text);
}

}  // namespace covbudget
