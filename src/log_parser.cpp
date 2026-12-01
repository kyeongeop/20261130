#include "log_parser.hpp"

#include <charconv>
#include <string_view>
#include <vector>

namespace covbudget {

namespace {

std::vector<std::string_view> split_tokens(std::string_view line) {
    std::vector<std::string_view> tokens;
    std::size_t start = 0;
    while (start < line.size()) {
        while (start < line.size() &&
               (line[start] == ' ' || line[start] == '\t')) {
            ++start;
        }
        std::size_t end = start;
        while (end < line.size() && line[end] != ' ' &&
               line[end] != '\t') {
            ++end;
        }
        if (end > start) tokens.push_back(line.substr(start, end - start));
        start = end;
    }
    return tokens;
}

std::uint64_t parse_u64(std::string_view text) {
    while (!text.empty() && (text.front() == ' ' || text.front() == '\t')) {
        text.remove_prefix(1);
    }
    std::uint64_t value = 0;
    std::from_chars(text.data(), text.data() + text.size(), value);
    return value;
}

// Parse "5/120b" -> (5, 120). Returns false if the shape does not match.
bool parse_corpus_pair(std::string_view token, std::uint64_t& entries,
                       std::uint64_t& bytes) {
    std::size_t slash = token.find('/');
    if (slash == std::string_view::npos) return false;
    entries = parse_u64(token.substr(0, slash));
    std::string_view tail = token.substr(slash + 1);
    if (!tail.empty() && tail.back() == 'b') tail.remove_suffix(1);
    bytes = parse_u64(tail);
    return true;
}

std::uint64_t parse_mb_token(std::string_view token) {
    if (token.size() >= 2 && token.substr(token.size() - 2) == "Mb") {
        return parse_u64(token.substr(0, token.size() - 2));
    }
    return parse_u64(token);
}

}  // namespace

bool FuzzerLogParser::feed_line(std::string_view raw_line) {
    std::string_view line = raw_line;
    while (!line.empty() &&
           (line.back() == '\n' || line.back() == '\r')) {
        line.remove_suffix(1);
    }
    if (line.empty()) return false;

    if (line.starts_with("stat::")) {
        parse_final_stat(line);
        return true;
    }
    // Progress lines always begin with '#' followed by the execution count.
    if (line.front() == '#' && line.size() > 1 &&
        line[1] >= '0' && line[1] <= '9') {
        parse_progress_line(line);
        return true;
    }
    return false;
}

void FuzzerLogParser::parse_progress_line(std::string_view line) {
    std::vector<std::string_view> tokens = split_tokens(line);
    if (tokens.empty()) return;

    stats_.executions = parse_u64(tokens.front().substr(1));

    for (std::size_t i = 1; i < tokens.size(); ++i) {
        std::string_view token = tokens[i];
        auto next_value = [&](std::size_t index) -> std::string_view {
            return index + 1 < tokens.size() ? tokens[index + 1]
                                             : std::string_view{};
        };
        if (token == "cov:") {
            std::string_view value = next_value(i);
            if (auto dash = value.find('-'); dash != std::string_view::npos) {
                value = value.substr(0, dash);
            }
            stats_.coverage_edges = parse_u64(value);
        } else if (token == "ft:") {
            std::string_view value = next_value(i);
            if (auto dash = value.find('-'); dash != std::string_view::npos) {
                value = value.substr(0, dash);
            }
            stats_.feature_edges = parse_u64(value);
        } else if (token == "corp:") {
            parse_corpus_pair(next_value(i), stats_.corpus_entries,
                              stats_.corpus_bytes);
        } else if (token == "exec/s:") {
            stats_.exec_per_sec = parse_u64(next_value(i));
        } else if (token == "rss:") {
            stats_.rss_mb = parse_mb_token(next_value(i));
        }
    }
}

void FuzzerLogParser::parse_final_stat(std::string_view line) {
    std::size_t colon = line.find("::");
    if (colon == std::string_view::npos) return;
    // Skip past the "::" to the key/value separator colon.
    colon = line.find(':', colon + 2);
    if (colon == std::string_view::npos) return;
    std::string_view key = line.substr(0, colon);
    std::string_view value = line.substr(colon + 1);
    while (!value.empty() && value.front() == ' ') value.remove_prefix(1);

    if (key == "stat::number_of_executed_units") {
        stats_.executions = parse_u64(value);
    } else if (key == "stat::new_units_added") {
        stats_.new_units_added = parse_u64(value);
    } else if (key == "stat::peak_rss_mb") {
        stats_.peak_rss_mb = parse_u64(value);
        stats_.rss_mb = std::max(stats_.rss_mb, stats_.peak_rss_mb);
    } else if (key == "stat::average_exec_per_sec") {
        stats_.exec_per_sec = parse_u64(value);
    }
}

std::string classify_artifact_name(std::string_view file_name) {
    if (file_name.starts_with("crash-")) return "crash";
    if (file_name.starts_with("oom-")) return "oom";
    if (file_name.starts_with("timeout-")) return "timeout";
    if (file_name.starts_with("leak-")) return "leak";
    return {};
}

}  // namespace covbudget
