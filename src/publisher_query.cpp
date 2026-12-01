#include "fwaudit/publisher.hpp"

#include "fwaudit/error.hpp"
#include "image_internal.hpp"
#include "publisher_internal.hpp"
#include "report_internal.hpp"

#include <algorithm>
#include <cctype>
#include <cstdint>
#include <exception>
#include <filesystem>
#include <optional>
#include <string>
#include <system_error>
#include <vector>

namespace fwaudit {
namespace {

bool is_sha256(const std::string& value) {
    return value.size() == 64 &&
           std::all_of(value.begin(), value.end(), [](unsigned char c) {
               return std::isxdigit(c) != 0;
           });
}

bool has_write_permission(const std::filesystem::path& path) {
    const auto permissions = std::filesystem::status(path).permissions();
    const auto write_bits = std::filesystem::perms::owner_write |
                            std::filesystem::perms::group_write |
                            std::filesystem::perms::others_write;
    return (permissions & write_bits) != std::filesystem::perms::none;
}

std::string required_string(const Json& object, std::string_view field,
                            std::vector<std::string>& errors,
                            const std::filesystem::path& context) {
    const Json* value = object.find(field);
    if (value == nullptr || !value->is_string()) {
        errors.push_back(context.string() + ": missing string field '" +
                         std::string(field) + "'");
        return "";
    }
    return value->as_string();
}

std::uint64_t required_version(const Json& object, std::string_view field,
                               std::vector<std::string>& errors,
                               const std::filesystem::path& context) {
    const Json* value = object.find(field);
    if (value == nullptr || !value->is_integer() || value->as_integer() <= 0) {
        errors.push_back(context.string() + ": invalid version field");
        return 0;
    }
    return static_cast<std::uint64_t>(value->as_integer());
}

} // namespace

std::vector<ReportSummary> list_reports(const std::filesystem::path& store) {
    std::vector<ReportSummary> result;
    std::error_code error;
    if (!std::filesystem::exists(store, error)) {
        throw Error("report store does not exist: " + store.string());
    }
    for (const auto& report_entry : std::filesystem::directory_iterator(store)) {
        std::error_code type_error;
        if (!report_entry.is_directory(type_error) || type_error) {
            continue;
        }
        const std::string report_id = report_entry.path().filename().string();
        if (report_id.empty() || report_id.front() == '.') {
            continue;
        }
        for (const std::uint64_t version :
             detail::version_numbers(report_entry.path())) {
            const auto directory =
                report_entry.path() / detail::version_name(version);
            const Json publication = detail::load_publication(directory);
            ReportSummary summary;
            summary.report_id = report_id;
            summary.version = version;
            summary.conclusion =
                publication.find("conclusion") != nullptr &&
                        publication.at("conclusion").is_string()
                    ? publication.at("conclusion").as_string()
                    : "";
            summary.published_at =
                publication.find("published_at") != nullptr &&
                        publication.at("published_at").is_string()
                    ? publication.at("published_at").as_string()
                    : "";
            summary.directory = directory;
            result.push_back(std::move(summary));
        }
    }
    std::sort(result.begin(), result.end(),
              [](const ReportSummary& left, const ReportSummary& right) {
                  if (left.report_id != right.report_id)
                      return left.report_id < right.report_id;
                  return left.version < right.version;
              });
    return result;
}

std::filesystem::path resolve_report_version(
    const std::filesystem::path& store,
    const std::string& report_id,
    std::optional<std::uint64_t> version) {
    detail::validate_report_id(report_id);
    const auto report_directory = store / report_id;
    if (!std::filesystem::is_directory(report_directory)) {
        throw Error("report not found: " + report_id);
    }
    if (version) {
        const auto directory =
            report_directory / detail::version_name(*version);
        if (!std::filesystem::is_directory(directory)) {
            throw Error("report version not found: " + report_id + " " +
                        detail::version_name(*version));
        }
        return directory;
    }
    const auto versions = detail::version_numbers(report_directory);
    if (versions.empty()) {
        throw Error("report has no published versions: " + report_id);
    }
    return report_directory / detail::version_name(versions.back());
}

Json read_report(const std::filesystem::path& version_directory) {
    return detail::read_json_file(version_directory / "report.json");
}

bool verify_store(const std::filesystem::path& store,
                  std::vector<std::string>& errors) {
    errors.clear();
    std::error_code error;
    if (!std::filesystem::is_directory(store, error)) {
        errors.push_back("report store does not exist: " + store.string());
        return false;
    }

    std::filesystem::directory_iterator store_iterator(store, error);
    if (error) {
        errors.push_back("cannot list report store: " + error.message());
        return false;
    }
    const std::filesystem::directory_iterator store_end;
    for (; store_iterator != store_end; store_iterator.increment(error)) {
        const auto& report_entry = *store_iterator;
        std::error_code type_error;
        if (!report_entry.is_directory(type_error) || type_error) {
            continue;
        }
        const std::string report_id = report_entry.path().filename().string();
        if (report_id.empty() || report_id.front() == '.') {
            continue;
        }
        const auto versions = detail::version_numbers(report_entry.path());
        std::string previous_hash;
        for (std::size_t index = 0; index < versions.size(); ++index) {
            const std::uint64_t version = versions[index];
            const auto directory =
                report_entry.path() / detail::version_name(version);
            if (version != index + 1) {
                errors.push_back(directory.string() +
                                 ": version sequence has a gap");
            }
            try {
                for (const auto& protected_path :
                     {directory, directory / "report.json",
                      directory / "report.md",
                      directory / "publication.json"}) {
                    if (has_write_permission(protected_path)) {
                        errors.push_back(protected_path.string() +
                                         ": published artifact is writable");
                    }
                }
                const Json publication = detail::load_publication(directory);
                const std::uint64_t recorded_version = required_version(
                    publication, "version", errors, directory);
                const std::string recorded_report_id = required_string(
                    publication, "report_id", errors, directory);
                const std::string publication_schema = required_string(
                    publication, "schema", errors, directory);
                const std::string recorded_version_id = required_string(
                    publication, "version_id", errors, directory);
                if (recorded_version != version) {
                    errors.push_back(directory.string() +
                                     ": publication version mismatch");
                }
                if (recorded_report_id != report_id) {
                    errors.push_back(directory.string() +
                                     ": publication report id mismatch");
                }
                if (publication_schema != "fwaudit.publication/v1") {
                    errors.push_back(directory.string() +
                                     ": unsupported publication schema");
                }
                if (recorded_version_id != detail::version_name(version)) {
                    errors.push_back(directory.string() +
                                     ": publication version id mismatch");
                }
                if (publication.find("frozen") == nullptr ||
                    !publication.at("frozen").is_bool() ||
                    !publication.at("frozen").as_bool()) {
                    errors.push_back(directory.string() +
                                     ": publication is not marked frozen");
                }

                const std::string report_hash = required_string(
                    publication, "report_sha256", errors, directory);
                const std::string actual_report_hash =
                    detail::file_sha256(directory / "report.json");
                if (report_hash != actual_report_hash) {
                    errors.push_back(directory.string() +
                                     ": report SHA-256 mismatch");
                }
                const std::string markdown_hash = required_string(
                    publication, "markdown_sha256", errors, directory);
                if (markdown_hash !=
                    detail::file_sha256(directory / "report.md")) {
                    errors.push_back(directory.string() +
                                     ": markdown SHA-256 mismatch");
                }

                const Json report = read_report(directory);
                if (report.at("schema").as_string() != "fwaudit.report/v1" ||
                    report.at("status").as_string() != "published") {
                    errors.push_back(directory.string() +
                                     ": unsupported report schema or status");
                }
                if (report.find("frozen") == nullptr ||
                    !report.at("frozen").is_bool() ||
                    !report.at("frozen").as_bool()) {
                    errors.push_back(directory.string() +
                                     ": report is not marked frozen");
                }
                if (report.at("report_id").as_string() != report_id ||
                    static_cast<std::uint64_t>(report.at("version").as_integer()) !=
                        version) {
                    errors.push_back(directory.string() +
                                     ": report identity mismatch");
                }
                const std::string image_digest =
                    report.at("image").at("sha256").as_string();
                if (!is_sha256(image_digest)) {
                    errors.push_back(directory.string() +
                                     ": invalid image SHA-256");
                }
                const std::string digest = report.at("conclusion_sha256").as_string();
                if (!is_sha256(digest) ||
                    digest != conclusion_digest(report)) {
                    errors.push_back(directory.string() +
                                     ": conclusion digest mismatch");
                }
                if (publication.find("conclusion_sha256") == nullptr ||
                    publication.at("conclusion_sha256").as_string() != digest) {
                    errors.push_back(directory.string() +
                                     ": publication conclusion digest mismatch");
                }
                if (publication.find("conclusion") == nullptr ||
                    !publication.at("conclusion").is_string() ||
                    publication.at("conclusion").as_string() !=
                        report.at("conclusion").as_string()) {
                    errors.push_back(directory.string() +
                                     ": publication conclusion mismatch");
                }

                if (index == 0) {
                    if (publication.find("previous") != nullptr &&
                        !publication.at("previous").is_null()) {
                        errors.push_back(directory.string() +
                                         ": first version has a predecessor");
                    }
                } else if (publication.find("previous") == nullptr ||
                           !publication.at("previous").is_object() ||
                           publication.at("previous").at("version").as_integer() !=
                               static_cast<std::int64_t>(version - 1) ||
                           publication.at("previous").at("report_sha256")
                                   .as_string() != previous_hash) {
                    errors.push_back(directory.string() +
                                     ": predecessor hash mismatch");
                }
                if (index == 0) {
                    if (report.find("previous") == nullptr ||
                        !report.at("previous").is_null()) {
                        errors.push_back(directory.string() +
                                         ": first report has a predecessor");
                    }
                } else if (report.find("previous") == nullptr ||
                           !report.at("previous").is_object() ||
                           report.at("previous").at("version").as_integer() !=
                               static_cast<std::int64_t>(version - 1) ||
                           report.at("previous").at("report_sha256").as_string() !=
                               previous_hash) {
                    errors.push_back(directory.string() +
                                     ": report predecessor mismatch");
                }
                previous_hash = actual_report_hash;
            } catch (const std::exception& error) {
                errors.push_back(directory.string() + ": " + error.what());
            }
        }
    }
    if (error) {
        errors.push_back("cannot list report store: " + error.message());
    }
    return errors.empty();
}

} // namespace fwaudit
