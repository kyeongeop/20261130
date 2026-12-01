#pragma once

#include <cstdint>
#include <optional>
#include <string>
#include <vector>

#include "budget.hpp"
#include "json.hpp"

namespace covbudget {

// Snapshot of libFuzzer counters parsed from its stderr stream.
struct FuzzerStats {
    std::uint64_t executions = 0;
    std::uint64_t corpus_entries = 0;
    std::uint64_t corpus_bytes = 0;
    std::uint64_t feature_edges = 0;
    std::uint64_t coverage_edges = 0;
    std::uint64_t rss_mb = 0;
    std::uint64_t exec_per_sec = 0;
    std::uint64_t new_units_added = 0;
    std::uint64_t peak_rss_mb = 0;
};

// One saved finding (crash/OOM/timeout reproducer).
struct ArtifactRecord {
    std::string path;
    std::string kind;  // "crash", "oom", "timeout", "leak"
};

// Record of a single completed round. Rounds are append-only history.
struct RoundRecord {
    std::uint64_t round = 0;
    std::string stop_reason;
    std::int64_t started_unix_sec = 0;
    std::int64_t ended_unix_sec = 0;
    std::uint64_t wall_time_sec = 0;
    int exit_code = 0;
    FuzzerStats stats;
    std::vector<ArtifactRecord> artifacts;
};

// Full resumable state of a campaign.
struct Checkpoint {
    std::string schema_version = "1";
    std::string fuzzer_binary;
    std::string corpus_dir;
    std::string artifacts_dir;
    std::uint64_t completed_rounds = 0;
    std::uint64_t total_executions = 0;
    std::uint64_t total_new_units = 0;
    std::uint64_t total_artifacts = 0;
    std::int64_t updated_unix_sec = 0;
    std::vector<RoundRecord> rounds;

    // Serialize to the on-disk JSON representation.
    std::string to_json() const;
    static Checkpoint from_json(const std::string& text);
};

// Write the checkpoint atomically: write to a sibling temp file and rename, so
// a crash mid-write can never leave a truncated checkpoint. The directory is
// created if missing.
void checkpoint_write_atomic(const std::string& path,
                             const Checkpoint& checkpoint);
Checkpoint checkpoint_read(const std::string& path);
bool checkpoint_exists(const std::string& path);

}  // namespace covbudget
