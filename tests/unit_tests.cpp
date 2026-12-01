#include <cassert>
#include <cstdio>
#include <filesystem>
#include <fstream>
#include <iostream>
#include <string>

#include "budget.hpp"
#include "checkpoint.hpp"
#include "config.hpp"
#include "json.hpp"
#include "log_parser.hpp"

namespace {

int g_failures = 0;

#define CHECK(condition)                                                  \
    do {                                                                  \
        if (!(condition)) {                                               \
            std::cerr << "CHECK failed: " #condition " at " << __FILE__   \
                      << ':' << __LINE__ << '\n';                         \
            ++g_failures;                                                 \
        }                                                                 \
    } while (0)

void test_json_round_trip() {
    std::string text =
        R"({"budget":{"max_total_time_sec":10,"rss_limit_mb":512},)"
        R"("tags":["a","b"],"nested":{"x":-7},"pi":3.5,"ok":true})";
    covbudget::JsonValue value = covbudget::json_parse(text);
    CHECK(value.is_object());
    CHECK(value.find("budget")->find("max_total_time_sec")->as_integer() ==
          10);
    CHECK(value.find("budget")->find("rss_limit_mb")->as_integer() == 512);
    CHECK(value.find("tags")->as_array().size() == 2);
    CHECK(value.find("nested")->find("x")->as_integer() == -7);
    CHECK(value.find("pi")->as_double() == 3.5);
    CHECK(value.find("ok")->as_bool() == true);
    CHECK(!value.contains("missing"));

    covbudget::JsonValue reparsed =
        covbudget::json_parse(value.dump(2));
    CHECK(reparsed.find("tags")->as_array().at(1).as_string() == "b");

    bool threw = false;
    try {
        covbudget::json_parse("{\"bad\":}");
    } catch (const covbudget::JsonParseError&) {
        threw = true;
    }
    CHECK(threw);
}

void test_config_loading() {
    std::string text =
        R"({"fuzzer_binary":"./build/fuzz/state_machine",)"
        R"("corpus_dir":"work/corpus","budget":{)"
        R"("max_total_time_sec":5,"max_executions":100000,)"
        R"("coverage_stall_sec":2,"rss_limit_mb":256}})";
    covbudget::LabConfig config =
        covbudget::LabConfig::load(text, "/tmp/lab");
    CHECK(config.fuzzer_binary == "/tmp/lab/build/fuzz/state_machine");
    CHECK(config.corpus_dir == "/tmp/lab/work/corpus");
    CHECK(*config.budget.max_total_time_sec == 5);
    CHECK(*config.budget.max_executions == 100000);
    CHECK(*config.budget.coverage_stall_sec == 2);
    CHECK(*config.budget.rss_limit_mb == 256);

    bool threw = false;
    try {
        covbudget::LabConfig::load(
            R"({"fuzzer_binary":"./x","budget":{}})", "/tmp/lab");
    } catch (const std::invalid_argument&) {
        threw = true;
    }
    CHECK(threw);
}

void test_checkpoint_round_trip() {
    namespace fs = std::filesystem;
    fs::path directory =
        fs::temp_directory_path() / "covbudget_cp_test";
    fs::create_directories(directory);
    fs::path path = directory / "checkpoint.json";

    covbudget::Checkpoint checkpoint;
    checkpoint.completed_rounds = 2;
    checkpoint.total_executions = 98765;
    covbudget::RoundRecord record;
    record.round = 2;
    record.stop_reason =
        covbudget::to_string(covbudget::StopReason::CoverageStall);
    record.stats.executions = 4321;
    record.stats.corpus_entries = 12;
    record.artifacts.push_back({"/tmp/a/crash-abc", "crash"});
    checkpoint.rounds.push_back(record);

    covbudget::checkpoint_write_atomic(path.string(), checkpoint);
    CHECK(covbudget::checkpoint_exists(path.string()));
    CHECK(!fs::exists(fs::path(path.string() + ".tmp")));

    covbudget::Checkpoint loaded =
        covbudget::checkpoint_read(path.string());
    CHECK(loaded.completed_rounds == 2);
    CHECK(loaded.total_executions == 98765);
    CHECK(loaded.rounds.size() == 1);
    CHECK(loaded.rounds.front().stop_reason == "coverage_stall");
    CHECK(loaded.rounds.front().stats.executions == 4321);
    CHECK(loaded.rounds.front().artifacts.front().kind == "crash");

    covbudget::StopReason reason =
        covbudget::stop_reason_from_string("memory_budget");
    CHECK(reason == covbudget::StopReason::MemoryBudget);
}

void test_log_parser() {
    covbudget::FuzzerLogParser parser;
    parser.feed_line(
        "#12345\tNEW    cov: 7 ft: 30 corp: 5/120b lim: 12 "
        "exec/s: 1000 rss: 64Mb L: 9/9 MS: 1 InsertByte-\n");
    const covbudget::FuzzerStats& stats = parser.stats();
    CHECK(stats.executions == 12345);
    CHECK(stats.coverage_edges == 7);
    CHECK(stats.feature_edges == 30);
    CHECK(stats.corpus_entries == 5);
    CHECK(stats.corpus_bytes == 120);
    CHECK(stats.exec_per_sec == 1000);
    CHECK(stats.rss_mb == 64);

    parser.feed_line("stat::number_of_executed_units: 55555\n");
    parser.feed_line("stat::peak_rss_mb: 202\n");
    parser.feed_line("stat::new_units_added: 11\n");
    CHECK(parser.stats().executions == 55555);
    CHECK(parser.stats().peak_rss_mb == 202);
    CHECK(parser.stats().new_units_added == 11);

    CHECK(covbudget::classify_artifact_name(
              "crash-afafc285") == "crash");
    CHECK(covbudget::classify_artifact_name("oom-deadbeef") == "oom");
    CHECK(covbudget::classify_artifact_name("timeout-1234") == "timeout");
    CHECK(covbudget::classify_artifact_name("regular-file").empty());
}

}  // namespace

int main() {
    test_json_round_trip();
    test_config_loading();
    test_checkpoint_round_trip();
    test_log_parser();

    if (g_failures == 0) {
        std::cout << "all unit tests passed\n";
        return 0;
    }
    std::cerr << g_failures << " unit test failure(s)\n";
    return 1;
}
