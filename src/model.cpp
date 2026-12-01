#include "fuzzlab/model.h"

#include <algorithm>
#include <charconv>
#include <cmath>
#include <fstream>
#include <iostream>
#include <limits>
#include <optional>
#include <sstream>
#include <stdexcept>

namespace fuzzlab {
namespace {

using json::Value;

std::string_view trim(std::string_view text) {
    while (!text.empty() && (text.front() == ' ' || text.front() == '\t' ||
                             text.front() == '\n' || text.front() == '\r')) {
        text.remove_prefix(1);
    }
    while (!text.empty() && (text.back() == ' ' || text.back() == '\t' ||
                            text.back() == '\n' || text.back() == '\r')) {
        text.remove_suffix(1);
    }
    return text;
}

const Value* first(const Value& object, std::initializer_list<std::string_view> keys) {
    for (const auto key : keys) {
        if (const Value* value = object.find(key); value != nullptr) {
            return value;
        }
    }
    return nullptr;
}

std::optional<std::string> optional_string(
    const Value& object, std::initializer_list<std::string_view> keys) {
    if (const Value* value = first(object, keys); value != nullptr) {
        return value->as_string();
    }
    return std::nullopt;
}

std::uint64_t unsigned_integer(const Value& value, std::string_view field) {
    if (value.is_integer()) {
        const std::int64_t number = value.as_integer();
        if (number < 0) {
            throw json::TypeError("field '" + std::string(field) + "' must be non-negative");
        }
        return static_cast<std::uint64_t>(number);
    }
    if (value.is_number()) {
        const double number = value.as_number();
        if (number < 0.0 || number > static_cast<double>(
                                         std::numeric_limits<std::uint64_t>::max()) ||
            std::floor(number) != number) {
            throw json::TypeError("field '" + std::string(field) +
                                  "' must be a non-negative integer");
        }
        return static_cast<std::uint64_t>(number);
    }
    throw json::TypeError("field '" + std::string(field) + "' must be a number");
}

std::uint64_t optional_count(const Value& object, std::uint64_t fallback) {
    if (const Value* value = first(object, {"count", "occurrences", "hits"});
        value != nullptr) {
        return unsigned_integer(*value, "count");
    }
    return fallback;
}

bool optional_bool(const Value& object, std::initializer_list<std::string_view> keys,
                   bool fallback) {
    if (const Value* value = first(object, keys); value != nullptr) {
        return value->as_bool();
    }
    return fallback;
}

bool looks_unknown(std::string_view signature) {
    return signature.starts_with("unknown:") || signature.starts_with("unsymbolized:");
}

std::uint64_t saturating_add(std::uint64_t left, std::uint64_t right) {
    if (right > std::numeric_limits<std::uint64_t>::max() - left) {
        return std::numeric_limits<std::uint64_t>::max();
    }
    return left + right;
}

std::string preferred_sample(std::string_view left, std::string_view right) {
    if (left.empty()) {
        return std::string(right);
    }
    if (right.empty()) {
        return std::string(left);
    }
    return std::string(std::min(left, right));
}

void merge_crash(std::map<std::string, CrashRecord, std::less<>>& records,
                 std::string key, std::string signature, std::string sample,
                 std::uint64_t occurrences) {
    auto [iterator, inserted] = records.try_emplace(std::move(key));
    if (!inserted) {
        auto& record = iterator->second;
        record.occurrences = saturating_add(record.occurrences, occurrences);
        record.sample = preferred_sample(record.sample, sample);
        record.signature = preferred_sample(record.signature, signature);
        return;
    }
    iterator->second =
        CrashRecord{std::move(signature), std::move(sample), occurrences};
}

void add_crash_value(Snapshot& snapshot, const Value& value,
                     std::optional<std::string_view> implied_signature,
                     bool map_value) {
    if (value.is_null()) {
        return;
    }

    std::string signature;
    std::string sample;
    std::string identity;
    std::uint64_t occurrences = 1;
    bool known = true;

    if (value.is_string()) {
        if (map_value && implied_signature.has_value()) {
            signature = *implied_signature;
            sample = value.as_string();
        } else {
            signature = value.as_string();
        }
    } else if (value.is_number()) {
        if (!map_value || !implied_signature.has_value()) {
            throw json::TypeError("numeric crash entry requires a signature key");
        }
        signature = *implied_signature;
        occurrences = unsigned_integer(value, "count");
    } else if (value.is_object()) {
        if (auto found = optional_string(value, {"signature", "crash_signature"});
            found.has_value()) {
            signature = *found;
        } else if (implied_signature.has_value()) {
            signature = *implied_signature;
        }
        if (auto found = optional_string(value, {"sample", "artifact", "reproducer"});
            found.has_value()) {
            sample = *found;
        }
        if (auto found = optional_string(value, {"id", "key"}); found.has_value()) {
            identity = *found;
        }
        occurrences = optional_count(value, 1);
        known = optional_bool(value, {"known", "symbolized"}, true);
    } else {
        throw json::TypeError("crash entries must be strings, objects, or counts");
    }

    if (identity.empty()) {
        if (signature.empty() && !sample.empty()) {
            identity = sample;
        } else if (!signature.empty()) {
            identity = signature;
        }
    }
    if (signature.empty()) {
        known = false;
    }

    signature = normalize_signature(signature);
    if (looks_unknown(signature)) {
        known = false;
    }
    if (known) {
        if (signature.empty()) {
            known = false;
        } else {
            merge_crash(snapshot.crashes, signature, signature, std::move(sample),
                        occurrences);
            return;
        }
    }

    std::string key = normalize_signature(identity);
    if (key.empty()) {
        key = "unidentified";
    }
    if (signature.empty()) {
        signature = "(unknown signature)";
    }
    merge_crash(snapshot.unknown_crashes, "unknown:" + key, std::move(signature),
                std::move(sample), occurrences);
}

void add_crashes(Snapshot& snapshot, const Value& crashes) {
    if (crashes.is_array()) {
        for (const Value& entry : crashes.as_array()) {
            add_crash_value(snapshot, entry, std::nullopt, false);
        }
        return;
    }
    for (const auto& [signature, entry] : crashes.as_object()) {
        add_crash_value(snapshot, entry, signature, true);
    }
}

CoverageMetric coverage_metric(const Value& value, std::string_view name) {
    CoverageMetric metric;
    if (value.is_object()) {
        const Value* covered = first(value, {"covered", "hits", "hit"});
        const Value* total = first(value, {"total", "all"});
        if (covered == nullptr || total == nullptr) {
            throw json::TypeError("coverage metric '" + std::string(name) +
                                  "' needs 'covered' and 'total'");
        }
        metric.covered = unsigned_integer(*covered, "covered");
        metric.total = unsigned_integer(*total, "total");
    } else if (value.is_array() && value.as_array().size() == 2) {
        metric.covered = unsigned_integer(value.as_array()[0], "covered");
        metric.total = unsigned_integer(value.as_array()[1], "total");
    } else {
        throw json::TypeError("coverage metric '" + std::string(name) +
                              "' must be {covered,total} or [covered,total]");
    }
    if (metric.covered > metric.total) {
        throw json::TypeError("coverage metric '" + std::string(name) +
                              "' has covered > total");
    }
    return metric;
}

void add_metric(Snapshot& snapshot, std::string name, CoverageMetric metric) {
    if (name.empty()) {
        throw json::TypeError("coverage metric name must not be empty");
    }
    auto [iterator, inserted] = snapshot.coverage_metrics.emplace(name, metric);
    if (!inserted) {
        throw json::TypeError("duplicate coverage metric '" + name + "'");
    }
}

void add_point(Snapshot& snapshot, const Value& value, std::string_view prefix = {}) {
    std::string point;
    if (value.is_string()) {
        point = value.as_string();
    } else if (value.is_integer()) {
        point = "#" + std::to_string(value.as_integer());
    } else if (value.is_number()) {
        point = "#" + std::to_string(value.as_number());
    } else if (value.is_object()) {
        if (auto id = optional_string(value, {"id", "point", "edge", "location", "line"});
            id.has_value()) {
            point = *id;
        } else {
            throw json::TypeError("coverage point object needs an 'id' or 'point' field");
        }
    } else {
        throw json::TypeError("coverage points must be strings, numbers, or objects");
    }
    point = normalize_signature(point);
    if (point.empty()) {
        throw json::TypeError("coverage point must not be empty");
    }
    if (!prefix.empty()) {
        point = std::string(prefix) + ":" + point;
    }
    snapshot.coverage_points.insert(std::move(point));
}

void add_points(Snapshot& snapshot, const Value& points, std::string_view prefix = {}) {
    if (!points.is_array()) {
        throw json::TypeError("coverage point collection must be an array");
    }
    for (const Value& point : points.as_array()) {
        add_point(snapshot, point, prefix);
    }
}

void add_coverage(Snapshot& snapshot, const Value& coverage) {
    if (coverage.is_array()) {
        add_points(snapshot, coverage);
        return;
    }

    static constexpr std::string_view point_keys[] = {
        "points", "covered_points", "coverage_points"};
    for (const auto key : point_keys) {
        if (const Value* points = coverage.find(key); points != nullptr) {
            add_points(snapshot, *points);
        }
    }

    if (const Value* metrics = coverage.find("metrics"); metrics != nullptr) {
        if (!metrics->is_object()) {
            throw json::TypeError("'coverage.metrics' must be an object");
        }
        for (const auto& [name, value] : metrics->as_object()) {
            add_metric(snapshot, name, coverage_metric(value, name));
        }
    }

    if (coverage.find("covered") != nullptr || coverage.find("total") != nullptr) {
        add_metric(snapshot, "coverage", coverage_metric(coverage, "coverage"));
    }

    for (const auto& [name, value] : coverage.as_object()) {
        if (name == "points" || name == "covered_points" ||
            name == "coverage_points" || name == "metrics" ||
            name == "covered" || name == "total") {
            continue;
        }
        if (value.is_array() &&
            (name == "lines" || name == "edges" || name == "regions" ||
             name == "functions" || name == "branches")) {
            add_points(snapshot, value, name);
        } else if (value.is_object() && value.find("covered") != nullptr &&
                   value.find("total") != nullptr) {
            add_metric(snapshot, name, coverage_metric(value, name));
        }
    }
}

void add_corpus(Snapshot& snapshot, const Value& value,
                std::optional<std::string_view> implied_id, bool map_value) {
    std::string id;
    std::string path;
    std::uint64_t size = 0;

    if (value.is_string()) {
        if (map_value && implied_id.has_value()) {
            id = *implied_id;
            path = value.as_string();
        } else {
            id = value.as_string();
        }
    } else if (value.is_object()) {
        if (auto found = optional_string(
                value, {"sha256", "hash", "sha1", "content_hash", "id"});
            found.has_value()) {
            id = *found;
        } else if (implied_id.has_value()) {
            id = *implied_id;
        }
        if (auto found = optional_string(value, {"path", "file", "name"});
            found.has_value()) {
            path = *found;
        }
        if (const Value* size_value = first(value, {"size", "bytes"});
            size_value != nullptr) {
            size = unsigned_integer(*size_value, "size");
        }
    } else {
        throw json::TypeError("corpus entries must be strings or objects");
    }

    id = normalize_signature(id);
    path = normalize_signature(path);
    if (id.empty() && path.empty()) {
        throw json::TypeError("corpus entry needs a hash, id, or path");
    }
    if (id.empty()) {
        id = "path:" + path;
    }

    auto [iterator, inserted] = snapshot.corpus.try_emplace(
        id, CorpusEntry{id, path, size});
    if (!inserted) {
        iterator->second.size = std::max(iterator->second.size, size);
        iterator->second.path = preferred_sample(iterator->second.path, path);
    }
}

void add_corpus_entries(Snapshot& snapshot, const Value& entries) {
    if (!entries.is_array()) {
        throw json::TypeError("corpus entry collection must be an array");
    }
    for (const Value& entry : entries.as_array()) {
        add_corpus(snapshot, entry, std::nullopt, false);
    }
}

void add_corpus_root(Snapshot& snapshot, const Value& corpus) {
    if (corpus.is_array()) {
        add_corpus_entries(snapshot, corpus);
        return;
    }
    if (const Value* entries = first(corpus, {"entries", "items"});
        entries != nullptr) {
        add_corpus_entries(snapshot, *entries);
        return;
    }
    for (const auto& [id, entry] : corpus.as_object()) {
        add_corpus(snapshot, entry, id, true);
    }
}

}  // namespace

std::string normalize_signature(std::string_view signature) {
    signature = trim(signature);
    std::string result;
    result.reserve(signature.size());
    bool pending_space = false;
    for (const unsigned char byte : signature) {
        const bool whitespace =
            byte == ' ' || byte == '\t' || byte == '\n' || byte == '\r';
        if (whitespace) {
            pending_space = !result.empty();
            continue;
        }
        if (pending_space) {
            result.push_back(' ');
            pending_space = false;
        }
        result.push_back(static_cast<char>(byte));
    }
    return result;
}

Snapshot parse_snapshot(const Value& document, std::string fallback_label) {
    if (!document.is_object()) {
        throw json::TypeError("result snapshot must be a JSON object");
    }

    Snapshot snapshot;
    snapshot.label = std::move(fallback_label);
    if (const Value* run = document.find("run");
        run != nullptr && run->is_object()) {
        if (auto label = optional_string(*run, {"label", "name", "version", "id"});
            label.has_value() && !label->empty()) {
            snapshot.label = *label;
        }
    }
    if (auto label = optional_string(document, {"label", "name", "version"});
        label.has_value() && !label->empty()) {
        snapshot.label = *label;
    }

    const Value* crashes = first(document, {"crashes", "crash_signatures"});
    if (crashes != nullptr && !crashes->is_null()) {
        if (!crashes->is_array() && !crashes->is_object()) {
            throw json::TypeError("'crashes' must be an array or object");
        }
    }

    const Value* coverage = document.find("coverage");
    if (coverage != nullptr && !coverage->is_null() && !coverage->is_array() &&
        !coverage->is_object()) {
        throw json::TypeError("'coverage' must be an array or object");
    }

    const Value* corpus = first(document, {"corpus", "corpus_entries"});
    if (corpus != nullptr && !corpus->is_null() && !corpus->is_array() &&
        !corpus->is_object()) {
        throw json::TypeError("'corpus' must be an array or object");
    }

    if (crashes != nullptr && !crashes->is_null()) {
        add_crashes(snapshot, *crashes);
    }
    if (coverage != nullptr && !coverage->is_null()) {
        add_coverage(snapshot, *coverage);
    }
    if (corpus != nullptr && !corpus->is_null()) {
        add_corpus_root(snapshot, *corpus);
    }

    return snapshot;
}

Snapshot load_snapshot(std::string_view path, std::string fallback_label) {
    std::string text;
    if (path == "-") {
        std::ostringstream buffer;
        buffer << std::cin.rdbuf();
        text = buffer.str();
    } else {
        std::ifstream input{std::string(path), std::ios::binary};
        if (!input) {
            throw std::runtime_error("cannot open snapshot '" + std::string(path) + "'");
        }
        std::ostringstream buffer;
        buffer << input.rdbuf();
        if (!input.good() && !input.eof()) {
            throw std::runtime_error("cannot read snapshot '" + std::string(path) + "'");
        }
        text = buffer.str();
    }

    try {
        return parse_snapshot(json::parse(text), std::move(fallback_label));
    } catch (const std::exception& error) {
        throw std::runtime_error("invalid snapshot '" + std::string(path) + "': " +
                                 error.what());
    }
}

}  // namespace fuzzlab
