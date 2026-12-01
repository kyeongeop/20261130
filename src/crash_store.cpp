#include "crashlab/crash_store.hpp"

#include "crashlab/demo_data.hpp"
#include "crashlab/signature.hpp"

#include <algorithm>
#include <chrono>
#include <ctime>
#include <filesystem>
#include <fstream>
#include <iomanip>
#include <limits>
#include <map>
#include <random>
#include <set>
#include <sstream>
#include <utility>

namespace crashlab {
namespace {

std::string nowIso() {
  const auto now = std::chrono::system_clock::now();
  const std::time_t time = std::chrono::system_clock::to_time_t(now);
  std::tm utc{};
  gmtime_r(&time, &utc);
  std::ostringstream out;
  out << std::put_time(&utc, "%Y-%m-%dT%H:%M:%SZ");
  return out.str();
}

std::string textField(const Json& object,
                      std::initializer_list<std::string_view> keys,
                      std::string fallback = {}) {
  for (const auto key : keys) {
    if (const Json* value = object.get(key); value && value->isString()) {
      return value->asString();
    }
  }
  return fallback;
}

std::string safeInputPreview(std::string_view input) {
  std::string preview;
  preview.reserve(std::min<std::size_t>(input.size(), 600));
  for (const char c : input) {
    if (preview.size() >= 512) {
      preview += "...";
      break;
    }
    preview.push_back(c);
  }
  return preview;
}

std::vector<std::string> rawFrameLines(std::string_view raw) {
  std::vector<std::string> frames;
  std::size_t start = 0;
  while (start <= raw.size()) {
    const std::size_t end = raw.find('\n', start);
    const std::string_view line = raw.substr(
        start, end == std::string_view::npos ? raw.size() - start : end - start);
    const std::string cleaned = trim(line);
    if (cleaned.starts_with("#") || cleaned.starts_with("    #")) {
      frames.push_back(cleaned);
    }
    if (end == std::string_view::npos) break;
    start = end + 1;
  }
  return frames;
}

std::string randomHex(std::size_t bytes) {
  std::random_device device;
  std::ostringstream out;
  out << std::hex << std::setfill('0');
  for (std::size_t i = 0; i < bytes; ++i) {
    out << std::setw(2) << (device() & 0xffu);
  }
  return out.str();
}

std::uint64_t saturatingAdd(std::uint64_t left, std::uint64_t right) {
  if (right > std::numeric_limits<std::uint64_t>::max() - left) {
    return std::numeric_limits<std::uint64_t>::max();
  }
  return left + right;
}

}  // namespace

OperationResult OperationResult::success(Json value) {
  return {true, {}, std::move(value)};
}

OperationResult OperationResult::failure(std::string error) {
  return {false, std::move(error), Json(nullptr)};
}

CrashStore::CrashStore(std::string data_path) : data_path_(std::move(data_path)) {}

void CrashStore::loadOrSeed() {
  reports_.clear();
  if (std::filesystem::exists(data_path_)) {
    std::ifstream input(data_path_, std::ios::binary);
    if (!input) {
      throw JsonError("cannot open state file: " + data_path_);
    }
    std::ostringstream buffer;
    buffer << input.rdbuf();
    const Json root = Json::parse(buffer.str());
    const Json* reports = root.get("reports");
    if (reports && reports->isArray()) {
      for (const Json& entry : reports->asArray()) {
        const OperationResult result = ingest(entry);
        if (!result.ok) {
          throw JsonError("invalid persisted report: " + result.error);
        }
      }
    }
  }
  if (reports_.empty()) {
    seedDemo();
  }
  dirty_ = false;
}

void CrashStore::seedDemo() {
  const Json entries = demoReports();
  if (!entries.isArray()) return;
  for (const Json& entry : entries.asArray()) {
    const OperationResult result = ingest(entry);
    if (!result.ok) {
      throw JsonError("invalid demo report: " + result.error);
    }
  }
  dirty_ = true;
  save();
}

void CrashStore::save() const {
  const std::filesystem::path path(data_path_);
  if (path.has_parent_path()) {
    std::filesystem::create_directories(path.parent_path());
  }
  Json root = Json::Object{};
  root["version"] = 1;
  Json::Array entries;
  entries.reserve(reports_.size());
  for (const CrashReport& report : reports_) {
    Json entry = reportJson(report, true);
    entry["manualGroup"] = report.manual_group;
    entry["manualLabel"] = report.manual_label;
    entries.push_back(std::move(entry));
  }
  root["reports"] = std::move(entries);
  root["savedAt"] = nowIso();

  const std::string temporary = data_path_ + ".tmp";
  {
    std::ofstream output(temporary, std::ios::binary | std::ios::trunc);
    if (!output) throw JsonError("cannot write state file: " + temporary);
    const std::string text = root.dump(2);
    output.write(text.data(), static_cast<std::streamsize>(text.size()));
    if (!output) throw JsonError("failed while writing state file");
  }
  std::error_code error;
  std::filesystem::rename(temporary, path, error);
  if (error) {
    throw JsonError("cannot publish state file: " + error.message());
  }
}

CrashReport CrashStore::parseReport(const Json& value) const {
  if (!value.isObject()) throw JsonError("report must be a JSON object");

  CrashReport report;
  report.id = textField(value, {"id", "reportId", "report_id"});
  report.build = textField(value, {"build", "buildId", "build_id"}, "unknown-build");
  report.error_type = textField(value, {"errorType", "error_type", "type"});
  report.timestamp = textField(value, {"timestamp", "createdAt", "created_at"}, nowIso());
  report.manual_group = textField(value, {"manualGroup", "manual_group"});
  report.manual_label = textField(value, {"manualLabel", "manual_label"});

  if (const Json* occurrences = value.get("occurrences");
      occurrences && occurrences->isNumber()) {
    report.occurrences =
        static_cast<std::uint64_t>(std::max<std::int64_t>(1, occurrences->asInt(1)));
  }
  if (const Json* size = value.get("inputSize");
      size && size->isNumber()) {
    report.input_size =
        static_cast<std::uint64_t>(std::max<std::int64_t>(0, size->asInt(0)));
  }

  const std::string raw = textField(value, {"rawReport", "raw_report", "raw"});
  if (report.error_type.empty() && !raw.empty()) {
    report.error_type = normalizeErrorType(raw);
  }
  if (report.error_type.empty()) report.error_type = "unknown-error";
  report.error_type = normalizeErrorType(report.error_type);

  if (const Json* frames = value.get("stackFrames"); frames && frames->isArray()) {
    for (const Json& frame : frames->asArray()) {
      if (frame.isString()) {
        report.frames.push_back(canonicalizeFrame(frame.asString()));
      } else if (frame.isObject()) {
        std::string display = textField(frame, {"display", "frame", "symbol"});
        if (display.empty()) {
          display = textField(frame, {"function", "func"});
          const std::string file = textField(frame, {"file", "path"});
          if (!file.empty()) {
            display += " " + file + ":" +
                       std::to_string(frame["line"].asInt(0));
          }
        }
        report.frames.push_back(canonicalizeFrame(display));
      }
    }
  } else if (const Json* frames = value.get("frames"); frames && frames->isArray()) {
    for (const Json& frame : frames->asArray()) {
      if (frame.isString()) {
        report.frames.push_back(canonicalizeFrame(frame.asString()));
      } else if (frame.isObject()) {
        std::string display = textField(frame, {"display", "frame", "symbol"});
        if (display.empty()) {
          display = textField(frame, {"function", "func"});
          const std::string file = textField(frame, {"file", "path"});
          if (!file.empty()) {
            display += " " + file + ":" + std::to_string(frame["line"].asInt(0));
          }
        }
        report.frames.push_back(canonicalizeFrame(display));
      }
    }
  }
  if (report.frames.empty()) {
    for (const std::string& line : rawFrameLines(raw)) {
      report.frames.push_back(canonicalizeFrame(line));
    }
  }
  if (report.frames.empty()) {
    report.frames.push_back(canonicalizeFrame("unknown-frame unknown.cpp:0"));
  }

  std::string input;
  if (const Json* input_value = value.get("input"); input_value && input_value->isString()) {
    input = input_value->asString();
  }
  if (report.input_size == 0) report.input_size = input.size();
  report.input_preview = input.empty()
                             ? textField(value, {"inputPreview", "input_preview"},
                                         "(input not archived)")
                             : safeInputPreview(input);
  if (report.input_preview.size() > 512) report.input_preview.resize(512);

  report.input_summary = textField(value, {"inputSummary", "input_summary"});
  if (report.input_summary.empty()) {
    report.input_summary = input.empty() ? "input not archived" : summarizeInput(input);
  }
  report.input_summary = normalizeInputSummary(report.input_summary);
  report.signature =
      computeSignature(report.error_type, report.frames, report.input_summary);
  if (report.id.empty()) report.id = makeReportId(report);
  return report;
}

std::optional<std::size_t> CrashStore::reportIndex(const std::string& id) const {
  for (std::size_t i = 0; i < reports_.size(); ++i) {
    if (reports_[i].id == id) return i;
  }
  return std::nullopt;
}

std::string CrashStore::makeReportId(const CrashReport& report) const {
  std::size_t number = reports_.size() + 1;
  while (true) {
    std::ostringstream id;
    id << "r-" << std::setw(4) << std::setfill('0') << number;
    if (!reportIndex(id.str()) && id.str() != report.id) return id.str();
    ++number;
  }
}

void CrashStore::touch(std::string& target, std::string value) {
  if (value.empty()) return;
  if (target.empty() || value < target) target = std::move(value);
}

OperationResult CrashStore::ingest(const Json& value) {
  try {
    CrashReport report = parseReport(value);
    if (reportIndex(report.id)) {
      return OperationResult::failure("report id already exists: " + report.id);
    }
    reports_.push_back(std::move(report));
    dirty_ = true;
    return OperationResult::success(reportJson(reports_.back(), false));
  } catch (const std::exception& error) {
    return OperationResult::failure(error.what());
  }
}

OperationResult CrashStore::ingestMany(const Json& value) {
  Json::Array entries;
  if (value.isArray()) {
    entries = value.asArray();
  } else if (value.isObject()) {
    if (const Json* reports = value.get("reports"); reports && reports->isArray()) {
      entries = reports->asArray();
    } else {
      entries.push_back(value);
    }
  } else {
    return OperationResult::failure("expected a report object or an array of reports");
  }
  if (entries.empty()) return OperationResult::failure("no reports supplied");

  std::vector<CrashReport> pending;
  std::set<std::string> seen;
  try {
    for (std::size_t i = 0; i < entries.size(); ++i) {
      CrashReport report = parseReport(entries[i]);
      if (reportIndex(report.id) || seen.contains(report.id)) {
        return OperationResult::failure(
            "duplicate report id at index " + std::to_string(i) + ": " + report.id);
      }
      seen.insert(report.id);
      pending.push_back(std::move(report));
    }
  } catch (const std::exception& error) {
    return OperationResult::failure(error.what());
  }

  Json::Array imported;
  for (CrashReport& report : pending) {
    reports_.push_back(std::move(report));
    imported.push_back(reports_.back().id);
  }
  dirty_ = true;
  return OperationResult::success(Json::Object{{"imported", static_cast<std::uint64_t>(imported.size())},
                                                 {"ids", std::move(imported)}});
}

std::vector<Cluster> CrashStore::clusters() const {
  std::vector<const CrashReport*> ordered;
  ordered.reserve(reports_.size());
  for (const CrashReport& report : reports_) ordered.push_back(&report);
  std::sort(ordered.begin(), ordered.end(), [](const auto* left, const auto* right) {
    if (left->timestamp != right->timestamp) return left->timestamp < right->timestamp;
    return left->id < right->id;
  });

  std::map<std::string, std::vector<const CrashReport*>> groups;
  for (const CrashReport* report : ordered) {
    const std::string key = report->manual_group.empty()
                                ? "auto:" + report->signature
                                : report->manual_group;
    groups[key].push_back(report);
  }

  std::vector<Cluster> result;
  result.reserve(groups.size());
  for (const auto& [key, members] : groups) {
    if (members.empty()) continue;
    Cluster cluster;
    const CrashReport& first = *members.front();
    cluster.manual = !first.manual_group.empty();
    cluster.id = cluster.manual ? first.manual_group : "sig-" + first.signature;
    cluster.signature = first.signature;
    cluster.error_type = first.error_type;
    cluster.input_summary = first.input_summary;
    cluster.label = cluster.manual ? first.manual_label : shortSignature(first.signature);
    if (cluster.label.empty()) cluster.label = shortSignature(first.signature);
    cluster.frames = first.frames;
    cluster.representative_report_id = first.id;
    cluster.representative_input = first.input_preview;

    std::map<std::string, BuildCount> build_counts;
    for (const CrashReport* report : members) {
      cluster.reports.push_back(*report);
      cluster.occurrences = saturatingAdd(cluster.occurrences, report->occurrences);
      BuildCount& count = build_counts[report->build];
      count.build = report->build;
      count.occurrences = saturatingAdd(count.occurrences, report->occurrences);
      ++count.reports;
      if (report->frames.size() > cluster.frames.size()) cluster.frames = report->frames;
      if (cluster.first_seen.empty() || report->timestamp < cluster.first_seen) {
        cluster.first_seen = report->timestamp;
      }
      if (report->timestamp > cluster.last_seen) cluster.last_seen = report->timestamp;
    }
    for (auto& [build, count] : build_counts) {
      cluster.builds.push_back(std::move(count));
    }
    std::sort(cluster.builds.begin(), cluster.builds.end(), [](const auto& left, const auto& right) {
      if (left.occurrences != right.occurrences) return left.occurrences > right.occurrences;
      return left.build < right.build;
    });
    result.push_back(std::move(cluster));
  }
  std::sort(result.begin(), result.end(), [](const Cluster& left, const Cluster& right) {
    if (left.occurrences != right.occurrences) return left.occurrences > right.occurrences;
    if (left.last_seen != right.last_seen) return left.last_seen > right.last_seen;
    return left.id < right.id;
  });
  return result;
}

LabStats CrashStore::stats() const {
  LabStats stats;
  stats.reports = reports_.size();
  std::set<std::string> builds;
  for (const CrashReport& report : reports_) {
    stats.crashes = saturatingAdd(stats.crashes, report.occurrences);
    builds.insert(report.build);
  }
  stats.clusters = clusters().size();
  stats.builds = builds.size();
  return stats;
}

std::vector<std::string> CrashStore::builds() const {
  std::set<std::string> values;
  for (const CrashReport& report : reports_) values.insert(report.build);
  return {values.begin(), values.end()};
}

std::vector<std::string> CrashStore::errorTypes() const {
  std::set<std::string> values;
  for (const CrashReport& report : reports_) values.insert(report.error_type);
  return {values.begin(), values.end()};
}

std::optional<Cluster> CrashStore::clusterById(const std::string& id) const {
  for (Cluster cluster : clusters()) {
    if (cluster.id == id) return cluster;
  }
  return std::nullopt;
}

OperationResult CrashStore::splitCluster(
    const std::string& cluster_id,
    const std::vector<std::string>& report_ids,
    const std::string& label) {
  if (report_ids.empty()) {
    return OperationResult::failure("select at least one report to split");
  }
  const auto cluster = clusterById(cluster_id);
  if (!cluster) return OperationResult::failure("cluster not found: " + cluster_id);

  std::set<std::string> members;
  for (const CrashReport& report : cluster->reports) members.insert(report.id);
  std::set<std::string> selected;
  for (const std::string& id : report_ids) {
    if (!members.contains(id)) {
      return OperationResult::failure("report does not belong to cluster: " + id);
    }
    if (!selected.insert(id).second) {
      return OperationResult::failure("duplicate report in split request: " + id);
    }
  }

  std::string manual_id;
  do {
    manual_id = "manual-" + randomHex(6);
  } while (clusterById(manual_id));
  std::string manual_label = trim(label);
  if (manual_label.empty()) {
    manual_label = "人工拆分 · " + shortSignature(cluster->signature);
  }
  if (manual_label.size() > 80) manual_label.resize(80);

  std::size_t moved = 0;
  for (CrashReport& report : reports_) {
    if (!selected.contains(report.id)) continue;
    report.manual_group = manual_id;
    report.manual_label = manual_label;
    ++moved;
  }
  dirty_ = true;
  save();
  return OperationResult::success(
      Json::Object{{"clusterId", manual_id},
                   {"label", manual_label},
                   {"moved", static_cast<std::uint64_t>(moved)}});
}

OperationResult CrashStore::restoreCluster(const std::string& cluster_id) {
  const auto cluster = clusterById(cluster_id);
  if (!cluster) return OperationResult::failure("cluster not found: " + cluster_id);
  if (!cluster->manual) {
    return OperationResult::failure("only manually split clusters can be restored");
  }
  std::size_t restored = 0;
  for (CrashReport& report : reports_) {
    if (report.manual_group != cluster_id) continue;
    report.manual_group.clear();
    report.manual_label.clear();
    ++restored;
  }
  dirty_ = true;
  save();
  return OperationResult::success(
      Json::Object{{"restored", static_cast<std::uint64_t>(restored)}});
}

Json CrashStore::reportJson(const CrashReport& report, bool include_frames) const {
  Json::Array frames;
  if (include_frames) {
    for (const StackFrame& frame : report.frames) {
      frames.push_back(Json::Object{
          {"display", frame.display},
          {"normalized", frame.normalized},
          {"function", frame.function},
          {"file", frame.file},
          {"line", frame.line},
      });
    }
  }
  Json result = Json::Object{
      {"id", report.id},
      {"build", report.build},
      {"errorType", report.error_type},
      {"inputSummary", report.input_summary},
      {"inputPreview", report.input_preview},
      {"inputSize", report.input_size},
      {"occurrences", report.occurrences},
      {"timestamp", report.timestamp},
      {"signature", report.signature},
      {"shortSignature", shortSignature(report.signature)},
      {"manualGroup", report.manual_group},
      {"manualLabel", report.manual_label},
  };
  if (include_frames) {
    result["frames"] = std::move(frames);
    result["topFrame"] = report.frames.empty() ? "unknown" : report.frames.front().function;
  }
  return result;
}

Json CrashStore::clusterJson(const Cluster& cluster) const {
  Json::Array frames;
  for (const StackFrame& frame : cluster.frames) {
    frames.push_back(Json::Object{
        {"display", frame.display},
        {"normalized", frame.normalized},
        {"function", frame.function},
        {"file", frame.file},
        {"line", frame.line},
    });
  }
  Json::Array builds;
  for (const BuildCount& build : cluster.builds) {
    builds.push_back(Json::Object{
        {"build", build.build},
        {"occurrences", build.occurrences},
        {"reports", build.reports},
    });
  }
  Json::Array reports;
  for (const CrashReport& report : cluster.reports) {
    reports.push_back(reportJson(report, false));
  }

  const CrashReport* representative = nullptr;
  for (const CrashReport& report : cluster.reports) {
    if (report.id == cluster.representative_report_id) {
      representative = &report;
      break;
    }
  }
  if (!representative && !cluster.reports.empty()) representative = &cluster.reports.front();

  return Json::Object{
      {"id", cluster.id},
      {"signature", cluster.signature},
      {"shortSignature", shortSignature(cluster.signature)},
      {"errorType", cluster.error_type},
      {"inputSummary", cluster.input_summary},
      {"manual", cluster.manual},
      {"label", cluster.label},
      {"frames", std::move(frames)},
      {"topFrame",
       cluster.frames.empty() ? "unknown"
                              : (cluster.frames.front().function.empty()
                                     ? cluster.frames.front().display
                                     : cluster.frames.front().function)},
      {"builds", std::move(builds)},
      {"reportCount", static_cast<std::uint64_t>(cluster.reports.size())},
      {"occurrences", cluster.occurrences},
      {"representativeReportId", cluster.representative_report_id},
      {"representativeInput", cluster.representative_input},
      {"representativeBuild",
       representative ? representative->build : std::string("unknown-build")},
      {"firstSeen", cluster.first_seen},
      {"lastSeen", cluster.last_seen},
      {"reports", std::move(reports)},
  };
}

Json CrashStore::overview() const {
  const std::vector<Cluster> grouped = clusters();
  const LabStats summary = stats();
  Json::Array cluster_array;
  cluster_array.reserve(grouped.size());
  for (const Cluster& cluster : grouped) {
    cluster_array.push_back(clusterJson(cluster));
  }
  Json::Array build_array;
  for (const std::string& build : builds()) build_array.push_back(build);
  Json::Array error_array;
  for (const std::string& error : errorTypes()) error_array.push_back(error);

  return Json::Object{
      {"generatedAt", nowIso()},
      {"stats",
       Json::Object{
           {"clusters", static_cast<std::uint64_t>(summary.clusters)},
           {"reports", static_cast<std::uint64_t>(summary.reports)},
           {"crashes", summary.crashes},
           {"builds", static_cast<std::uint64_t>(summary.builds)},
       }},
      {"builds", std::move(build_array)},
      {"errorTypes", std::move(error_array)},
      {"clusters", std::move(cluster_array)},
  };
}

Json CrashStore::reportsJson() const {
  Json::Array values;
  values.reserve(reports_.size());
  for (const CrashReport& report : reports_) values.push_back(reportJson(report, true));
  return Json::Object{{"reports", std::move(values)}};
}

}  // namespace crashlab

