#include "fwaudit/publisher.hpp"

#include "fwaudit/error.hpp"
#include "fwaudit/sha256.hpp"
#include "image_internal.hpp"
#include "publisher_internal.hpp"
#include "report_internal.hpp"

#include <fcntl.h>
#include <sys/file.h>
#include <sys/stat.h>
#if defined(__linux__)
#include <sys/syscall.h>
#endif
#include <unistd.h>

#include <chrono>
#include <cstdint>
#include <cerrno>
#include <filesystem>
#include <optional>
#include <string>
#include <system_error>
#include <utility>

namespace fwaudit {
namespace {

class PublishLock {
public:
    explicit PublishLock(const std::filesystem::path& report_directory) {
        const std::string path =
            (report_directory / ".publish.lock").string();
        fd_ = ::open(path.c_str(), O_CREAT | O_RDWR | O_CLOEXEC, 0600);
        if (fd_ < 0) {
            throw Error("cannot open publication lock: " + path);
        }
        if (::flock(fd_, LOCK_EX) != 0) {
            ::close(fd_);
            fd_ = -1;
            throw Error("cannot acquire publication lock: " + path);
        }
    }

    PublishLock(const PublishLock&) = delete;
    PublishLock& operator=(const PublishLock&) = delete;

    ~PublishLock() {
        if (fd_ >= 0) {
            ::flock(fd_, LOCK_UN);
            ::close(fd_);
        }
    }

private:
    int fd_ = -1;
};

void remove_tree_force(const std::filesystem::path& path) {
    std::error_code error;
    if (!std::filesystem::exists(path, error) || error) {
        return;
    }
    for (const auto& entry : std::filesystem::recursive_directory_iterator(
             path, std::filesystem::directory_options::skip_permission_denied,
             error)) {
        if (error) {
            break;
        }
        std::error_code link_error;
        if (entry.is_symlink(link_error) || link_error) {
            continue;
        }
        std::error_code ignored;
        std::filesystem::permissions(entry.path(),
                                     std::filesystem::perms::owner_all,
                                     std::filesystem::perm_options::add, ignored);
    }
    error.clear();
    std::filesystem::permissions(path, std::filesystem::perms::owner_all,
                                 std::filesystem::perm_options::add, error);
    error.clear();
    std::filesystem::remove_all(path, error);
}

class StagingDirectory {
public:
    StagingDirectory(std::filesystem::path parent, std::uint64_t version)
        : parent_(std::move(parent)) {
        const auto ticks = std::chrono::steady_clock::now()
                               .time_since_epoch().count();
        for (int attempt = 0; attempt < 100; ++attempt) {
            path_ = parent_ / (".staging-" + std::to_string(::getpid()) + "-" +
                               std::to_string(version) + "-" +
                               std::to_string(ticks) + "-" +
                               std::to_string(attempt));
            std::error_code error;
            if (std::filesystem::create_directory(path_, error)) {
                std::filesystem::permissions(
                    path_, std::filesystem::perms::owner_all,
                    std::filesystem::perm_options::replace, error);
                if (error) {
                    remove_tree_force(path_);
                    throw Error("cannot secure staging directory: " +
                                path_.string() + ": " + error.message());
                }
                return;
            }
            if (error) {
                throw Error("cannot create staging directory: " +
                            path_.string() + ": " + error.message());
            }
        }
        throw Error("cannot allocate a unique staging directory");
    }

    StagingDirectory(const StagingDirectory&) = delete;
    StagingDirectory& operator=(const StagingDirectory&) = delete;

    ~StagingDirectory() {
        if (!committed_) {
            remove_tree_force(path_);
        }
    }

    const std::filesystem::path& path() const { return path_; }
    void commit() { committed_ = true; }

private:
    std::filesystem::path parent_;
    std::filesystem::path path_;
    bool committed_ = false;
};

void make_read_only(const std::filesystem::path& path, bool directory) {
    namespace fs = std::filesystem;
    fs::perms permissions = fs::perms::owner_read;
    if (directory) {
        permissions |= fs::perms::owner_exec | fs::perms::group_read |
                       fs::perms::group_exec | fs::perms::others_read |
                       fs::perms::others_exec;
    } else {
        permissions |= fs::perms::group_read | fs::perms::others_read;
    }
    std::error_code error;
    fs::permissions(path, permissions, fs::perm_options::replace, error);
    if (error) {
        throw Error("cannot set read-only permissions on " + path.string() +
                    ": " + error.message());
    }
}

void sync_path(const std::filesystem::path& path, bool directory) {
    const int flags = O_RDONLY | O_CLOEXEC | (directory ? O_DIRECTORY : 0);
    const int fd = ::open(path.string().c_str(), flags);
    if (fd < 0) {
        return;
    }
    ::fsync(fd);
    ::close(fd);
}

bool rename_without_replacement(const std::filesystem::path& from,
                                const std::filesystem::path& to,
                                std::error_code& error) {
#if defined(__linux__) && defined(SYS_renameat2)
    constexpr unsigned int rename_noreplace = 1U;
    if (::syscall(SYS_renameat2, AT_FDCWD, from.c_str(), AT_FDCWD, to.c_str(),
                  rename_noreplace) == 0) {
        return true;
    }
    const int saved_errno = errno;
    if (saved_errno != ENOSYS && saved_errno != EINVAL) {
        error = std::error_code(saved_errno, std::generic_category());
        return false;
    }
#endif
    std::filesystem::rename(from, to, error);
    return !error;
}

std::pair<std::uint64_t, std::string> latest_version(
    const std::filesystem::path& report_directory) {
    const auto versions = detail::version_numbers(report_directory);
    if (versions.empty()) {
        return {0, ""};
    }
    for (std::size_t index = 0; index < versions.size(); ++index) {
        if (versions[index] != index + 1) {
            throw Error("existing report versions have a gap; refusing to "
                        "extend a broken version chain");
        }
    }
    std::string previous_hash;
    for (std::size_t index = 0; index < versions.size(); ++index) {
        const std::uint64_t version = versions[index];
        const auto directory = report_directory / detail::version_name(version);
        Json publication;
        try {
            publication = detail::load_publication(directory);
        } catch (const Error& error) {
            throw Error(std::string(
                            "existing report version is not a valid publication: ") +
                        error.what());
        }
        const Json* recorded_version = publication.find("version");
        const Json* recorded_hash = publication.find("report_sha256");
        if (recorded_version == nullptr || !recorded_version->is_integer() ||
            static_cast<std::uint64_t>(recorded_version->as_integer()) !=
                version ||
            recorded_hash == nullptr || !recorded_hash->is_string()) {
            throw Error("existing publication metadata is inconsistent: " +
                        directory.string());
        }
        const std::string report_hash =
            detail::file_sha256(directory / "report.json");
        if (report_hash != recorded_hash->as_string()) {
            throw Error("existing report hash does not match publication "
                        "metadata; refusing to extend a corrupted version chain");
        }
        if (index == 0) {
            const Json* previous = publication.find("previous");
            if (previous != nullptr && !previous->is_null()) {
                throw Error("first published version has unexpected predecessor "
                            "metadata");
            }
        } else {
            const Json* previous = publication.find("previous");
            if (previous == nullptr || !previous->is_object()) {
                throw Error("existing report version is missing predecessor "
                            "metadata");
            }
            const Json* previous_version = previous->find("version");
            const Json* previous_report = previous->find("report_sha256");
            if (previous_version == nullptr || !previous_version->is_integer() ||
                static_cast<std::uint64_t>(previous_version->as_integer()) !=
                    version - 1 ||
                previous_report == nullptr || !previous_report->is_string() ||
                previous_report->as_string() != previous_hash) {
                throw Error("existing report predecessor chain is inconsistent");
            }
        }
        previous_hash = report_hash;
    }
    return {versions.back(), previous_hash};
}

void apply_cli_metadata(AuditInput& audit, const PublishRequest& request) {
    if (request.auditor) audit.auditor = request.auditor;
    if (request.conclusion) audit.conclusion = request.conclusion;
    if (request.rationale) audit.rationale = request.rationale;
    if (request.note) audit.note = request.note;
}

} // namespace

Publication publish_report(const PublishRequest& request) {
    if (request.store.empty()) {
        throw Error("report store path must not be empty");
    }

    ImageScan image = scan_image(request.image);
    AuditInput audit;
    if (request.audit_file) {
        const Json input = detail::read_json_file(*request.audit_file);
        audit = parse_audit_input(input);
    }
    apply_cli_metadata(audit, request);

    const std::string report_id = detail::validate_report_id(
        request.report_id.value_or(image.sha256));
    const std::filesystem::path report_directory = request.store / report_id;
    std::error_code error;
    std::filesystem::create_directories(report_directory, error);
    if (error) {
        throw Error("cannot create report store: " + report_directory.string() +
                    ": " + error.message());
    }

    PublishLock lock(report_directory);
    for (const auto& entry : std::filesystem::directory_iterator(report_directory)) {
        if (entry.path().filename().string().starts_with(".staging-")) {
            remove_tree_force(entry.path());
        }
    }

    const auto [previous_version, previous_hash] =
        latest_version(report_directory);
    const std::uint64_t version = previous_version + 1;
    const std::string version_id = detail::version_name(version);
    const std::filesystem::path final_directory = report_directory / version_id;

    if (std::filesystem::exists(final_directory, error)) {
        throw Error("refusing to overwrite existing report version: " +
                    final_directory.string());
    }

    StagingDirectory staging(report_directory, version);
    const std::string published_at = detail::now_utc();
    ReportBuildRequest build_request;
    build_request.image = std::move(image);
    build_request.audit = std::move(audit);
    build_request.report_id = report_id;
    build_request.version = version;
    build_request.published_at = published_at;
    build_request.previous_version = previous_version;
    build_request.previous_report_sha256 = previous_hash;
    BuiltReport built = detail::build_report(std::move(build_request));

    const std::string report_text = built.json_text;
    const std::string report_hash = Sha256::hex(report_text);
    const std::filesystem::path report_path = staging.path() / "report.json";
    const std::filesystem::path markdown_path = staging.path() / "report.md";
    const std::filesystem::path publication_path =
        staging.path() / "publication.json";

    detail::write_new_file(report_path, report_text);
    detail::write_new_file(markdown_path, built.markdown);

    Json publication(Json::Object{});
    publication["schema"] = "fwaudit.publication/v1";
    publication["report_id"] = report_id;
    publication["version"] = version;
    publication["version_id"] = version_id;
    publication["published_at"] = published_at;
    publication["frozen"] = true;
    publication["conclusion"] = built.json.at("conclusion");
    publication["conclusion_sha256"] = built.conclusion_sha256;
    publication["report_file"] = "report.json";
    publication["report_sha256"] = report_hash;
    publication["markdown_file"] = "report.md";
    publication["markdown_sha256"] = Sha256::hex(built.markdown);
    if (previous_version == 0) {
        publication["previous"] = nullptr;
    } else {
        Json previous(Json::Object{});
        previous["version"] = previous_version;
        previous["report_sha256"] = previous_hash;
        publication["previous"] = std::move(previous);
    }
    detail::write_new_file(publication_path, publication.dump(2));

    sync_path(report_path, false);
    sync_path(markdown_path, false);
    sync_path(publication_path, false);
    make_read_only(report_path, false);
    make_read_only(markdown_path, false);
    make_read_only(publication_path, false);
    make_read_only(staging.path(), true);

    if (std::filesystem::exists(final_directory, error)) {
        throw Error("report version appeared concurrently; refusing to overwrite: " +
                    final_directory.string());
    }
    error.clear();
    if (!rename_without_replacement(staging.path(), final_directory, error)) {
        throw Error("cannot publish report version: " + error.message());
    }
    staging.commit();
    sync_path(report_directory, true);

    Publication result;
    result.report_id = report_id;
    result.version = version;
    result.version_id = version_id;
    result.directory = final_directory;
    result.report_path = final_directory / "report.json";
    result.publication_path = final_directory / "publication.json";
    result.conclusion = built.json.at("conclusion").as_string();
    result.report_sha256 = report_hash;
    return result;
}

} // namespace fwaudit
