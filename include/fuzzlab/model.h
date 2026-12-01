#pragma once

#include "fuzzlab/json.h"

#include <cstdint>
#include <map>
#include <set>
#include <string>
#include <string_view>

namespace fuzzlab {

struct CrashRecord {
    std::string signature;
    std::string sample;
    std::uint64_t occurrences{0};
};

struct CoverageMetric {
    std::uint64_t covered{0};
    std::uint64_t total{0};
};

struct CorpusEntry {
    std::string id;
    std::string path;
    std::uint64_t size{0};
};

struct Snapshot {
    std::string label;
    std::map<std::string, CrashRecord, std::less<>> crashes;
    std::map<std::string, CrashRecord, std::less<>> unknown_crashes;
    std::set<std::string, std::less<>> coverage_points;
    std::map<std::string, CoverageMetric, std::less<>> coverage_metrics;
    std::map<std::string, CorpusEntry, std::less<>> corpus;
};

[[nodiscard]] Snapshot parse_snapshot(const json::Value& document,
                                      std::string fallback_label);
[[nodiscard]] Snapshot load_snapshot(std::string_view path, std::string fallback_label);

[[nodiscard]] std::string normalize_signature(std::string_view signature);

}  // namespace fuzzlab
