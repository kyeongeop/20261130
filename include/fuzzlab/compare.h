#pragma once

#include "fuzzlab/model.h"

#include <cstdint>
#include <string>
#include <vector>

namespace fuzzlab {

enum class ChangeKind { added, fixed, persistent, disappeared };

[[nodiscard]] std::string_view to_string(ChangeKind kind);

struct CrashChange {
    ChangeKind kind{ChangeKind::persistent};
    std::string signature;
    std::string sample;
    std::uint64_t baseline_occurrences{0};
    std::uint64_t current_occurrences{0};
};

struct SetChange {
    ChangeKind kind{ChangeKind::persistent};
    std::string id;
    std::string path;
    std::uint64_t baseline_size{0};
    std::uint64_t current_size{0};
};

struct MetricChange {
    std::string name;
    CoverageMetric baseline;
    CoverageMetric current;
};

struct UnknownCrash {
    std::string key;
    std::string signature;
    std::string sample;
    std::uint64_t baseline_occurrences{0};
    std::uint64_t current_occurrences{0};
};

struct Comparison {
    std::string baseline_label;
    std::string current_label;
    std::vector<CrashChange> crashes;
    std::vector<SetChange> coverage_points;
    std::vector<SetChange> corpus;
    std::vector<MetricChange> coverage_metrics;
    std::vector<UnknownCrash> unknown_crashes;
};

[[nodiscard]] Comparison compare(const Snapshot& baseline, const Snapshot& current);
[[nodiscard]] bool has_added_findings(const Comparison& comparison);

}  // namespace fuzzlab
