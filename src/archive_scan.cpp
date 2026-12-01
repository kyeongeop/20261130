#include "image_internal.hpp"

#include "archive_compat.hpp"
#include "fwaudit/error.hpp"
#include "fwaudit/sha256.hpp"

#include <array>
#include <cstdint>
#include <filesystem>
#include <map>
#include <memory>
#include <set>
#include <string>
#include <utility>

namespace fwaudit::detail {
namespace {

constexpr int kOk = 0;
constexpr int kEof = 1;
constexpr int kWarn = -20;
constexpr unsigned kRegular = 0100000U;
constexpr unsigned kSymlink = 0120000U;
constexpr unsigned kCharacter = 0020000U;
constexpr unsigned kBlock = 0060000U;
constexpr unsigned kFifo = 0010000U;
constexpr unsigned kSocket = 0140000U;
constexpr std::size_t kCaptureLimit = 16U * 1024U * 1024U;

struct ArchiveCloser {
    void operator()(archive* value) const {
        if (value != nullptr) {
            archive_read_free(value);
        }
    }
};

using ArchivePtr = std::unique_ptr<archive, ArchiveCloser>;

std::string base_name(const std::string& path) {
    const std::size_t slash = path.find_last_of('/');
    return slash == std::string::npos ? path : path.substr(slash + 1);
}

bool should_capture(std::string_view path) {
    return path == "/var/lib/dpkg/status" ||
           path == "/usr/lib/opkg/status" ||
           path == "/var/lib/opkg/status" ||
           path == "/etc/os-release" ||
           path == "/usr/lib/os-release";
}

void add_archive_unknown(ImageScan& scan, std::string id, std::string severity,
                         std::string description, std::string path = {}) {
    scan.unresolved_unknowns.push_back(
        UnknownItem{std::move(id), std::move(severity), std::move(description),
                    "image-scan", std::move(path), "unresolved"});
}

void inspect_permissions(ImageScan& scan, const Component& component,
                         unsigned filetype, bool has_capabilities) {
    const std::uint32_t permissions = component.mode & 07777U;
    const bool executable = (permissions & 0111U) != 0;
    const std::string mode = mode_string(permissions);

    auto add_risk = [&](std::string issue, std::string severity,
                        std::string detail, std::string recommendation) {
        scan.high_risk_permissions.push_back(
            RiskPermission{component.path, mode, std::move(issue), std::move(severity),
                           std::move(detail), std::move(recommendation),
                           "image-scan"});
    };

    if ((permissions & 04000U) != 0) {
        add_risk("setuid", "high",
                 "The image grants set-user-ID privilege to this entry.",
                 "Confirm the owner and executable behavior; remove the setuid bit "
                 "unless it is strictly required.");
    }
    if ((permissions & 02000U) != 0) {
        add_risk("setgid", "high",
                 "The image grants set-group-ID privilege to this entry.",
                 "Confirm the group boundary is necessary and that the binary "
                 "cannot be replaced by a less privileged user.");
    }
    if ((permissions & 0002U) != 0 && filetype == kRegular) {
        const std::string severity = executable ? "high" : "medium";
        add_risk("world-writable", severity,
                 "Any local user can modify this entry.",
                 "Restrict write permission to the owning user or a trusted group.");
    }
    if (has_capabilities) {
        add_risk("file-capabilities", "high",
                 "The entry carries security.capability extended attributes.",
                 "Review the capability set and remove capabilities that are not "
                 "required by the device service.");
    }
    if (filetype == kCharacter || filetype == kBlock ||
        filetype == kFifo || filetype == kSocket) {
        add_risk("special-file", "medium",
                 "The image contains a special filesystem node.",
                 "Verify that the node is expected and cannot be used to cross a "
                 "device or privilege boundary.");
    }
}

} // namespace

ImageScan scan_archive(const std::filesystem::path& image,
                       std::string source,
                       std::uint64_t size,
                       std::string image_sha256) {
    ImageScan scan;
    scan.source = std::move(source);
    scan.kind = "archive";
    scan.size = size;
    scan.sha256 = std::move(image_sha256);
    scan.digest_method = "sha256";

    ArchivePtr archive(archive_read_new());
    if (!archive) {
        scan.readable = false;
        add_archive_unknown(scan, "archive-init", "high",
                            "libarchive could not allocate a reader.");
        return scan;
    }

    archive_read_support_filter_all(archive.get());
    archive_read_support_format_all(archive.get());
    archive_read_support_format_raw(archive.get());

    const int opened = archive_read_open_filename(
        archive.get(), image.string().c_str(), 128U * 1024U);
    if (opened < 0) {
        std::string message = "libarchive could not open the image";
        if (const char* error = archive_error_string(archive.get())) {
            message += ": ";
            message += error;
        }
        add_archive_unknown(scan, "archive-open", "high", std::move(message));
        scan.readable = false;
        return scan;
    }

    std::set<std::string> seen_paths;
    std::map<std::string, std::string> captured_files;
    std::map<std::string, std::string> hardlink_targets;

    while (true) {
        archive_entry* entry = nullptr;
        const int next = archive_read_next_header(archive.get(), &entry);
        if (next == kEof) {
            break;
        }
        if (next < kOk) {
            std::string message = "archive header could not be read";
            if (const char* error = archive_error_string(archive.get())) {
                message += ": ";
                message += error;
            }
            add_archive_unknown(scan, "archive-header",
                                next == kWarn ? "medium" : "high",
                                std::move(message));
            if (entry == nullptr) {
                scan.readable = false;
                break;
            }
        }

        const char* raw_path = archive_entry_pathname(entry);
        if (raw_path == nullptr || *raw_path == '\0') {
            add_archive_unknown(scan, "archive-entry-path", "medium",
                                "An archive entry has no pathname.");
            continue;
        }
        const NormalizedPath normalized = normalize_image_path(raw_path);
        if (!normalized.valid) {
            add_archive_unknown(scan, "archive-entry-invalid-path", "high",
                                "An archive entry has an invalid pathname.", raw_path);
            continue;
        }
        if (normalized.traversal || normalized.absolute) {
            std::string problem = normalized.traversal
                ? "path traversal is present in an archive entry"
                : "an archive entry uses an absolute pathname";
            add_archive_unknown(scan, "archive-entry-path-scope", "high",
                                problem + ": " + std::string(raw_path),
                                normalized.path);
        }
        if (!seen_paths.insert(normalized.path).second) {
            add_archive_unknown(scan, "archive-duplicate-path", "medium",
                                "The archive contains more than one entry for this path.",
                                normalized.path);
            continue;
        }

        const unsigned filetype = archive_entry_filetype(entry);
        const std::uint32_t mode = static_cast<std::uint32_t>(archive_entry_mode(entry));
        Component component;
        component.name = base_name(normalized.path);
        component.path = normalized.path;
        component.type = file_type_name(filetype);
        component.mode = mode & 07777U;
        component.has_mode = true;
        component.source = "image-scan";

        const std::int64_t entry_size = archive_entry_size(entry);
        if (entry_size >= 0) {
            component.size = static_cast<std::uint64_t>(entry_size);
            component.has_size = true;
        }
        if (const char* link = archive_entry_symlink(entry); link != nullptr) {
            component.target = link;
        }
        if (const char* link = archive_entry_hardlink(entry); link != nullptr) {
            const NormalizedPath target = normalize_image_path(link);
            component.target = target.path;
            hardlink_targets[component.path] = target.path;
        }

        bool has_capabilities = false;
        const int xattr_count = archive_entry_xattr_count(entry);
        if (xattr_count > 0) {
            archive_entry_xattr_reset(entry);
            const char* name = nullptr;
            const void* value = nullptr;
            std::size_t value_size = 0;
            while (archive_entry_xattr_next(entry, &name, &value, &value_size) == kOk) {
                if (name != nullptr &&
                    std::string_view(name) == "security.capability") {
                    has_capabilities = true;
                }
            }
        }

        if (filetype == kRegular) {
            Sha256 hasher;
            std::array<char, 64U * 1024U> buffer{};
            bool capture = should_capture(normalized.path);
            bool capture_overflow = false;
            while (true) {
                const ssize_t got = archive_read_data(archive.get(), buffer.data(),
                                                      buffer.size());
                if (got == 0) {
                    break;
                }
                if (got < 0) {
                    add_archive_unknown(scan, "archive-entry-data", "high",
                                        "libarchive failed while reading entry data.",
                                        normalized.path);
                    scan.readable = false;
                    break;
                }
                hasher.update(buffer.data(), static_cast<std::size_t>(got));
                if (capture) {
                    if (captured_files[normalized.path].size() +
                            static_cast<std::size_t>(got) > kCaptureLimit) {
                        capture = false;
                        capture_overflow = true;
                        captured_files.erase(normalized.path);
                    } else {
                        captured_files[normalized.path].append(
                            buffer.data(), static_cast<std::size_t>(got));
                    }
                }
            }
            component.sha256 = hasher.finish_hex();
            if (capture_overflow) {
                add_archive_unknown(scan, "metadata-too-large", "low",
                                    "A package metadata file exceeded the parsing limit.",
                                    normalized.path);
            }
        }

        inspect_permissions(scan, component, filetype, has_capabilities);
        scan.components.push_back(std::move(component));
    }

    if (const char* format = archive_format_name(archive.get()); format != nullptr) {
        scan.format = format;
    }
    if (scan.format.empty()) {
        scan.format = "unknown";
    }
    if (scan.format.find("raw") != std::string::npos) {
        add_archive_unknown(
            scan, "opaque-image", "high",
            "The image is an opaque stream without a component filesystem; "
            "its internal file inventory could not be established.");
    }
    if (scan.components.empty()) {
        add_archive_unknown(scan, "empty-inventory", "medium",
                            "No archive entries were available for inventory.");
    }
    archive_read_close(archive.get());

    for (const auto& [path, target] : hardlink_targets) {
        for (Component& component : scan.components) {
            if (component.path == path && component.sha256.empty()) {
                for (const Component& source_component : scan.components) {
                    if (source_component.path == target) {
                        component.sha256 = source_component.sha256;
                        break;
                    }
                }
            }
        }
    }
    for (const auto& [path, contents] : captured_files) {
        parse_software_inventory(path, contents, scan.components);
    }
    add_auto_boot_chain(scan.components, scan.boot_chain);
    sort_and_deduplicate(scan);
    return scan;
}

} // namespace fwaudit::detail
