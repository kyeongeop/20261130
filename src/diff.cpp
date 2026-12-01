#include "firmware_diff/firmware_diff.h"

#include "image.h"
#include "sha256.h"

#include <algorithm>
#include <array>
#include <cstddef>
#include <cstdint>
#include <map>
#include <memory>
#include <stdexcept>
#include <string>
#include <string_view>
#include <utility>
#include <vector>

namespace firmware_diff {
namespace {

using detail::ContentReader;
using detail::Image;
using detail::Sha256;

struct Block {
    std::vector<char> old_data;
    std::vector<char> new_data;
    std::size_t old_size = 0;
    std::size_t new_size = 0;
};

std::size_t read_block(ContentReader& reader, std::vector<char>& destination) {
    std::size_t total = 0;
    while (total < destination.size()) {
        const auto count =
            reader.read(destination.data() + total, destination.size() - total);
        if (count == 0) {
            break;
        }
        total += count;
    }
    return total;
}

std::string digest_range(const std::vector<char>& data, std::size_t offset,
                         std::size_t size) {
    if (size == 0) {
        return {};
    }
    Sha256 digest;
    digest.update(data.data() + offset, size);
    return digest.final_hex();
}

std::vector<ChangedBlock>
compare_content(const Image& old_image, const Image& new_image,
                const std::string& path, std::uint64_t block_size) {
    auto old_reader = old_image.open_content(path);
    auto new_reader = new_image.open_content(path);
    Block block;
    block.old_data.resize(static_cast<std::size_t>(block_size));
    block.new_data.resize(static_cast<std::size_t>(block_size));
    std::vector<ChangedBlock> changes;
    std::uint64_t offset = 0;

    for (;;) {
        block.old_size = read_block(*old_reader, block.old_data);
        block.new_size = read_block(*new_reader, block.new_data);
        if (block.old_size == 0 && block.new_size == 0) {
            break;
        }
        const bool same = block.old_size == block.new_size &&
                          std::equal(block.old_data.begin(),
                                     block.old_data.begin() +
                                         static_cast<std::ptrdiff_t>(
                                             block.old_size),
                                     block.new_data.begin());
        if (!same) {
            std::size_t prefix = 0;
            const auto common =
                std::min(block.old_size, block.new_size);
            while (prefix < common &&
                   block.old_data[prefix] == block.new_data[prefix]) {
                ++prefix;
            }
            std::size_t suffix = 0;
            while (suffix < common - prefix &&
                   block.old_data[block.old_size - 1 - suffix] ==
                       block.new_data[block.new_size - 1 - suffix]) {
                ++suffix;
            }
            const auto old_size = block.old_size - prefix - suffix;
            const auto new_size = block.new_size - prefix - suffix;
            ChangedBlock changed;
            changed.offset = offset + prefix;
            changed.old_size = old_size;
            changed.new_size = new_size;
            changed.old_sha256 =
                digest_range(block.old_data, prefix, old_size);
            changed.new_sha256 =
                digest_range(block.new_data, prefix, new_size);
            changes.push_back(std::move(changed));
        }
        offset += std::max(block.old_size, block.new_size);
        if (block.old_size < block.old_data.size() &&
            block.new_size < block.new_data.size()) {
            break;
        }
    }
    return changes;
}

ChangeKind classify(const EntryMetadata* old_entry,
                    const EntryMetadata* new_entry, bool& content_changed,
                    bool& permissions_changed, bool& symlink_changed,
                    bool& type_changed) {
    content_changed = false;
    permissions_changed = false;
    symlink_changed = false;
    type_changed = false;

    if (old_entry == nullptr) {
        return ChangeKind::added;
    }
    if (new_entry == nullptr) {
        return ChangeKind::deleted;
    }

    type_changed = old_entry->type != new_entry->type;
    permissions_changed =
        !type_changed &&
        old_entry->permissions != new_entry->permissions;
    const bool old_is_link =
        old_entry->type == EntryType::symlink ||
        old_entry->type == EntryType::hardlink;
    const bool new_is_link =
        new_entry->type == EntryType::symlink ||
        new_entry->type == EntryType::hardlink;
    symlink_changed =
        !type_changed && old_is_link && new_is_link &&
        old_entry->link_target != new_entry->link_target;
    content_changed =
        old_entry->type == EntryType::regular &&
        new_entry->type == EntryType::regular &&
        old_entry->sha256 != new_entry->sha256;

    if (type_changed || content_changed) {
        return ChangeKind::replaced;
    }
    if (symlink_changed) {
        return ChangeKind::symlink;
    }
    return ChangeKind::permissions;
}

bool has_change(ChangeKind kind, bool content_changed,
                bool permissions_changed, bool symlink_changed,
                bool type_changed) {
    if (kind == ChangeKind::added || kind == ChangeKind::deleted ||
        kind == ChangeKind::replaced) {
        return true;
    }
    return content_changed || permissions_changed || symlink_changed ||
           type_changed;
}

void update_summary(DiffSummary& summary, const Difference& difference) {
    switch (difference.kind) {
    case ChangeKind::added:
        ++summary.added;
        break;
    case ChangeKind::deleted:
        ++summary.deleted;
        break;
    case ChangeKind::replaced:
        ++summary.replaced;
        break;
    case ChangeKind::permissions:
        break;
    case ChangeKind::symlink:
        break;
    }
    if (difference.permissions_changed) {
        ++summary.permissions;
    }
    if (difference.symlink_changed) {
        ++summary.symlinks;
    }
}

} // namespace

DiffResult compareFirmware(const std::filesystem::path& old_path,
                           const std::filesystem::path& new_path,
                           const CompareOptions& options) {
    if (options.block_size == 0 ||
        options.block_size > 64ULL * 1024ULL * 1024ULL) {
        throw std::invalid_argument(
            "block size must be between 1 and 67108864 bytes");
    }

    const auto old_image = detail::open_image(old_path);
    const auto new_image = detail::open_image(new_path);
    DiffResult result;
    result.old_source = old_path.string();
    result.new_source = new_path.string();

    const auto& old_entries = old_image->entries();
    const auto& new_entries = new_image->entries();
    auto old_it = old_entries.begin();
    auto new_it = new_entries.begin();
    while (old_it != old_entries.end() || new_it != new_entries.end()) {
        std::string path;
        const EntryMetadata* old_entry = nullptr;
        const EntryMetadata* new_entry = nullptr;
        if (new_it == new_entries.end() ||
            (old_it != old_entries.end() && old_it->first < new_it->first)) {
            path = old_it->first;
            old_entry = &old_it->second;
            ++old_it;
        } else if (old_it == old_entries.end() ||
                   new_it->first < old_it->first) {
            path = new_it->first;
            new_entry = &new_it->second;
            ++new_it;
        } else {
            path = old_it->first;
            old_entry = &old_it->second;
            new_entry = &new_it->second;
            ++old_it;
            ++new_it;
        }

        Difference difference;
        difference.path = path;
        difference.kind =
            classify(old_entry, new_entry, difference.content_changed,
                     difference.permissions_changed,
                     difference.symlink_changed, difference.type_changed);
        if (old_entry != nullptr) {
            difference.old_entry = *old_entry;
        }
        if (new_entry != nullptr) {
            difference.new_entry = *new_entry;
        }
        if (!has_change(difference.kind, difference.content_changed,
                        difference.permissions_changed,
                        difference.symlink_changed,
                        difference.type_changed)) {
            continue;
        }
        if (difference.content_changed &&
            old_entry->type == EntryType::regular &&
            new_entry->type == EntryType::regular) {
            difference.blocks =
                compare_content(*old_image, *new_image, path,
                                options.block_size);
        }
        update_summary(result.summary, difference);
        result.changes.push_back(std::move(difference));
    }
    return result;
}

std::string to_string(EntryType type) {
    switch (type) {
    case EntryType::regular:
        return "file";
    case EntryType::directory:
        return "directory";
    case EntryType::symlink:
        return "symlink";
    case EntryType::hardlink:
        return "hardlink";
    case EntryType::other:
        return "other";
    }
    return "other";
}

std::string to_string(ChangeKind kind) {
    switch (kind) {
    case ChangeKind::added:
        return "added";
    case ChangeKind::deleted:
        return "deleted";
    case ChangeKind::replaced:
        return "replaced";
    case ChangeKind::permissions:
        return "permissions";
    case ChangeKind::symlink:
        return "symlink";
    }
    return "replaced";
}

std::string format_permissions(std::uint32_t permissions) {
    static constexpr char kDigits[] = "01234567";
    auto value = permissions & 07777U;
    std::string result;
    do {
        result.insert(result.begin(), kDigits[value & 7U]);
    } while (value >>= 3U);
    while (result.size() < 3) {
        result.insert(result.begin(), '0');
    }
    result.insert(result.begin(), '0');
    return result;
}

} // namespace firmware_diff
