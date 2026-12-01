#include "crashlab/crash_store.hpp"
#include "crashlab/json.hpp"
#include "crashlab/signature.hpp"

#include <algorithm>
#include <filesystem>
#include <iostream>
#include <random>
#include <string>
#include <vector>

namespace {

int failures = 0;

void check(bool condition, const std::string& message) {
  if (condition) return;
  std::cerr << "FAIL: " << message << '\n';
  ++failures;
}

std::string temporaryDirectory() {
  std::random_device device;
  const auto path = std::filesystem::temp_directory_path() /
                    ("crashlab-tests-" + std::to_string(device()));
  std::filesystem::create_directories(path);
  return path.string();
}

crashlab::Json sampleReport(const std::string& id, const std::string& build,
                            const std::string& address,
                            const std::string& error = "heap-buffer-overflow") {
  return crashlab::Json::Object{
      {"id", id},
      {"build", build},
      {"errorType", error},
      {"inputSummary", "POST /api/items [36B]"},
      {"input", "POST /api/items\nid=42"},
      {"occurrences", 2},
      {"timestamp", "2026-11-30T10:00:00Z"},
      {"stackFrames",
       crashlab::Json::Array{
           "#0 0x" + address + " in parser::header(char const*, unsigned long) /work/" +
               build + "/src/parser.cpp:84:9",
           "#1 0x" + address + " in router::dispatch(Request const&) /work/" + build +
               "/src/router.cpp:211:5",
       }},
  };
}

void testFrameNormalization() {
  const auto first = crashlab::canonicalizeFrame(
      "#0 0x55d34a0011 in parse_header(char const*, unsigned long) "
      "/home/a/project/src/parser.cpp:84:17");
  const auto second = crashlab::canonicalizeFrame(
      "#0 0x7ff1002222 in parse_header(char const*, unsigned long) "
      "/tmp/b/project/src/parser.cpp:84:2");
  check(first.normalized == second.normalized, "addresses and roots do not alter frames");
  check(first.function == "parse_header", "function arguments are stripped");
  check(first.file == "parser.cpp", "file is reduced to basename");
  check(first.normalized == "parse_header@parser.cpp:84", "frame fingerprint is canonical");
}

void testSignatureDimensions() {
  const auto frames = std::vector<crashlab::StackFrame>{
      crashlab::canonicalizeFrame("#0 0x10 in alpha /src/a.cpp:10:1"),
      crashlab::canonicalizeFrame("#1 0x20 in beta /src/b.cpp:20:1"),
  };
  const std::string baseline =
      crashlab::computeSignature("AddressSanitizer: heap-buffer-overflow", frames,
                                 "GET /items [64B]");
  check(baseline.size() == 16, "signature is a stable 16 digit hash");
  check(baseline == crashlab::computeSignature("heap-buffer-overflow", frames,
                                               "GET   /items [64B]"),
        "equivalent error and summary formats share a signature");
  check(baseline != crashlab::computeSignature("use-after-free", frames,
                                               "GET /items [64B]"),
        "error type contributes to the signature");
  check(baseline != crashlab::computeSignature("heap-buffer-overflow", frames,
                                               "POST /items [64B]"),
        "input summary contributes to the signature");
  auto changed = frames;
  changed[0] = crashlab::canonicalizeFrame("#0 0x10 in gamma /src/a.cpp:10:1");
  check(baseline != crashlab::computeSignature("heap-buffer-overflow", changed,
                                               "GET /items [64B]"),
        "stack frame contributes to the signature");
  check(crashlab::normalizeInputSummary("  中文\t摘要\n") == "中文 摘要",
        "UTF-8 summaries survive whitespace normalization");
}

void testClusteringAndSplit() {
  const std::string directory = temporaryDirectory();
  const std::string state = directory + "/state.json";
  crashlab::CrashStore store(state);
  crashlab::Json reports = crashlab::Json::Array{
      sampleReport("r1", "asan-1842", "1111"),
      sampleReport("r2", "asan-1847", "2222"),
      sampleReport("r3", "asan-1851", "3333"),
      sampleReport("r4", "ubsan-1851", "4444"),
  };
  auto inserted = store.ingestMany(reports);
  check(inserted.ok, "sample reports ingest");
  check(store.stats().clusters == 1, "equivalent reports form one cluster");
  check(store.stats().crashes == 8, "occurrences are summed");
  check(store.stats().builds == 4, "affected builds are counted");

  auto clusters = store.clusters();
  check(clusters.size() == 1 && clusters[0].reports.size() == 4,
        "cluster stores all member reports");
  check(clusters[0].builds.size() == 4, "cluster exposes affected builds");
  check(!clusters[0].representative_input.empty(), "cluster exposes representative input");

  const std::string original_id = clusters[0].id;
  auto split = store.splitCluster(original_id, {"r2", "r3"}, "Header parser / variant B");
  check(split.ok, "manual split succeeds");
  clusters = store.clusters();
  check(clusters.size() == 2, "manual split creates a second cluster");
  check(clusters[0].reports.size() + clusters[1].reports.size() == 4,
        "split preserves all reports");
  const auto manual = std::find_if(clusters.begin(), clusters.end(),
                                   [](const auto& cluster) { return cluster.manual; });
  check(manual != clusters.end() && manual->reports.size() == 2,
        "manual cluster contains selected reports");
  if (manual != clusters.end()) {
    const std::string manual_id = manual->id;
    crashlab::CrashStore persisted(state);
    persisted.loadOrSeed();
    const auto persisted_clusters = persisted.clusters();
    const auto persisted_manual = std::find_if(
        persisted_clusters.begin(), persisted_clusters.end(),
        [](const auto& cluster) { return cluster.manual; });
    check(persisted_manual != persisted_clusters.end() &&
              persisted_manual->reports.size() == 2,
          "manual split survives a state reload");
    check(persisted.restoreCluster(manual_id).ok, "manual cluster can be restored");
    check(persisted.stats().clusters == 1, "restore rejoins the automatic cluster");
  }

  crashlab::CrashStore reloaded(state);
  reloaded.loadOrSeed();
  check(reloaded.stats().reports == 4, "state persists across reloads");
  check(reloaded.stats().clusters == 1, "restored grouping persists");
  std::filesystem::remove_all(directory);
}

void testRawAsanIngestion() {
  const std::string directory = temporaryDirectory();
  crashlab::CrashStore store(directory + "/raw-state.json");
  const std::string raw =
      "==12==ERROR: AddressSanitizer: heap-buffer-overflow on address 0x602000000014\n"
      "    #0 0x55d34a99aa in http::parse_header(char const*, unsigned long) "
      "/work/asan-1900/src/http/parser.cpp:84:17\n"
      "    #1 0x55d34a9f31 in http::handle_request(http::Request const&) "
      "/work/asan-1900/src/http/server.cpp:211:5\n"
      "SUMMARY: AddressSanitizer: heap-buffer-overflow /work/asan-1900/src/http/parser.cpp:84";
  auto inserted = store.ingest(crashlab::Json::Object{
      {"id", "raw-1"},
      {"build", "asan-1900"},
      {"rawReport", raw},
      {"inputSummary", "POST /api/items [31B]"},
  });
  check(inserted.ok, "raw ASan report ingests");
  const auto clusters = store.clusters();
  check(clusters.size() == 1, "raw report creates a cluster");
  if (!clusters.empty()) {
    check(clusters[0].error_type == "heap-buffer-overflow",
          "raw ASan error type is parsed");
    check(clusters[0].frames.size() == 2, "raw ASan stack frames are parsed");
    check(clusters[0].frames[0].function == "http::parse_header",
          "raw ASan frame function is canonical");
  }
  std::filesystem::remove_all(directory);
}

void testJsonRoundTrip() {
  const std::string source =
      R"({"text":"line\nquote\"中文","number":42,"ok":true,"items":[1,null]})";
  const auto value = crashlab::Json::parse(source);
  check(value["text"].asString() == "line\nquote\"中文", "JSON strings decode");
  check(value["number"].asInt() == 42, "JSON numbers decode");
  const auto reparsed = crashlab::Json::parse(value.dump());
  check(reparsed["items"].asArray().size() == 2, "JSON round trip preserves arrays");
}

}  // namespace

int main() {
  testFrameNormalization();
  testSignatureDimensions();
  testClusteringAndSplit();
  testRawAsanIngestion();
  testJsonRoundTrip();
  if (failures != 0) {
    std::cerr << failures << " test(s) failed\n";
    return 1;
  }
  std::cout << "all crashlab tests passed\n";
  return 0;
}
