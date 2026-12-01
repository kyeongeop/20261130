#pragma once

#include <string>
#include <string_view>

#include "checkpoint.hpp"

namespace covbudget {

// Incremental parser for libFuzzer stderr.
//
// libFuzzer emits two relevant shapes of output:
//   "#123   NEW cov: 7 ft: 30 corp: 5/120b lim: 12 exec/s: 100 rss: 45Mb ..."
//   "#999   DONE cov: 7 ft: 30 corp: 5/120b ... rss: 45Mb"
//   "stat::number_of_executed_units: 12345"
// Feed complete lines as they arrive; the parser keeps the latest values.
class FuzzerLogParser {
public:
    // Returns true when the line changed the tracked statistics.
    bool feed_line(std::string_view line);

    const FuzzerStats& stats() const noexcept { return stats_; }

private:
    FuzzerStats stats_;

    void parse_progress_line(std::string_view line);
    void parse_final_stat(std::string_view line);
};

// Classify an artifact file name produced by libFuzzer under artifact_prefix.
// Returns "crash", "oom", "timeout", "leak", or "" when the name is not a
// finding artifact.
std::string classify_artifact_name(std::string_view file_name);

}  // namespace covbudget
