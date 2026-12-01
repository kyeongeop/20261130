#include "fuzzlab/report.h"

#include <algorithm>
#include <cstdint>
#include <iomanip>
#include <limits>
#include <sstream>

namespace fuzzlab {
namespace {

using json::Value;

Value number(std::uint64_t value) {
    if (value <=
        static_cast<std::uint64_t>(std::numeric_limits<std::int64_t>::max())) {
        return Value(static_cast<std::int64_t>(value));
    }
    return Value(static_cast<double>(value));
}

Value percentage(const CoverageMetric& metric) {
    if (metric.total == 0) {
        return Value(0.0);
    }
    return Value(100.0 * static_cast<double>(metric.covered) /
                 static_cast<double>(metric.total));
}

double percentage_number(const CoverageMetric& metric) {
    if (metric.total == 0) {
        return 0.0;
    }
    return 100.0 * static_cast<double>(metric.covered) /
           static_cast<double>(metric.total);
}

Value metric_view(const CoverageMetric& metric) {
    return Value(Value::Object{
        {"covered", number(metric.covered)},
        {"rate_percent", percentage(metric)},
        {"total", number(metric.total)},
    });
}

Value crash_change(const CrashChange& change) {
    Value::Object object{
        {"baseline_occurrences", number(change.baseline_occurrences)},
        {"current_occurrences", number(change.current_occurrences)},
        {"signature", Value(change.signature)},
    };
    if (!change.sample.empty()) {
        object.emplace("sample", Value(change.sample));
    }
    return Value(std::move(object));
}

Value corpus_change(const SetChange& change) {
    Value::Object object{
        {"baseline_size", number(change.baseline_size)},
        {"current_size", number(change.current_size)},
        {"id", Value(change.id)},
    };
    if (!change.path.empty()) {
        object.emplace("path", Value(change.path));
    }
    return Value(std::move(object));
}

Value::Array crash_changes(const Comparison& comparison, ChangeKind kind) {
    Value::Array result;
    for (const CrashChange& change : comparison.crashes) {
        if (change.kind == kind) {
            result.push_back(crash_change(change));
        }
    }
    return result;
}

Value::Array point_changes(const Comparison& comparison, ChangeKind kind) {
    Value::Array result;
    for (const SetChange& change : comparison.coverage_points) {
        if (change.kind == kind) {
            result.emplace_back(change.id);
        }
    }
    return result;
}

Value::Array corpus_changes(const Comparison& comparison, ChangeKind kind) {
    Value::Array result;
    for (const SetChange& change : comparison.corpus) {
        if (change.kind == kind) {
            result.push_back(corpus_change(change));
        }
    }
    return result;
}

Value change_group(const Comparison& comparison, ChangeKind kind) {
    Value::Array crashes = crash_changes(comparison, kind);
    Value::Array points = point_changes(comparison, kind);
    Value::Array corpus = corpus_changes(comparison, kind);
    return Value(Value::Object{
        {"corpus_entries", Value(std::move(corpus))},
        {"coverage_points", Value(std::move(points))},
        {"crashes", Value(std::move(crashes))},
    });
}

Value count_group(const Comparison& comparison, ChangeKind kind) {
    const auto count = [kind](const auto& changes) {
        return static_cast<std::uint64_t>(
            std::count_if(changes.begin(), changes.end(), [kind](const auto& change) {
                return change.kind == kind;
            }));
    };
    return Value(Value::Object{
        {"corpus_entries", number(count(comparison.corpus))},
        {"coverage_points", number(count(comparison.coverage_points))},
        {"crashes", number(count(comparison.crashes))},
    });
}

Value metrics_json(const Comparison& comparison) {
    Value::Array result;
    for (const MetricChange& change : comparison.coverage_metrics) {
        result.push_back(Value(Value::Object{
            {"baseline", metric_view(change.baseline)},
            {"current", metric_view(change.current)},
            {"delta", Value(Value::Object{
                          {"covered",
                           Value(static_cast<double>(change.current.covered) -
                                 static_cast<double>(change.baseline.covered))},
                          {"rate_points", Value(percentage_number(change.current) -
                                                percentage_number(change.baseline))},
                          {"total", Value(static_cast<double>(change.current.total) -
                                          static_cast<double>(change.baseline.total))},
                      })},
            {"name", Value(change.name)},
        }));
    }
    return Value(std::move(result));
}

Value unknown_json(const Comparison& comparison) {
    Value::Array result;
    for (const UnknownCrash& crash : comparison.unknown_crashes) {
        Value::Object object{
            {"baseline_occurrences", number(crash.baseline_occurrences)},
            {"current_occurrences", number(crash.current_occurrences)},
            {"key", Value(crash.key)},
            {"signature", Value(crash.signature)},
        };
        if (!crash.sample.empty()) {
            object.emplace("sample", Value(crash.sample));
        }
        result.push_back(Value(std::move(object)));
    }
    return Value(std::move(result));
}

}  // namespace

std::string render_json(const Comparison& comparison) {
    Value document(Value::Object{
        {"baseline", Value(Value::Object{{"label", Value(comparison.baseline_label)}})},
        {"changes", Value(Value::Object{
                        {"added", change_group(comparison, ChangeKind::added)},
                        {"disappeared",
                         change_group(comparison, ChangeKind::disappeared)},
                        {"fixed", change_group(comparison, ChangeKind::fixed)},
                        {"persistent",
                         change_group(comparison, ChangeKind::persistent)},
                    })},
        {"coverage_metrics", metrics_json(comparison)},
        {"current", Value(Value::Object{{"label", Value(comparison.current_label)}})},
        {"schema", Value("fuzzlab.result-comparison.v1")},
        {"summary", Value(Value::Object{
                        {"added", count_group(comparison, ChangeKind::added)},
                        {"disappeared",
                         count_group(comparison, ChangeKind::disappeared)},
                        {"fixed", count_group(comparison, ChangeKind::fixed)},
                        {"persistent",
                         count_group(comparison, ChangeKind::persistent)},
                    })},
        {"unknown_signatures", unknown_json(comparison)},
    });
    return json::serialize(document);
}

namespace {

std::size_t count_kind(const Comparison& comparison, ChangeKind kind) {
    return static_cast<std::size_t>(
               std::count_if(comparison.crashes.begin(), comparison.crashes.end(),
                             [kind](const CrashChange& change) {
                                 return change.kind == kind;
                             })) +
           static_cast<std::size_t>(
               std::count_if(comparison.coverage_points.begin(),
                             comparison.coverage_points.end(),
                             [kind](const SetChange& change) {
                                 return change.kind == kind;
                             })) +
           static_cast<std::size_t>(
               std::count_if(comparison.corpus.begin(), comparison.corpus.end(),
                             [kind](const SetChange& change) {
                                 return change.kind == kind;
                             }));
}

std::string one_line(std::string_view text) {
    std::string result;
    result.reserve(text.size());
    for (const char ch : text) {
        result.push_back(ch == '\n' || ch == '\r' ? ' ' : ch);
    }
    return result;
}

std::string percent_text(const CoverageMetric& metric) {
    std::ostringstream output;
    output << std::fixed << std::setprecision(3) << percentage_number(metric) << '%';
    return output.str();
}

void print_crashes(std::ostringstream& output, const Comparison& comparison,
                   ChangeKind kind) {
    std::size_t count = 0;
    for (const CrashChange& change : comparison.crashes) {
        if (change.kind != kind) {
            continue;
        }
        ++count;
        output << "      " << to_string(kind) << " signature=" << change.signature
               << " baseline=" << change.baseline_occurrences
               << " current=" << change.current_occurrences;
        if (!change.sample.empty()) {
            output << " sample=" << one_line(change.sample);
        }
        output << '\n';
    }
    if (count == 0) {
        output << "      (none)\n";
    }
}

void print_points(std::ostringstream& output, const Comparison& comparison,
                  ChangeKind kind) {
    std::size_t count = 0;
    for (const SetChange& change : comparison.coverage_points) {
        if (change.kind != kind) {
            continue;
        }
        ++count;
        output << "      " << change.id << '\n';
    }
    if (count == 0) {
        output << "      (none)\n";
    }
}

void print_corpus(std::ostringstream& output, const Comparison& comparison,
                  ChangeKind kind) {
    std::size_t count = 0;
    for (const SetChange& change : comparison.corpus) {
        if (change.kind != kind) {
            continue;
        }
        ++count;
        output << "      " << change.id;
        if (!change.path.empty()) {
            output << " path=" << one_line(change.path);
        }
        output << " baseline_size=" << change.baseline_size
               << " current_size=" << change.current_size << '\n';
    }
    if (count == 0) {
        output << "      (none)\n";
    }
}

}  // namespace

std::string render_text(const Comparison& comparison) {
    std::ostringstream output;
    output << "FuzzLab result comparison\n"
           << "baseline: " << one_line(comparison.baseline_label) << '\n'
           << "current:  " << one_line(comparison.current_label) << "\n\n";

    output << "Summary\n"
           << "  " << std::left << std::setw(14) << "status" << std::right
           << std::setw(16) << "crashes" << std::setw(16) << "coverage_points"
           << std::setw(16) << "corpus_entries" << " total\n";
    for (const ChangeKind kind :
         {ChangeKind::added, ChangeKind::fixed, ChangeKind::persistent,
          ChangeKind::disappeared}) {
        const auto crash_count = static_cast<std::size_t>(
            std::count_if(comparison.crashes.begin(), comparison.crashes.end(),
                          [kind](const CrashChange& change) {
                              return change.kind == kind;
                          }));
        const auto point_count = static_cast<std::size_t>(
            std::count_if(comparison.coverage_points.begin(),
                          comparison.coverage_points.end(),
                          [kind](const SetChange& change) {
                              return change.kind == kind;
                          }));
        const auto corpus_count = static_cast<std::size_t>(
            std::count_if(comparison.corpus.begin(), comparison.corpus.end(),
                          [kind](const SetChange& change) {
                              return change.kind == kind;
                          }));
        output << "  " << std::left << std::setw(14) << to_string(kind) << std::right
               << std::setw(16) << crash_count << std::setw(16) << point_count
               << std::setw(16) << corpus_count << std::setw(10) << count_kind(comparison, kind)
               << '\n';
    }

    output << "\nCoverage metrics\n";
    if (comparison.coverage_metrics.empty()) {
        output << "  (none)\n";
    } else {
        for (const MetricChange& change : comparison.coverage_metrics) {
            const double delta = percentage_number(change.current) -
                                 percentage_number(change.baseline);
            const double covered_delta =
                static_cast<double>(change.current.covered) -
                static_cast<double>(change.baseline.covered);
            const double total_delta =
                static_cast<double>(change.current.total) -
                static_cast<double>(change.baseline.total);
            output << "  " << change.name << ": " << change.baseline.covered << '/'
                   << change.baseline.total << " (" << percent_text(change.baseline)
                   << ") -> " << change.current.covered << '/'
                   << change.current.total << " (" << percent_text(change.current)
                   << "), delta=" << std::showpos << std::fixed << std::setprecision(1)
                   << covered_delta << " covered, " << total_delta << " total, "
                   << delta << " pp" << std::noshowpos << '\n';
        }
    }

    output << "\nChanges\n";
    for (const ChangeKind kind :
         {ChangeKind::added, ChangeKind::fixed, ChangeKind::persistent,
          ChangeKind::disappeared}) {
        output << "  " << to_string(kind) << "\n";
        if (kind == ChangeKind::added || kind == ChangeKind::fixed ||
            kind == ChangeKind::persistent) {
            output << "    crashes\n";
            print_crashes(output, comparison, kind);
        }
        if (kind == ChangeKind::added || kind == ChangeKind::persistent ||
            kind == ChangeKind::disappeared) {
            output << "    coverage_points\n";
            print_points(output, comparison, kind);
            output << "    corpus_entries\n";
            print_corpus(output, comparison, kind);
        }
    }

    output << "\nUnknown signatures (reported separately, never classified)\n";
    if (comparison.unknown_crashes.empty()) {
        output << "  (none)\n";
    } else {
        for (const UnknownCrash& crash : comparison.unknown_crashes) {
            output << "  " << crash.key << " signature=" << crash.signature
                   << " baseline=" << crash.baseline_occurrences
                   << " current=" << crash.current_occurrences;
            if (!crash.sample.empty()) {
                output << " sample=" << one_line(crash.sample);
            }
            output << '\n';
        }
    }
    return output.str();
}

}  // namespace fuzzlab
