#include "checkpoint.hpp"

#include <chrono>
#include <ctime>
#include <filesystem>
#include <fstream>
#include <sstream>
#include <stdexcept>

namespace covbudget {

namespace fs = std::filesystem;

namespace {

JsonValue::Object stats_to_json(const FuzzerStats& stats) {
    JsonValue::Object object;
    object.emplace("executions", stats.executions);
    object.emplace("corpus_entries", stats.corpus_entries);
    object.emplace("corpus_bytes", stats.corpus_bytes);
    object.emplace("feature_edges", stats.feature_edges);
    object.emplace("coverage_edges", stats.coverage_edges);
    object.emplace("rss_mb", stats.rss_mb);
    object.emplace("exec_per_sec", stats.exec_per_sec);
    object.emplace("new_units_added", stats.new_units_added);
    object.emplace("peak_rss_mb", stats.peak_rss_mb);
    return object;
}

FuzzerStats stats_from_json(const JsonValue& value) {
    FuzzerStats stats;
    auto load = [&](const char* key, std::uint64_t& target) {
        if (const JsonValue* found = value.find(key)) {
            if (found->is_number()) target = found->as_integer();
        }
    };
    load("executions", stats.executions);
    load("corpus_entries", stats.corpus_entries);
    load("corpus_bytes", stats.corpus_bytes);
    load("feature_edges", stats.feature_edges);
    load("coverage_edges", stats.coverage_edges);
    load("rss_mb", stats.rss_mb);
    load("exec_per_sec", stats.exec_per_sec);
    load("new_units_added", stats.new_units_added);
    load("peak_rss_mb", stats.peak_rss_mb);
    return stats;
}

JsonValue::Array artifacts_to_json(
    const std::vector<ArtifactRecord>& artifacts) {
    JsonValue::Array array;
    for (const ArtifactRecord& artifact : artifacts) {
        JsonValue::Object object;
        object.emplace("path", artifact.path);
        object.emplace("kind", artifact.kind);
        array.emplace_back(std::move(object));
    }
    return array;
}

std::vector<ArtifactRecord> artifacts_from_json(const JsonValue& value) {
    std::vector<ArtifactRecord> artifacts;
    if (!value.is_array()) return artifacts;
    for (const JsonValue& entry : value.as_array()) {
        ArtifactRecord record;
        if (const JsonValue* path = entry.find("path")) {
            if (path->is_string()) record.path = path->as_string();
        }
        if (const JsonValue* kind = entry.find("kind")) {
            if (kind->is_string()) record.kind = kind->as_string();
        }
        artifacts.push_back(std::move(record));
    }
    return artifacts;
}

}  // namespace

std::string Checkpoint::to_json() const {
    JsonValue::Object root;
    root.emplace("schema_version", schema_version);
    root.emplace("fuzzer_binary", fuzzer_binary);
    root.emplace("corpus_dir", corpus_dir);
    root.emplace("artifacts_dir", artifacts_dir);
    root.emplace("completed_rounds",
                 static_cast<std::int64_t>(completed_rounds));
    root.emplace("total_executions",
                 static_cast<std::int64_t>(total_executions));
    root.emplace("total_new_units",
                 static_cast<std::int64_t>(total_new_units));
    root.emplace("total_artifacts",
                 static_cast<std::int64_t>(total_artifacts));
    root.emplace("updated_unix_sec", updated_unix_sec);

    JsonValue::Array round_array;
    for (const RoundRecord& record : rounds) {
        JsonValue::Object object;
        object.emplace("round", static_cast<std::int64_t>(record.round));
        object.emplace("stop_reason", record.stop_reason);
        object.emplace("started_unix_sec", record.started_unix_sec);
        object.emplace("ended_unix_sec", record.ended_unix_sec);
        object.emplace("wall_time_sec",
                       static_cast<std::int64_t>(record.wall_time_sec));
        object.emplace("exit_code", record.exit_code);
        object.emplace("stats", JsonValue(stats_to_json(record.stats)));
        object.emplace("artifacts", artifacts_to_json(record.artifacts));
        round_array.emplace_back(std::move(object));
    }
    root.emplace("rounds", JsonValue(std::move(round_array)));
    return JsonValue(std::move(root)).dump(2);
}

Checkpoint Checkpoint::from_json(const std::string& text) {
    JsonValue root = json_parse(text);
    if (!root.is_object()) {
        throw std::invalid_argument("checkpoint root must be an object");
    }
    Checkpoint checkpoint;
    auto read_string = [&](const char* key, std::string& target) {
        if (const JsonValue* value = root.find(key)) {
            if (value->is_string()) target = value->as_string();
        }
    };
    auto read_u64 = [&](const char* key, std::uint64_t& target) {
        if (const JsonValue* value = root.find(key)) {
            if (value->is_number())
                target = static_cast<std::uint64_t>(value->as_integer());
        }
    };
    read_string("schema_version", checkpoint.schema_version);
    read_string("fuzzer_binary", checkpoint.fuzzer_binary);
    read_string("corpus_dir", checkpoint.corpus_dir);
    read_string("artifacts_dir", checkpoint.artifacts_dir);
    read_u64("completed_rounds", checkpoint.completed_rounds);
    read_u64("total_executions", checkpoint.total_executions);
    read_u64("total_new_units", checkpoint.total_new_units);
    read_u64("total_artifacts", checkpoint.total_artifacts);
    if (const JsonValue* updated = root.find("updated_unix_sec")) {
        if (updated->is_number())
            checkpoint.updated_unix_sec = updated->as_integer();
    }

    if (const JsonValue* round_value = root.find("rounds")) {
        if (round_value->is_array()) {
            for (const JsonValue& entry : round_value->as_array()) {
                RoundRecord record;
                if (const JsonValue* round = entry.find("round")) {
                    if (round->is_number())
                        record.round =
                            static_cast<std::uint64_t>(round->as_integer());
                }
                if (const JsonValue* reason = entry.find("stop_reason")) {
                    if (reason->is_string())
                        record.stop_reason = reason->as_string();
                }
                if (const JsonValue* started = entry.find("started_unix_sec"))
                    record.started_unix_sec = started->as_integer();
                if (const JsonValue* ended = entry.find("ended_unix_sec"))
                    record.ended_unix_sec = ended->as_integer();
                if (const JsonValue* wall = entry.find("wall_time_sec"))
                    record.wall_time_sec =
                        static_cast<std::uint64_t>(wall->as_integer());
                if (const JsonValue* code = entry.find("exit_code"))
                    record.exit_code =
                        static_cast<int>(code->as_integer());
                if (const JsonValue* stats = entry.find("stats"))
                    record.stats = stats_from_json(*stats);
                if (const JsonValue* artifacts = entry.find("artifacts"))
                    record.artifacts = artifacts_from_json(*artifacts);
                checkpoint.rounds.push_back(std::move(record));
            }
        }
    }
    return checkpoint;
}

void checkpoint_write_atomic(const std::string& path,
                             const Checkpoint& checkpoint) {
    fs::path target(path);
    fs::create_directories(target.parent_path().empty()
                               ? fs::path(".")
                               : target.parent_path());

    fs::path temporary = target;
    temporary += ".tmp";
    {
        std::ofstream stream(temporary,
                             std::ios::out | std::ios::trunc |
                                 std::ios::binary);
        if (!stream) {
            throw std::runtime_error("cannot open checkpoint temp file: " +
                                     temporary.string());
        }
        std::string payload = checkpoint.to_json();
        stream.write(payload.data(),
                     static_cast<std::streamsize>(payload.size()));
        stream.flush();
        if (!stream) {
            throw std::runtime_error("failed while writing checkpoint: " +
                                     temporary.string());
        }
    }
    std::error_code error;
    fs::rename(temporary, target, error);
    if (error) {
        throw std::runtime_error("failed to commit checkpoint " + path +
                                 ": " + error.message());
    }
}

Checkpoint checkpoint_read(const std::string& path) {
    std::ifstream stream(path, std::ios::in | std::ios::binary);
    if (!stream) {
        throw std::runtime_error("cannot open checkpoint: " + path);
    }
    std::ostringstream buffer;
    buffer << stream.rdbuf();
    return Checkpoint::from_json(buffer.str());
}

bool checkpoint_exists(const std::string& path) {
    std::error_code error;
    return fs::exists(path, error) && !error;
}

}  // namespace covbudget
