#include "fuzzlab/compare.h"

#include <algorithm>
#include <set>

namespace fuzzlab {

std::string_view to_string(ChangeKind kind) {
    switch (kind) {
        case ChangeKind::added:
            return "added";
        case ChangeKind::fixed:
            return "fixed";
        case ChangeKind::persistent:
            return "persistent";
        case ChangeKind::disappeared:
            return "disappeared";
    }
    return "unknown";
}

namespace {

void compare_crashes(const Snapshot& baseline, const Snapshot& current,
                     std::vector<CrashChange>& changes) {
    auto before = baseline.crashes.begin();
    auto after = current.crashes.begin();
    while (before != baseline.crashes.end() || after != current.crashes.end()) {
        if (after == current.crashes.end() ||
            (before != baseline.crashes.end() && before->first < after->first)) {
            const CrashRecord& record = before->second;
            changes.push_back(CrashChange{ChangeKind::fixed, record.signature,
                                          record.sample, record.occurrences, 0});
            ++before;
        } else if (before == baseline.crashes.end() || after->first < before->first) {
            const CrashRecord& record = after->second;
            changes.push_back(CrashChange{ChangeKind::added, record.signature,
                                          record.sample, 0, record.occurrences});
            ++after;
        } else {
            const CrashRecord& old_record = before->second;
            const CrashRecord& new_record = after->second;
            changes.push_back(CrashChange{
                ChangeKind::persistent, new_record.signature,
                new_record.sample.empty() ? old_record.sample : new_record.sample,
                old_record.occurrences, new_record.occurrences});
            ++before;
            ++after;
        }
    }
}

void compare_points(const Snapshot& baseline, const Snapshot& current,
                    std::vector<SetChange>& changes) {
    auto before = baseline.coverage_points.begin();
    auto after = current.coverage_points.begin();
    while (before != baseline.coverage_points.end() ||
           after != current.coverage_points.end()) {
        if (after == current.coverage_points.end() ||
            (before != baseline.coverage_points.end() && *before < *after)) {
            changes.push_back(SetChange{ChangeKind::disappeared, *before, {}, 0, 0});
            ++before;
        } else if (before == baseline.coverage_points.end() || *after < *before) {
            changes.push_back(SetChange{ChangeKind::added, *after, {}, 0, 0});
            ++after;
        } else {
            changes.push_back(SetChange{ChangeKind::persistent, *after, {}, 0, 0});
            ++before;
            ++after;
        }
    }
}

void compare_corpus(const Snapshot& baseline, const Snapshot& current,
                    std::vector<SetChange>& changes) {
    auto before = baseline.corpus.begin();
    auto after = current.corpus.begin();
    while (before != baseline.corpus.end() || after != current.corpus.end()) {
        if (after == current.corpus.end() ||
            (before != baseline.corpus.end() && before->first < after->first)) {
            const CorpusEntry& entry = before->second;
            changes.push_back(SetChange{ChangeKind::disappeared, entry.id, entry.path,
                                        entry.size, 0});
            ++before;
        } else if (before == baseline.corpus.end() || after->first < before->first) {
            const CorpusEntry& entry = after->second;
            changes.push_back(SetChange{ChangeKind::added, entry.id, entry.path, 0,
                                        entry.size});
            ++after;
        } else {
            const CorpusEntry& old_entry = before->second;
            const CorpusEntry& new_entry = after->second;
            changes.push_back(SetChange{
                ChangeKind::persistent, new_entry.id,
                new_entry.path.empty() ? old_entry.path : new_entry.path,
                old_entry.size, new_entry.size});
            ++before;
            ++after;
        }
    }
}

void compare_metrics(const Snapshot& baseline, const Snapshot& current,
                     std::vector<MetricChange>& changes) {
    std::set<std::string, std::less<>> names;
    for (const auto& [name, unused] : baseline.coverage_metrics) {
        names.insert(name);
    }
    for (const auto& [name, unused] : current.coverage_metrics) {
        names.insert(name);
    }
    for (const auto& name : names) {
        const auto before = baseline.coverage_metrics.find(name);
        const auto after = current.coverage_metrics.find(name);
        const CoverageMetric empty;
        changes.push_back(MetricChange{
            name, before == baseline.coverage_metrics.end() ? empty : before->second,
            after == current.coverage_metrics.end() ? empty : after->second});
    }
}

void compare_unknown(const Snapshot& baseline, const Snapshot& current,
                     std::vector<UnknownCrash>& changes) {
    std::set<std::string, std::less<>> keys;
    for (const auto& [key, unused] : baseline.unknown_crashes) {
        keys.insert(key);
    }
    for (const auto& [key, unused] : current.unknown_crashes) {
        keys.insert(key);
    }
    for (const auto& key : keys) {
        const auto before = baseline.unknown_crashes.find(key);
        const auto after = current.unknown_crashes.find(key);
        const CrashRecord* old_record =
            before == baseline.unknown_crashes.end() ? nullptr : &before->second;
        const CrashRecord* new_record =
            after == current.unknown_crashes.end() ? nullptr : &after->second;
        const CrashRecord* display = new_record != nullptr ? new_record : old_record;

        std::string signature = display->signature;
        std::string sample = display->sample;
        if (new_record != nullptr && old_record != nullptr) {
            sample = new_record->sample.empty() ? old_record->sample : new_record->sample;
        }
        changes.push_back(UnknownCrash{
            key, std::move(signature), std::move(sample),
            old_record == nullptr ? 0 : old_record->occurrences,
            new_record == nullptr ? 0 : new_record->occurrences});
    }
}

}  // namespace

Comparison compare(const Snapshot& baseline, const Snapshot& current) {
    Comparison result;
    result.baseline_label = baseline.label;
    result.current_label = current.label;
    compare_crashes(baseline, current, result.crashes);
    compare_points(baseline, current, result.coverage_points);
    compare_corpus(baseline, current, result.corpus);
    compare_metrics(baseline, current, result.coverage_metrics);
    compare_unknown(baseline, current, result.unknown_crashes);
    return result;
}

bool has_added_findings(const Comparison& comparison) {
    return std::any_of(comparison.crashes.begin(), comparison.crashes.end(),
                       [](const CrashChange& change) {
                           return change.kind == ChangeKind::added;
                       }) ||
           std::any_of(comparison.unknown_crashes.begin(),
                       comparison.unknown_crashes.end(),
                       [](const UnknownCrash& crash) {
                           return crash.baseline_occurrences == 0 &&
                                  crash.current_occurrences != 0;
                       });
}

}  // namespace fuzzlab
