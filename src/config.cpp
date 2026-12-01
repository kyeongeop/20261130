#include "config.hpp"

#include <filesystem>
#include <stdexcept>

#include "json.hpp"

namespace covbudget {

namespace fs = std::filesystem;

namespace {

std::optional<std::uint64_t> read_optional_u64(const JsonValue& object,
                                                const char* key) {
    const JsonValue* value = object.find(key);
    if (value == nullptr || value->is_null()) return std::nullopt;
    if (!value->is_number()) {
        throw std::invalid_argument(std::string("field '") + key +
                                    "' must be a number");
    }
    std::int64_t parsed = value->as_integer();
    if (parsed < 0) {
        throw std::invalid_argument(std::string("field '") + key +
                                    "' must be non-negative");
    }
    return static_cast<std::uint64_t>(parsed);
}

std::string resolve_path(const std::string& path, const std::string& base) {
    if (path.empty()) return path;
    fs::path resolved(path);
    if (resolved.is_absolute()) return fs::weakly_canonical(resolved).string();
    return fs::weakly_canonical(fs::path(base) / resolved).string();
}

}  // namespace

LabConfig LabConfig::load(const std::string& json_text,
                          const std::string& base_dir) {
    JsonValue root = json_parse(json_text);
    if (!root.is_object()) {
        throw std::invalid_argument("config root must be a JSON object");
    }

    LabConfig config;
    const JsonValue* binary = root.find("fuzzer_binary");
    if (binary == nullptr || !binary->is_string()) {
        throw std::invalid_argument(
            "config requires string field 'fuzzer_binary'");
    }
    config.fuzzer_binary = binary->as_string();

    auto read_path = [&](const char* key, std::string& target) {
        const JsonValue* value = root.find(key);
        if (value != nullptr && value->is_string()) {
            target = value->as_string();
        }
    };
    read_path("corpus_dir", config.corpus_dir);
    read_path("artifacts_dir", config.artifacts_dir);
    read_path("checkpoint_dir", config.checkpoint_dir);
    read_path("seed_corpus_dir", config.seed_corpus_dir);

    config.fuzzer_binary =
        resolve_path(config.fuzzer_binary, base_dir);
    config.corpus_dir = resolve_path(config.corpus_dir, base_dir);
    config.artifacts_dir = resolve_path(config.artifacts_dir, base_dir);
    config.checkpoint_dir =
        resolve_path(config.checkpoint_dir, base_dir);
    if (!config.seed_corpus_dir.empty()) {
        config.seed_corpus_dir =
            resolve_path(config.seed_corpus_dir, base_dir);
    }

    const JsonValue* budgets = root.find("budget");
    if (budgets != nullptr) {
        if (!budgets->is_object()) {
            throw std::invalid_argument("field 'budget' must be an object");
        }
        config.budget.max_total_time_sec =
            read_optional_u64(*budgets, "max_total_time_sec");
        config.budget.max_executions =
            read_optional_u64(*budgets, "max_executions");
        config.budget.rss_limit_mb =
            read_optional_u64(*budgets, "rss_limit_mb");
        config.budget.coverage_stall_sec =
            read_optional_u64(*budgets, "coverage_stall_sec");
        config.budget.input_timeout_sec =
            read_optional_u64(*budgets, "input_timeout_sec");
    }

    if (const JsonValue* extra = root.find("extra_fuzzer_args")) {
        if (!extra->is_array()) {
            throw std::invalid_argument(
                "field 'extra_fuzzer_args' must be an array");
        }
        for (const JsonValue& argument : extra->as_array()) {
            if (!argument.is_string()) {
                throw std::invalid_argument(
                    "extra_fuzzer_args entries must be strings");
            }
            config.extra_fuzzer_args.push_back(argument.as_string());
        }
    }

    config.validate();
    return config;
}

void LabConfig::validate() const {
    if (fuzzer_binary.empty()) {
        throw std::invalid_argument("fuzzer_binary must not be empty");
    }
    if (budget.empty()) {
        throw std::invalid_argument(
            "at least one budget limit must be configured per round");
    }
    if (budget.rss_limit_mb && *budget.rss_limit_mb < 16) {
        throw std::invalid_argument(
            "rss_limit_mb below 16 MiB cannot host the sanitizer runtime");
    }
    if (budget.coverage_stall_sec && *budget.coverage_stall_sec < 1) {
        throw std::invalid_argument("coverage_stall_sec must be >= 1");
    }
}

}  // namespace covbudget
