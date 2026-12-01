#include "fwindex/formats.hpp"

#include <algorithm>
#include <array>
#include <cstring>
#include <limits>
#include <string_view>

namespace fwindex {
namespace {

constexpr std::size_t kScanWindow = 256 * 1024;

[[nodiscard]] std::uint8_t u8(std::span<const std::byte> data, std::size_t at) {
    return at < data.size() ? std::to_integer<std::uint8_t>(data[at]) : 0;
}

[[nodiscard]] std::uint16_t le16(std::span<const std::byte> data, std::size_t at) {
    if (at + 2 > data.size()) {
        return 0;
    }
    return static_cast<std::uint16_t>(u8(data, at)) |
           static_cast<std::uint16_t>(u8(data, at + 1) << 8U);
}

[[nodiscard]] std::uint32_t le32(std::span<const std::byte> data, std::size_t at) {
    if (at + 4 > data.size()) {
        return 0;
    }
    return static_cast<std::uint32_t>(u8(data, at)) |
           (static_cast<std::uint32_t>(u8(data, at + 1)) << 8U) |
           (static_cast<std::uint32_t>(u8(data, at + 2)) << 16U) |
           (static_cast<std::uint32_t>(u8(data, at + 3)) << 24U);
}

[[nodiscard]] std::uint64_t le64(std::span<const std::byte> data, std::size_t at) {
    if (at + 8 > data.size()) {
        return 0;
    }
    return static_cast<std::uint64_t>(le32(data, at)) |
           (static_cast<std::uint64_t>(le32(data, at + 4)) << 32U);
}

[[nodiscard]] std::uint32_t be32(std::span<const std::byte> data, std::size_t at) {
    if (at + 4 > data.size()) {
        return 0;
    }
    return (static_cast<std::uint32_t>(u8(data, at)) << 24U) |
           (static_cast<std::uint32_t>(u8(data, at + 1)) << 16U) |
           (static_cast<std::uint32_t>(u8(data, at + 2)) << 8U) |
           static_cast<std::uint32_t>(u8(data, at + 3));
}

[[nodiscard]] bool bytes_are(
    std::span<const std::byte> data,
    std::size_t at,
    std::string_view expected) {
    if (at + expected.size() > data.size()) {
        return false;
    }
    for (std::size_t index = 0; index < expected.size(); ++index) {
        if (u8(data, at + index) != static_cast<std::uint8_t>(expected[index])) {
            return false;
        }
    }
    return true;
}

[[nodiscard]] bool any_bytes_are(
    std::span<const std::byte> data,
    std::size_t at,
    std::initializer_list<std::string_view> candidates) {
    return std::any_of(candidates.begin(), candidates.end(), [&](std::string_view value) {
        return bytes_are(data, at, value);
    });
}

[[nodiscard]] bool valid_ext_superblock(std::span<const std::byte> data) {
    if (data.size() < 1082 || u8(data, 1080) != 0x53 || u8(data, 1081) != 0xEF) {
        return false;
    }
    const auto inodes = le32(data, 1024);
    const auto blocks = le32(data, 1028);
    const auto log_block_size = le32(data, 1048);
    if (inodes == 0 || blocks == 0 || log_block_size > 6) {
        return false;
    }
    const auto block_size = std::uint64_t{1024} << log_block_size;
    return block_size >= 1024 && block_size <= 65536;
}

[[nodiscard]] std::string ext_name(std::span<const std::byte> data) {
    const auto compat = le32(data, 1024 + 0x5C);
    const auto incompat = le32(data, 1024 + 0x60);
    const auto read_only = le32(data, 1024 + 0x64);
    constexpr std::uint32_t kHasJournal = 0x0004;
    constexpr std::uint32_t kExtents = 0x0040;
    constexpr std::uint32_t k64Bit = 0x0080;
    constexpr std::uint32_t kFlexGroup = 0x0200;
    constexpr std::uint32_t kMetadataChecksum = 0x0400;
    if ((incompat & (kExtents | k64Bit | kFlexGroup | kMetadataChecksum)) != 0) {
        return "ext4";
    }
    if ((compat & kHasJournal) != 0 || (read_only & 0x0004) != 0) {
        return "ext3";
    }
    return "ext2";
}

[[nodiscard]] std::uint64_t ext_size(std::span<const std::byte> data) {
    const auto blocks_lo = le32(data, 1024 + 0x04);
    const auto log_block_size = le32(data, 1024 + 0x18);
    const auto blocks_hi = le32(data, 1024 + 0x150);
    const auto block_size = std::uint64_t{1024} << log_block_size;
    const auto blocks = static_cast<std::uint64_t>(blocks_lo) |
                        (static_cast<std::uint64_t>(blocks_hi) << 32U);
    if (blocks == 0 || block_size == 0) {
        return 0;
    }
    if (blocks > std::numeric_limits<std::uint64_t>::max() / block_size) {
        return 0;
    }
    return blocks * block_size;
}

[[nodiscard]] bool valid_tar_header(std::span<const std::byte> data) {
    if (data.size() < 512 || !bytes_are(data, 257, "ustar")) {
        return false;
    }
    std::uint64_t stored = 0;
    std::size_t index = 148;
    bool any_digit = false;
    while (index < 156 && (u8(data, index) == ' ' || u8(data, index) == 0)) {
        ++index;
    }
    while (index < 156 && u8(data, index) >= '0' && u8(data, index) <= '7') {
        stored = stored * 8 + (u8(data, index) - '0');
        any_digit = true;
        ++index;
    }
    if (!any_digit) {
        return false;
    }
    std::uint64_t actual = 0;
    for (std::size_t pos = 0; pos < 512; ++pos) {
        actual += (pos >= 148 && pos < 156) ? static_cast<std::uint8_t>(' ') : u8(data, pos);
    }
    return stored == actual;
}

[[nodiscard]] SignatureMatch make_match(
    std::string name,
    FormatCategory category,
    std::string detection,
    std::string mime,
    unsigned priority = 50) {
    return SignatureMatch{
        .name = std::move(name),
        .category = category,
        .detection = std::move(detection),
        .mime = std::move(mime),
        .priority = priority,
    };
}

} // namespace

std::optional<SignatureMatch> detect_signature(std::span<const std::byte> window) {
    if (window.empty()) {
        return std::nullopt;
    }

    if (u8(window, 0) == 0x1F && u8(window, 1) == 0x8B && u8(window, 2) == 0x08 &&
        (u8(window, 3) & 0xE0) == 0) {
        return make_match("gzip", FormatCategory::Compression, "signature:1f8b", "application/gzip", 100);
    }
    if (bytes_are(window, 0, "\xFD\x37\x7A\x58\x5A\x00")) {
        return make_match("xz", FormatCategory::Compression, "signature:fd377a585a00", "application/x-xz", 100);
    }
    if (bytes_are(window, 0, "BZh") && u8(window, 3) >= '1' && u8(window, 3) <= '9') {
        return make_match("bzip2", FormatCategory::Compression, "signature:BZh", "application/x-bzip2", 100);
    }
    if (u8(window, 0) == 0x28 && u8(window, 1) == 0xB5 && u8(window, 2) == 0x2F && u8(window, 3) == 0xFD) {
        return make_match("zstd", FormatCategory::Compression, "signature:28b52ffd", "application/zstd", 100);
    }
    if (u8(window, 0) == 0x04 && u8(window, 1) == 0x22 && u8(window, 2) == 0x4D && u8(window, 3) == 0x18) {
        return make_match("lz4", FormatCategory::Compression, "signature:04224d18", "application/x-lz4", 100);
    }
    if (bytes_are(window, 0, "LZIP")) {
        return make_match("lzip", FormatCategory::Compression, "signature:LZIP", "application/x-lzip", 100);
    }
    if (bytes_are(window, 0, "\x89LZO")) {
        return make_match("lzop", FormatCategory::Compression, "signature:894c5a4f", "application/x-lzop", 100);
    }
    if (u8(window, 0) == 0x5D && u8(window, 1) == 0x00 && u8(window, 2) == 0x00) {
        return make_match("lzma", FormatCategory::Compression, "signature:5d0000", "application/x-lzma", 60);
    }
    if (u8(window, 0) == 0x1F && u8(window, 1) == 0x9D) {
        return make_match("compress", FormatCategory::Compression, "signature:1f9d", "application/x-compress", 90);
    }
    if (bytes_are(window, 0, "7z\xBC\xAF\x27\x1C")) {
        return make_match("7zip", FormatCategory::Archive, "signature:7z", "application/x-7z-compressed", 100);
    }
    if (bytes_are(window, 0, "Rar!\x1A\x07")) {
        return make_match("rar", FormatCategory::Archive, "signature:Rar!", "application/vnd.rar", 100);
    }
    if (any_bytes_are(window, 0, {"PK\x03\x04", "PK\x05\x06", "PK\x07\x08"})) {
        return make_match("zip", FormatCategory::Archive, "signature:PK", "application/zip", 100);
    }
    if (bytes_are(window, 0, "!<arch>\n")) {
        return make_match("ar", FormatCategory::Archive, "signature:!<arch>", "application/x-ar", 100);
    }
    if (bytes_are(window, 0, "xar!")) {
        return make_match("xar", FormatCategory::Archive, "signature:xar!", "application/x-xar", 100);
    }
    if (any_bytes_are(window, 0, {"070701", "070702", "070707"})) {
        return make_match("cpio", FormatCategory::Archive, "signature:070701", "application/x-cpio", 100);
    }
    if (valid_tar_header(window)) {
        return make_match("tar", FormatCategory::Archive, "signature:ustar+checksum", "application/x-tar", 100);
    }

    if (any_bytes_are(window, 0, {"hsqs", "sqsh", "shsq", "qshs"})) {
        auto match = make_match("squashfs", FormatCategory::Filesystem, "signature:squashfs", "application/x-squashfs", 100);
        const auto bytes_used = le64(window, 40);
        if (bytes_used > 96) {
            match.size_hint = bytes_used;
            match.has_size_hint = true;
        }
        return match;
    }
    if (u8(window, 0) == 0x45 && u8(window, 1) == 0x3D && u8(window, 2) == 0xCD && u8(window, 3) == 0x28) {
        auto match = make_match("cramfs", FormatCategory::Filesystem, "signature:453dcd28", "application/x-cramfs", 95);
        const auto image_size = le32(window, 4);
        if (image_size >= 64) {
            match.size_hint = image_size;
            match.has_size_hint = true;
        }
        return match;
    }
    if (bytes_are(window, 0, "-rom1fs-")) {
        auto match = make_match("romfs", FormatCategory::Filesystem, "signature:-rom1fs-", "application/x-romfs", 95);
        const auto image_size = be32(window, 8);
        if (image_size >= 32) {
            match.size_hint = image_size;
            match.has_size_hint = true;
        }
        return match;
    }
    if (valid_ext_superblock(window)) {
        auto match = make_match(ext_name(window), FormatCategory::Filesystem, "superblock:ext", "application/x-ext", 100);
        match.size_hint = ext_size(window);
        match.has_size_hint = match.size_hint > 0;
        return match;
    }
    if (u8(window, 1024) == 0x10 && u8(window, 1025) == 0x20 &&
        u8(window, 1026) == 0xF5 && u8(window, 1027) == 0xF2) {
        auto match = make_match("f2fs", FormatCategory::Filesystem, "superblock:f2fs", "application/x-f2fs", 100);
        const auto block_count = le64(window, 1024 + 0x14);
        const auto log_blocksize = u8(window, 1024 + 0x0C);
        if (block_count > 0 && log_blocksize >= 9 && log_blocksize <= 20) {
            match.size_hint = block_count * (std::uint64_t{1} << log_blocksize);
            match.has_size_hint = true;
        }
        return match;
    }
    if (u8(window, 1024) == 0xE2 && u8(window, 1025) == 0xE1 &&
        u8(window, 1026) == 0xF5 && u8(window, 1027) == 0xE0) {
        auto match = make_match("erofs", FormatCategory::Filesystem, "superblock:erofs", "application/x-erofs", 100);
        const auto blocks = le32(window, 1024 + 0x24);
        const auto block_bits = u8(window, 1024 + 0x0C);
        if (blocks > 0 && block_bits >= 9 && block_bits <= 20) {
            match.size_hint = static_cast<std::uint64_t>(blocks) << block_bits;
            match.has_size_hint = true;
        }
        return match;
    }
    if (bytes_are(window, 0x8001, "CD001")) {
        auto match = make_match("iso9660", FormatCategory::Filesystem, "signature:CD001", "application/x-iso9660-image", 100);
        const auto sectors = le32(window, 0x8000 + 80);
        const auto block_size = le16(window, 0x8000 + 128);
        if (sectors > 0 && block_size > 0) {
            match.size_hint = static_cast<std::uint64_t>(sectors) * block_size;
            match.has_size_hint = true;
        }
        return match;
    }
    if (bytes_are(window, 0x10040, "_BHRfS_M")) {
        auto match = make_match("btrfs", FormatCategory::Filesystem, "superblock:_BHRfS_M", "application/x-btrfs", 100);
        const auto total_bytes = le64(window, 0x10040 + 0x70);
        if (total_bytes > 0) {
            match.size_hint = total_bytes;
            match.has_size_hint = true;
        }
        return match;
    }
    if (bytes_are(window, 512, "EFI PART")) {
        auto match = make_match("gpt", FormatCategory::Filesystem, "signature:EFI PART", "application/x-gpt", 90);
        const auto backup_lba = le64(window, 512 + 32);
        if (backup_lba > 0 && backup_lba < (std::numeric_limits<std::uint64_t>::max() / 512)) {
            match.size_hint = (backup_lba + 1) * 512;
            match.has_size_hint = true;
        }
        return match;
    }
    if (bytes_are(window, 54, "FAT12   ") || bytes_are(window, 54, "FAT16   ") ||
        bytes_are(window, 82, "FAT32   ")) {
        return make_match("fat", FormatCategory::Filesystem, "boot-sector:FAT", "application/x-fat", 80);
    }
    if (bytes_are(window, 3, "EXFAT   ")) {
        return make_match("exfat", FormatCategory::Filesystem, "boot-sector:EXFAT", "application/x-exfat", 90);
    }
    if (bytes_are(window, 3, "NTFS    ")) {
        return make_match("ntfs", FormatCategory::Filesystem, "boot-sector:NTFS", "application/x-ntfs", 90);
    }

    if (bytes_are(window, 0, "ANDROID!")) {
        return make_match("android-boot", FormatCategory::Firmware, "signature:ANDROID!", "application/x-android-boot", 100);
    }
    if (u8(window, 0) == 0x3A && u8(window, 1) == 0xFF && u8(window, 2) == 0x26 && u8(window, 3) == 0xED) {
        return make_match("android-sparse", FormatCategory::Firmware, "signature:3aff26ed", "application/x-android-sparse", 100);
    }
    if (u8(window, 0) == 0x27 && u8(window, 1) == 0x05 && u8(window, 2) == 0x19 && u8(window, 3) == 0x56) {
        return make_match("uimage", FormatCategory::Firmware, "signature:27051956", "application/x-uimage", 100);
    }
    if (u8(window, 0) == 0xD0 && u8(window, 1) == 0x0D && u8(window, 2) == 0xFE && u8(window, 3) == 0xED) {
        return make_match("dtb", FormatCategory::Firmware, "signature:d00dfeed", "application/x-dtb", 100);
    }
    if (bytes_are(window, 0, "UBI#") || bytes_are(window, 0, "UBI!")) {
        return make_match("ubi", FormatCategory::Filesystem, "signature:UBI#", "application/x-ubi", 100);
    }
    if (u8(window, 0) == 0x31 && u8(window, 1) == 0x18 && u8(window, 2) == 0x10 && u8(window, 3) == 0x06) {
        return make_match("ubifs", FormatCategory::Filesystem, "superblock:ubifs", "application/x-ubifs", 95);
    }
    if (u8(window, 0) == 0x85 && u8(window, 1) == 0x19 &&
        (le16(window, 2) == 0xE001 || le16(window, 2) == 0xE002 ||
         (le16(window, 2) >= 0x2003 && le16(window, 2) <= 0x2006))) {
        return make_match("jffs2", FormatCategory::Filesystem, "signature:8519", "application/x-jffs2", 40);
    }
    if (u8(window, 0) == 0x7F && u8(window, 1) == 0x45 && u8(window, 2) == 0x4C && u8(window, 3) == 0x46) {
        return make_match("elf", FormatCategory::Executable, "signature:7f454c46", "application/x-elf", 100);
    }
    if (bytes_are(window, 40, "_FVH")) {
        return make_match("uefi-fv", FormatCategory::Firmware, "signature:_FVH", "application/x-uefi-fv", 90);
    }

    return std::nullopt;
}

std::optional<SignatureMatch> detect_signature_at(const ByteSource& source, std::uint64_t offset) {
    if (offset >= source.size()) {
        return std::nullopt;
    }
    const auto length = std::min<std::uint64_t>(kSignatureProbeBytes, source.size() - offset);
    const auto bytes = source.slice(offset, length);
    return detect_signature(bytes);
}

std::optional<SignatureCandidate> find_next_signature(
    const ByteSource& source,
    std::uint64_t begin,
    std::uint64_t end) {
    const auto bounded_end = std::min(end, source.size());
    for (std::uint64_t chunk = begin; chunk < bounded_end; chunk += kScanWindow) {
        const auto chunk_length = std::min<std::uint64_t>(kScanWindow, bounded_end - chunk);
        const auto probe_length = std::min<std::uint64_t>(
            chunk_length + kSignatureProbeBytes, bounded_end - chunk);
        auto bytes = source.slice(chunk, probe_length);
        const auto local_end = static_cast<std::size_t>(chunk_length);
        for (std::size_t at = 0; at < local_end; ++at) {
            const auto absolute = chunk + at;
            auto match = detect_signature(std::span<const std::byte>(bytes).subspan(at));
            if (match.has_value()) {
                return SignatureCandidate{.offset = absolute, .match = std::move(*match)};
            }
        }
    }
    return std::nullopt;
}

std::string format_category_name(FormatCategory category) {
    return to_string(category);
}

} // namespace fwindex
