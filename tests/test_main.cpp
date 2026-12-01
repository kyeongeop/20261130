#include "fuzzlab/compare.h"
#include "fuzzlab/json.h"
#include "fuzzlab/model.h"
#include "fuzzlab/report.h"

#include <algorithm>
#include <exception>
#include <iostream>
#include <string>
#include <string_view>

namespace {

int failures = 0;

void expect(bool condition, std::string_view message) {
    if (!condition) {
        std::cerr << "FAIL: " << message << '\n';
        ++failures;
    }
}

void expect_equal(std::string_view actual, std::string_view expected,
                  std::string_view message) {
    if (actual != expected) {
        std::cerr << "FAIL: " << message << "\n  expected: " << expected
                  << "\n  actual:   " << actual << '\n';
        ++failures;
    }
}

fuzzlab::Snapshot snapshot(std::string_view text, std::string label = "test") {
    return fuzzlab::parse_snapshot(fuzzlab::json::parse(text), std::move(label));
}

const fuzzlab::CrashChange* find_crash(const fuzzlab::Comparison& comparison,
                                       std::string_view signature) {
    for (const auto& change : comparison.crashes) {
        if (change.signature == signature) {
            return &change;
        }
    }
    return nullptr;
}

const fuzzlab::SetChange* find_set(const std::vector<fuzzlab::SetChange>& changes,
                                   std::string_view id) {
    for (const auto& change : changes) {
        if (change.id == id) {
            return &change;
        }
    }
    return nullptr;
}

std::size_t count_kind(const fuzzlab::Comparison& comparison,
                       fuzzlab::ChangeKind kind) {
    return static_cast<std::size_t>(
        std::count_if(comparison.crashes.begin(), comparison.crashes.end(),
                      [kind](const auto& change) { return change.kind == kind; })) +
           static_cast<std::size_t>(
               std::count_if(comparison.coverage_points.begin(),
                             comparison.coverage_points.end(),
                             [kind](const auto& change) { return change.kind == kind; })) +
           static_cast<std::size_t>(
               std::count_if(comparison.corpus.begin(), comparison.corpus.end(),
                             [kind](const auto& change) {
                                 return change.kind == kind;
                             }));
}

void test_json_round_trip() {
    const auto document = fuzzlab::json::parse(
        R"({"text":"line\n\u4e2d\u6587 \ud83d\ude00","n":-12,"f":1.5,"a":[true,null]})");
    expect(document.is_object(), "JSON root is an object");
    expect_equal(document.at("text").as_string(),
                 std::string("line\n\xE4\xB8\xAD\xE6\x96\x87 \xF0\x9F\x98\x80"),
                 "Unicode escapes decoded");
    const std::string encoded = fuzzlab::json::serialize(document, 0);
    const auto reparsed = fuzzlab::json::parse(encoded);
    expect(reparsed.is_object(), "serialized JSON can be parsed");
    expect_equal(reparsed.at("text").as_string(), document.at("text").as_string(),
                 "round trip preserves text");

    bool rejected = false;
    try {
        static_cast<void>(fuzzlab::json::parse(R"({"x":1,})"));
    } catch (const fuzzlab::json::ParseError&) {
        rejected = true;
    }
    expect(rejected, "trailing comma rejected");
}

void test_four_change_classes() {
    const auto baseline = snapshot(R"({
      "label": "baseline",
      "run": {"timestamp": "2026-11-01T00:00:00Z", "duration_ms": 99999},
      "crashes": {
        "asan:heap-buffer-overflow": {"count": 2, "sample": "artifact-a"},
        "ubsan:division-by-zero": {"count": 1},
        "fixed:use-after-free": {"count": 3}
      },
      "coverage": {
        "points": ["src/a.cpp:10", "src/a.cpp:20", "src/old.cpp:7"],
        "metrics": {"edges": {"covered": 10, "total": 20}}
      },
      "corpus": [
        {"sha256": "aaa", "size": 4, "path": "a"},
        {"sha256": "old", "size": 8, "path": "old"}
      ]
    })");
    const auto current = snapshot(R"({
      "label": "current",
      "run": {"timestamp": "2026-11-02T00:00:00Z", "duration_ms": 1},
      "crashes": {
        "ubsan:division-by-zero": {"count": 4},
        "asan:heap-buffer-overflow": {"count": 5, "sample": "artifact-b"},
        "ubsan:integer-overflow": {"count": 1}
      },
      "coverage": {
        "points": ["src/a.cpp:20", "src/a.cpp:10", "src/new.cpp:3"],
        "metrics": {"edges": {"covered": 13, "total": 20}}
      },
      "corpus": [
        {"sha256": "new", "size": 2, "path": "new"},
        {"sha256": "aaa", "size": 4, "path": "a"}
      ]
    })");

    const auto comparison = fuzzlab::compare(baseline, current);
    expect_equal(comparison.baseline_label, "baseline", "baseline label");
    expect_equal(comparison.current_label, "current", "current label");

    const auto* persistent = find_crash(comparison, "asan:heap-buffer-overflow");
    expect(persistent != nullptr &&
               persistent->kind == fuzzlab::ChangeKind::persistent,
           "common crash is persistent");
    expect(persistent != nullptr && persistent->baseline_occurrences == 2 &&
               persistent->current_occurrences == 5,
           "persistent crash keeps both counts");
    expect(persistent != nullptr && persistent->sample == "artifact-b",
           "current sample is preferred");

    const auto* fixed = find_crash(comparison, "fixed:use-after-free");
    expect(fixed != nullptr && fixed->kind == fuzzlab::ChangeKind::fixed,
           "baseline-only crash is fixed");
    const auto* added = find_crash(comparison, "ubsan:integer-overflow");
    expect(added != nullptr && added->kind == fuzzlab::ChangeKind::added,
           "current-only crash is added");

    const auto* point_added = find_set(comparison.coverage_points, "src/new.cpp:3");
    expect(point_added != nullptr &&
               point_added->kind == fuzzlab::ChangeKind::added,
           "new coverage point is added");
    const auto* point_lost = find_set(comparison.coverage_points, "src/old.cpp:7");
    expect(point_lost != nullptr &&
               point_lost->kind == fuzzlab::ChangeKind::disappeared,
           "missing coverage point is disappeared");
    const auto* point_same = find_set(comparison.coverage_points, "src/a.cpp:10");
    expect(point_same != nullptr &&
               point_same->kind == fuzzlab::ChangeKind::persistent,
           "common coverage point is persistent");

    const auto* corpus_added = find_set(comparison.corpus, "new");
    const auto* corpus_lost = find_set(comparison.corpus, "old");
    const auto* corpus_same = find_set(comparison.corpus, "aaa");
    expect(corpus_added != nullptr &&
               corpus_added->kind == fuzzlab::ChangeKind::added,
           "new corpus entry is added");
    expect(corpus_lost != nullptr &&
               corpus_lost->kind == fuzzlab::ChangeKind::disappeared,
           "missing corpus entry is disappeared");
    expect(corpus_same != nullptr &&
               corpus_same->kind == fuzzlab::ChangeKind::persistent,
           "common corpus entry is persistent");

    expect(count_kind(comparison, fuzzlab::ChangeKind::added) == 3,
           "added total includes crash, point, and corpus");
    expect(count_kind(comparison, fuzzlab::ChangeKind::fixed) == 1,
           "fixed total includes only removed crash");
    expect(count_kind(comparison, fuzzlab::ChangeKind::persistent) == 5,
           "persistent total includes all common IDs");
    expect(count_kind(comparison, fuzzlab::ChangeKind::disappeared) == 2,
           "disappeared total includes point and corpus");
    expect(comparison.coverage_metrics.size() == 1,
           "coverage metric compared");
    expect(comparison.coverage_metrics[0].baseline.covered == 10 &&
               comparison.coverage_metrics[0].current.covered == 13,
           "coverage metric values");
}

void test_unknown_signatures_are_separate() {
    const auto baseline = snapshot(R"({
      "crashes": [
        {"signature": "asan:known", "count": 1},
        {"id": "alloc-site", "signature": "unknown: allocation stack",
         "known": false, "count": 2},
        {"sample": "minimized-input"}
      ]
    })");
    const auto current = snapshot(R"({
      "crashes": [
        {"id": "alloc-site", "signature": "unknown: allocation stack",
         "known": false, "count": 3},
        {"signature": "asan:new", "count": 1},
        {"id": "new-site", "signature": "unsymbolized: frame", "count": 1}
      ]
    })");

    const auto comparison = fuzzlab::compare(baseline, current);
    expect(comparison.crashes.size() == 2, "only known signatures are classified");
    expect(comparison.crashes[0].signature == "asan:known" &&
               comparison.crashes[0].kind == fuzzlab::ChangeKind::fixed,
           "known baseline crash is fixed");
    expect(comparison.crashes[1].kind == fuzzlab::ChangeKind::added,
           "unknown crashes never enter known crash list");
    expect(comparison.unknown_crashes.size() == 3,
           "unknown signatures are preserved separately");
    expect(comparison.unknown_crashes[0].key == "unknown:alloc-site" &&
               comparison.unknown_crashes[0].baseline_occurrences == 2 &&
               comparison.unknown_crashes[0].current_occurrences == 3,
           "matching unknown key keeps counts");
    expect(comparison.unknown_crashes[2].key == "unknown:new-site",
           "new unknown signature appears and is sorted");

    const std::string report = fuzzlab::render_json(comparison);
    const auto document = fuzzlab::json::parse(report);
    expect(document.at("unknown_signatures").as_array().size() == 3,
           "JSON report has a dedicated unknown_signatures section");
    expect(document.at("changes").at("added").at("crashes").as_array().size() == 1,
           "JSON report classifies only known added crash");
}

void test_determinism_ignores_time_and_input_order() {
    const auto first = snapshot(R"({
      "label": "same-version",
      "run": {"timestamp": "2030-01-01T00:00:00Z", "duration_ms": 1000000},
      "crashes": [
        {"signature": "z:crash", "count": 1, "sample": "z-sample"},
        {"signature": "a:crash", "count": 2, "sample": "a-sample"},
        {"id": "unknown-id", "known": false, "signature": "?",
         "count": 1, "sample": "u1"}
      ],
      "coverage": {
        "points": ["z:point", "a:point", "m:point"],
        "metrics": {"edges": [3, 5], "lines": [1, 2]}
      },
      "corpus": [
        {"hash": "z", "size": 3},
        {"hash": "a", "size": 1}
      ]
    })");
    const auto second = snapshot(R"({
      "label": "same-version",
      "run": {"timestamp": "1999-12-31T23:59:59Z", "duration_ms": 1},
      "crashes": [
        {"id": "unknown-id", "sample": "u1", "count": 1, "known": false,
         "signature": "?"},
        {"signature": "a:crash", "sample": "a-sample", "count": 2},
        {"signature": "z:crash", "sample": "z-sample", "count": 1}
      ],
      "coverage": {
        "metrics": {"lines": [1, 2], "edges": [3, 5]},
        "points": ["m:point", "a:point", "z:point"]
      },
      "corpus": [
        {"hash": "a", "size": 1},
        {"hash": "z", "size": 3}
      ]
    })");

    expect_equal(fuzzlab::render_json(fuzzlab::compare(first, second)),
                 fuzzlab::render_json(fuzzlab::compare(first, first)),
                 "metadata timestamps and durations never affect report");
    expect_equal(fuzzlab::render_json(fuzzlab::compare(second, second)),
                 fuzzlab::render_json(fuzzlab::compare(first, first)),
                 "input ordering never affects report");
}

void test_duplicate_merging_is_order_independent() {
    const auto first = snapshot(R"({
      "crashes": [
        {"signature": "asan:duplicate", "count": 1, "sample": "z"},
        {"signature": "asan:duplicate", "count": 2, "sample": "a"},
        {"id": "unknown", "signature": "unknown: frame", "count": 1,
         "sample": "y"},
        {"id": "unknown", "signature": "unknown: frame", "count": 2,
         "sample": "b"}
      ],
      "coverage": {"points": ["x", "x", "a"]},
      "corpus": [
        {"hash": "same", "size": 4, "path": "z"},
        {"hash": "same", "size": 8, "path": "a"}
      ]
    })");
    const auto second = snapshot(R"({
      "crashes": [
        {"id": "unknown", "signature": "unknown: frame", "count": 2,
         "sample": "b"},
        {"signature": "asan:duplicate", "count": 2, "sample": "a"},
        {"id": "unknown", "signature": "unknown: frame", "count": 1,
         "sample": "y"},
        {"signature": "asan:duplicate", "count": 1, "sample": "z"}
      ],
      "coverage": {"points": ["a", "x", "x"]},
      "corpus": [
        {"hash": "same", "size": 8, "path": "a"},
        {"hash": "same", "size": 4, "path": "z"}
      ]
    })");

    expect(first.crashes.at("asan:duplicate").occurrences == 3 &&
               first.crashes.at("asan:duplicate").sample == "a",
           "duplicate crashes merge counts and choose stable sample");
    expect_equal(fuzzlab::render_json(fuzzlab::compare(first, first)),
                 fuzzlab::render_json(fuzzlab::compare(second, second)),
                 "duplicate input order does not affect report");
}

void test_invalid_snapshot() {
    bool rejected = false;
    try {
        static_cast<void>(snapshot(R"({"crashes": 17})"));
    } catch (const fuzzlab::json::TypeError&) {
        rejected = true;
    }
    expect(rejected, "invalid crash collection is rejected");

    rejected = false;
    try {
        static_cast<void>(snapshot(
            R"({"coverage": {"metrics": {"edges": {"covered": 9, "total": 3}}}})"));
    } catch (const fuzzlab::json::TypeError&) {
        rejected = true;
    }
    expect(rejected, "covered > total is rejected");
}

}  // namespace

int main() {
    try {
        test_json_round_trip();
        test_four_change_classes();
        test_unknown_signatures_are_separate();
        test_determinism_ignores_time_and_input_order();
        test_duplicate_merging_is_order_independent();
        test_invalid_snapshot();
    } catch (const std::exception& error) {
        std::cerr << "UNEXPECTED EXCEPTION: " << error.what() << '\n';
        return 1;
    }

    if (failures != 0) {
        std::cerr << failures << " test assertion(s) failed\n";
        return 1;
    }
    std::cout << "All FuzzLab tests passed\n";
    return 0;
}
