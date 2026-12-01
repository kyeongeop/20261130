#pragma once

#include "fwaudit/report.hpp"

#include <cstdint>
#include <filesystem>
#include <optional>
#include <string>
#include <vector>

namespace fwaudit {

struct PublishRequest {
    std::filesystem::path image;
    std::filesystem::path store;
    std::optional<std::filesystem::path> audit_file;
    std::optional<std::string> report_id;
    std::optional<std::string> auditor;
    std::optional<std::string> conclusion;
    std::optional<std::string> rationale;
    std::optional<std::string> note;
};

struct Publication {
    std::string report_id;
    std::uint64_t version = 0;
    std::string version_id;
    std::filesystem::path directory;
    std::filesystem::path report_path;
    std::filesystem::path publication_path;
    std::string conclusion;
    std::string report_sha256;
};

struct ReportSummary {
    std::string report_id;
    std::uint64_t version = 0;
    std::string conclusion;
    std::string published_at;
    std::filesystem::path directory;
};

Publication publish_report(const PublishRequest& request);
std::vector<ReportSummary> list_reports(const std::filesystem::path& store);
std::filesystem::path resolve_report_version(
    const std::filesystem::path& store,
    const std::string& report_id,
    std::optional<std::uint64_t> version);
Json read_report(const std::filesystem::path& version_directory);
bool verify_store(const std::filesystem::path& store,
                  std::vector<std::string>& errors);

} // namespace fwaudit
