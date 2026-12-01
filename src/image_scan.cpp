#include "fwaudit/image_scan.hpp"

#include "fwaudit/error.hpp"
#include "fwaudit/sha256.hpp"
#include "image_internal.hpp"

#include <algorithm>
#include <array>
#include <filesystem>
#include <fstream>
#include <sstream>
#include <string>
#include <string_view>
#include <vector>

namespace fwaudit {
namespace {

using detail::mode_string;
using detail::normalize_image_path;
constexpr std::uint64_t kMetadataLimit = 16U * 1024U * 1024U;

std::string directory_file_type(const std::filesystem::file_status& status) {
    using std::filesystem::file_type;
    switch (status.type()) {
    case file_type::regular: return "file";
    case file_type::directory: return "directory";
    case file_type::symlink: return "symlink";
    case file_type::block: return "block-device";
    case file_type::character: return "character-device";
    case file_type::fifo: return "fifo";
    case file_type::socket: return "socket";
    default: return "unknown";
    }
}

void directory_permission_risks(ImageScan& scan, const Component& component) {
    const std::uint32_t permissions = component.mode;
    const bool executable = (permissions & 0111U) != 0;
    auto add = [&](std::string issue, std::string severity,
                   std::string detail, std::string recommendation) {
        scan.high_risk_permissions.push_back(
            RiskPermission{component.path, mode_string(permissions),
                           std::move(issue), std::move(severity),
                           std::move(detail), std::move(recommendation),
                           "image-scan"});
    };
    if ((permissions & 04000U) != 0) {
        add("setuid", "high",
            "The image grants set-user-ID privilege to this entry.",
            "Remove the setuid bit unless it is strictly required.");
    }
    if ((permissions & 02000U) != 0) {
        add("setgid", "high",
            "The image grants set-group-ID privilege to this entry.",
            "Confirm the group boundary and executable replacement path.");
    }
    if ((permissions & 0002U) != 0 && component.type == "file") {
        add("world-writable", executable ? "high" : "medium",
            "Any local user can modify this entry.",
            "Restrict write permission to the owning user or a trusted group.");
    }
}

} // namespace

namespace detail {

ImageScan scan_directory(const std::filesystem::path& image, std::string source) {
    ImageScan scan;
    scan.source = std::move(source);
    scan.kind = "directory";
    scan.format = "directory-tree";
    scan.digest_method = "content-tree-sha256-v1";

    struct PendingEntry {
        std::string relative;
        std::filesystem::path full_path;
        std::filesystem::file_status status;
    };
    std::vector<PendingEntry> pending;

    try {
        std::filesystem::recursive_directory_iterator iterator(
            image, std::filesystem::directory_options::skip_permission_denied);
        for (const auto& entry : iterator) {
            const auto relative = entry.path().lexically_relative(image);
            pending.push_back(PendingEntry{relative.generic_string(), entry.path(),
                                           entry.symlink_status()});
        }
    } catch (const std::filesystem::filesystem_error& error) {
        scan.unresolved_unknowns.push_back(
            UnknownItem{"directory-walk", "high",
                        std::string("Directory walk failed: ") + error.what(),
                        "image-scan", "",
                        "unresolved"});
        scan.readable = false;
    }

    std::sort(pending.begin(), pending.end(),
              [](const PendingEntry& left, const PendingEntry& right) {
                  return left.relative < right.relative;
              });

    Sha256 tree_hasher;
    for (const PendingEntry& pending_entry : pending) {
        const NormalizedPath normalized =
            normalize_image_path("/" + pending_entry.relative);
        Component component;
        component.name = std::filesystem::path(pending_entry.relative)
                             .filename().string();
        component.path = normalized.path;
        component.type = directory_file_type(pending_entry.status);
        component.mode = static_cast<std::uint32_t>(pending_entry.status.permissions()) &
                         07777U;
        component.has_mode = true;
        component.source = "image-scan";

        const bool regular = pending_entry.status.type() ==
                             std::filesystem::file_type::regular;
        if (regular) {
            try {
                component.size = std::filesystem::file_size(pending_entry.full_path);
                component.has_size = true;
                component.sha256 = file_sha256(pending_entry.full_path);
                scan.size += component.size;
            } catch (const std::filesystem::filesystem_error& error) {
                scan.unresolved_unknowns.push_back(
                    UnknownItem{"file-read", "high",
                                std::string("A file could not be hashed: ") +
                                    error.what(),
                                "image-scan", component.path, "unresolved"});
                scan.readable = false;
            }
        } else if (pending_entry.status.type() ==
                   std::filesystem::file_type::symlink) {
            try {
                component.target =
                    std::filesystem::read_symlink(pending_entry.full_path).string();
            } catch (const std::filesystem::filesystem_error& error) {
                scan.unresolved_unknowns.push_back(
                    UnknownItem{"symlink-read", "medium",
                                std::string("A symlink target could not be read: ") +
                                    error.what(),
                                "image-scan", component.path, "unresolved"});
            }
        }

        directory_permission_risks(scan, component);

        tree_hasher.update(component.path);
        tree_hasher.update(std::string_view("\0", 1));
        tree_hasher.update(component.type);
        tree_hasher.update(std::string_view("\0", 1));
        tree_hasher.update(mode_string(component.mode));
        tree_hasher.update(std::string_view("\0", 1));
        tree_hasher.update(component.target);
        tree_hasher.update(std::string_view("\0", 1));
        tree_hasher.update(component.sha256);
        tree_hasher.update(std::string_view("\n", 1));
        scan.components.push_back(std::move(component));
    }
    scan.sha256 = tree_hasher.finish_hex();

    const std::array<std::string_view, 5> metadata_paths = {
        "/etc/os-release", "/usr/lib/os-release", "/var/lib/dpkg/status",
        "/usr/lib/opkg/status", "/var/lib/opkg/status"};
    for (const std::string_view metadata_path : metadata_paths) {
        const auto component = std::find_if(
            scan.components.begin(), scan.components.end(),
            [&](const Component& candidate) {
                return candidate.path == metadata_path &&
                       candidate.type == "file";
            });
        if (component == scan.components.end()) {
            continue;
        }
        const std::filesystem::path source_file =
            image / std::string(metadata_path.substr(1));
        if (component->has_size && component->size > kMetadataLimit) {
            scan.unresolved_unknowns.push_back(
                UnknownItem{"metadata-too-large", "low",
                            "A package metadata file exceeded the parsing limit.",
                            "image-scan", component->path, "unresolved"});
            continue;
        }
        std::ifstream input(source_file, std::ios::binary);
        if (!input) {
            scan.unresolved_unknowns.push_back(
                UnknownItem{"metadata-read", "medium",
                            "Package metadata could not be read.",
                            "image-scan", component->path, "unresolved"});
            continue;
        }
        std::ostringstream contents;
        contents << input.rdbuf();
        detail::parse_software_inventory(component->path, contents.str(),
                                         scan.components);
    }
    if (scan.components.empty()) {
        scan.unresolved_unknowns.push_back(
            UnknownItem{"empty-inventory", "medium",
                        "The image directory contains no inventory entries.",
                        "image-scan", "", "unresolved"});
    }
    add_auto_boot_chain(scan.components, scan.boot_chain);
    sort_and_deduplicate(scan);
    return scan;
}

} // namespace detail

std::string display_path(const std::filesystem::path& path) {
    return path.generic_string();
}

ImageScan scan_image(const std::filesystem::path& image) {
    std::error_code error;
    const bool exists = std::filesystem::exists(image, error);
    if (error || !exists) {
        throw Error("image path does not exist: " + display_path(image));
    }
    const auto status = std::filesystem::status(image, error);
    if (error) {
        throw Error("image path cannot be inspected: " + display_path(image));
    }
    const std::string source = display_path(image);
    if (status.type() == std::filesystem::file_type::directory) {
        return detail::scan_directory(image, source);
    }
    if (status.type() != std::filesystem::file_type::regular) {
        throw Error("image must be a regular file or directory: " + source);
    }

    const std::uint64_t size = std::filesystem::file_size(image, error);
    if (error) {
        throw Error("image size cannot be read: " + display_path(image));
    }
    const std::string digest = detail::file_sha256(image);
    return detail::scan_archive(image, source, size, digest);
}

} // namespace fwaudit
