#pragma once

#include <cstdint>
#include <filesystem>
#include <string>
#include <vector>

namespace firmware_diff {

enum class EntryType {
    regular,
    directory,
    symlink,
    hardlink,
    other,
};

struct EntryMetadata {
    EntryType type = EntryType::other;
    std::uint32_t permissions = 0;
    std::uint64_t size = 0;
    std::string link_target;
    std::string sha256;
};

struct ChangedBlock {
    std::uint64_t offset = 0;
    std::uint64_t old_size = 0;
    std::uint64_t new_size = 0;
    std::string old_sha256;
    std::string new_sha256;
};

enum class ChangeKind {
    added,
    deleted,
    replaced,
    permissions,
    symlink,
};

struct Difference {
    std::string path;
    ChangeKind kind = ChangeKind::replaced;
    bool content_changed = false;
    bool permissions_changed = false;
    bool symlink_changed = false;
    bool type_changed = false;
    EntryMetadata old_entry;
    EntryMetadata new_entry;
    std::vector<ChangedBlock> blocks;
};

struct DiffSummary {
    std::uint64_t added = 0;
    std::uint64_t deleted = 0;
    std::uint64_t replaced = 0;
    std::uint64_t permissions = 0;
    std::uint64_t symlinks = 0;
};

struct DiffResult {
    std::string old_source;
    std::string new_source;
    std::vector<Difference> changes;
    DiffSummary summary;

    [[nodiscard]] bool empty() const noexcept { return changes.empty(); }
};

struct CompareOptions {
    std::uint64_t block_size = 64 * 1024;
};

DiffResult compareFirmware(const std::filesystem::path& old_path,
                           const std::filesystem::path& new_path,
                           const CompareOptions& options = {});

std::string to_string(EntryType type);
std::string to_string(ChangeKind kind);
std::string format_permissions(std::uint32_t permissions);
std::string render_text(const DiffResult& result);
std::string render_json(const DiffResult& result);

} // namespace firmware_diff
