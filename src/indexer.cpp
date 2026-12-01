#include "fwindex/indexer.hpp"

#include "fwindex/formats.hpp"

#include <archive.h>
#include <archive_entry.h>

#include <algorithm>
#include <array>
#include <cctype>
#include <cstring>
#include <iomanip>
#include <limits>
#include <memory>
#include <optional>
#include <set>
#include <sstream>
#include <string_view>
#include <utility>
#include <vector>

namespace fwindex {
namespace {

constexpr std::size_t kArchiveBlockSize = 4096;
constexpr std::size_t kMaxScanDepth = 64;

struct ReadState {
    const ByteSource* source = nullptr;
    std::uint64_t position = 0;
    std::uint64_t end = 0;
    std::array<std::byte, kArchiveBlockSize> buffer{};
};

la_ssize_t archive_read_callback(struct archive*, void* opaque, const void** buffer) {
    auto* state = static_cast<ReadState*>(opaque);
    if (state->position >= state->end) {
        *buffer = nullptr;
        return 0;
    }
    const auto count = static_cast<std::size_t>(
        std::min<std::uint64_t>(state->buffer.size(), state->end - state->position));
    const auto got = state->source->read(
        state->position,
        std::span<std::byte>(state->buffer.data(), count));
    if (got == 0) {
        *buffer = nullptr;
        return 0;
    }
    state->position += got;
    *buffer = state->buffer.data();
    return static_cast<la_ssize_t>(got);
}

la_int64_t archive_skip_callback(struct archive*, void* opaque, la_int64_t request) {
    auto* state = static_cast<ReadState*>(opaque);
    if (request <= 0) {
        return 0;
    }
    const auto wanted = static_cast<std::uint64_t>(request);
    const auto available = state->end - state->position;
    const auto skipped = std::min(wanted, available);
    state->position += skipped;
    return static_cast<la_int64_t>(skipped);
}

int archive_close_callback(struct archive*, void*) {
    return ARCHIVE_OK;
}

struct EntryDraft {
    IndexEntry entry;
    std::vector<std::byte> payload;
    bool payload_truncated = false;
};

struct ParseResult {
    FormatInfo format;
    std::uint64_t consumed = 0;
    std::vector<EntryDraft> entries;
    std::vector<std::byte> raw_payload;
    bool opened = false;
    bool reached_eof = false;
    bool failed = false;
    bool partial = false;
    bool compressed = false;
    bool archive_format = false;
    std::string error;
};

[[nodiscard]] std::string lowercase(std::string value) {
    std::transform(value.begin(), value.end(), value.begin(), [](unsigned char ch) {
        return static_cast<char>(std::tolower(ch));
    });
    return value;
}

[[nodiscard]] std::string format_from_bits(int bits) {
    switch (bits & ARCHIVE_FORMAT_BASE_MASK) {
    case ARCHIVE_FORMAT_CPIO:
        return "cpio";
    case ARCHIVE_FORMAT_SHAR:
        return "shar";
    case ARCHIVE_FORMAT_TAR:
        return "tar";
    case ARCHIVE_FORMAT_ISO9660:
        return "iso9660";
    case ARCHIVE_FORMAT_ZIP:
        return "zip";
    case ARCHIVE_FORMAT_EMPTY:
        return "empty";
    case ARCHIVE_FORMAT_AR:
        return "ar";
    case ARCHIVE_FORMAT_MTREE:
        return "mtree";
    case ARCHIVE_FORMAT_RAW:
        return "raw";
    case ARCHIVE_FORMAT_XAR:
        return "xar";
    case ARCHIVE_FORMAT_LHA:
        return "lha";
    case ARCHIVE_FORMAT_CAB:
        return "cab";
    case ARCHIVE_FORMAT_RAR:
        return "rar";
    case ARCHIVE_FORMAT_RAR_V5:
        return "rar5";
    case ARCHIVE_FORMAT_7ZIP:
        return "7zip";
    case ARCHIVE_FORMAT_WARC:
        return "warc";
    default:
        return "archive";
    }
}

[[nodiscard]] std::string mime_for_format(std::string_view name) {
    if (name == "tar") {
        return "application/x-tar";
    }
    if (name == "cpio") {
        return "application/x-cpio";
    }
    if (name == "zip") {
        return "application/zip";
    }
    if (name == "7zip") {
        return "application/x-7z-compressed";
    }
    if (name == "rar" || name == "rar5") {
        return "application/vnd.rar";
    }
    if (name == "iso9660") {
        return "application/x-iso9660-image";
    }
    if (name == "ar") {
        return "application/x-ar";
    }
    return "application/octet-stream";
}

[[nodiscard]] bool is_compression_filter(int code) {
    return code != ARCHIVE_FILTER_NONE;
}

void collect_libarchive_format(struct archive* handle, ParseResult& result) {
    const auto filter_count = archive_filter_count(handle);
    for (int index = 0; index < filter_count; ++index) {
        const auto code = archive_filter_code(handle, index);
        const auto* name = archive_filter_name(handle, index);
        if (!is_compression_filter(code) || name == nullptr) {
            continue;
        }
        auto normalized = lowercase(name);
        if (normalized == "none" || normalized == "program") {
            continue;
        }
        if (std::find(result.format.chain.begin(), result.format.chain.end(), normalized) ==
            result.format.chain.end()) {
            result.format.chain.push_back(normalized);
            if (result.format.compression.empty()) {
                result.format.compression = normalized;
            }
            result.compressed = true;
        }
    }

    const auto bits = archive_format(handle);
    if (bits != 0) {
        auto name = format_from_bits(bits);
        const bool empty_archive =
            name == "empty" && result.format.category == FormatCategory::Archive;
        result.archive_format = (name != "raw" && name != "empty") || empty_archive;
        if (!result.archive_format && result.format.name.empty()) {
            name = result.format.name;
        }
        if (name != result.format.name && name != "raw" && name != "empty") {
            result.format.chain.push_back(name);
        }
        if (name != "raw" && name != "empty") {
            result.format.name = name;
            result.format.mime = mime_for_format(name);
            result.format.category = name == "iso9660" ? FormatCategory::Filesystem
                                                       : FormatCategory::Archive;
        }
        result.format.recognized = true;
        result.format.readable = result.archive_format || result.compressed;
        if (result.format.detection.empty() || result.format.detection == "unknown") {
            result.format.detection = "libarchive";
        }
    }
}

[[nodiscard]] std::string normalize_member_path(std::string path) {
    std::replace(path.begin(), path.end(), '\\', '/');
    while (!path.empty() && path.front() == '/') {
        path.erase(path.begin());
    }
    std::vector<std::string> parts;
    std::size_t begin = 0;
    while (begin <= path.size()) {
        const auto end = path.find('/', begin);
        const auto part = path.substr(begin, end == std::string::npos ? std::string::npos : end - begin);
        if (!part.empty() && part != ".") {
            if (part == "..") {
                if (!parts.empty()) {
                    parts.pop_back();
                }
            } else {
                parts.push_back(part);
            }
        }
        if (end == std::string::npos) {
            break;
        }
        begin = end + 1;
    }
    std::string normalized;
    for (const auto& part : parts) {
        if (!normalized.empty()) {
            normalized.push_back('/');
        }
        normalized += part;
    }
    return normalized;
}

[[nodiscard]] std::string join_path(const std::string& mount, const std::string& member) {
    if (member.empty()) {
        return mount;
    }
    if (mount.empty() || mount == "/") {
        return "/" + member;
    }
    if (mount.back() == '/') {
        return mount + member;
    }
    return mount + "/" + member;
}

[[nodiscard]] std::string hex_offset(std::uint64_t offset) {
    std::ostringstream out;
    out << "0x" << std::hex << std::setw(8) << std::setfill('0') << offset;
    return out.str();
}

[[nodiscard]] std::string entry_type(mode_t mode) {
    switch (mode & AE_IFMT) {
    case AE_IFREG:
        return "file";
    case AE_IFDIR:
        return "directory";
    case AE_IFLNK:
        return "symlink";
    case AE_IFCHR:
        return "character-device";
    case AE_IFBLK:
        return "block-device";
    case AE_IFIFO:
        return "fifo";
    case AE_IFSOCK:
        return "socket";
    default:
        return "other";
    }
}

[[nodiscard]] std::uint64_t stream_position(struct archive* handle) {
    const auto value = archive_filter_bytes(handle, 0);
    return value > 0 ? static_cast<std::uint64_t>(value) : 0;
}

[[nodiscard]] std::uint64_t raw_position(struct archive* handle) {
    const auto value = archive_filter_bytes(handle, -1);
    return value > 0 ? static_cast<std::uint64_t>(value) : 0;
}

[[nodiscard]] std::uint16_t read_le16(std::span<const std::byte> bytes, std::size_t offset) {
    if (offset + 2 > bytes.size()) {
        return 0;
    }
    return static_cast<std::uint16_t>(std::to_integer<std::uint8_t>(bytes[offset])) |
           static_cast<std::uint16_t>(
               std::to_integer<std::uint8_t>(bytes[offset + 1]) << 8U);
}

[[nodiscard]] std::uint32_t read_le32(std::span<const std::byte> bytes, std::size_t offset) {
    if (offset + 4 > bytes.size()) {
        return 0;
    }
    return static_cast<std::uint32_t>(std::to_integer<std::uint8_t>(bytes[offset])) |
           (static_cast<std::uint32_t>(std::to_integer<std::uint8_t>(bytes[offset + 1])) << 8U) |
           (static_cast<std::uint32_t>(std::to_integer<std::uint8_t>(bytes[offset + 2])) << 16U) |
           (static_cast<std::uint32_t>(std::to_integer<std::uint8_t>(bytes[offset + 3])) << 24U);
}

[[nodiscard]] std::optional<std::uint64_t> find_zip_span(
    const ByteSource& source,
    std::uint64_t begin,
    std::uint64_t end) {
    constexpr std::size_t kChunk = 64 * 1024;
    constexpr std::size_t kOverlap = 22;
    if (end <= begin) {
        return std::nullopt;
    }
    for (std::uint64_t chunk = begin; chunk < end; chunk += kChunk - kOverlap) {
        const auto length = std::min<std::uint64_t>(kChunk, end - chunk);
        auto bytes = source.slice(chunk, length);
        for (std::size_t offset = 0; offset + 22 <= bytes.size(); ++offset) {
            if (std::to_integer<std::uint8_t>(bytes[offset]) != 'P' ||
                std::to_integer<std::uint8_t>(bytes[offset + 1]) != 'K' ||
                std::to_integer<std::uint8_t>(bytes[offset + 2]) != 0x05 ||
                std::to_integer<std::uint8_t>(bytes[offset + 3]) != 0x06) {
                continue;
            }
            const auto local_position = chunk + offset - begin;
            const auto directory_size = read_le32(bytes, offset + 12);
            const auto directory_offset = read_le32(bytes, offset + 16);
            const auto comment_size = read_le16(bytes, offset + 20);
            if (directory_size == 0xFFFFFFFFU || directory_offset == 0xFFFFFFFFU) {
                continue;
            }
            if (static_cast<std::uint64_t>(directory_size) + directory_offset != local_position) {
                continue;
            }
            const auto total = local_position + 22 + comment_size;
            if (total <= end - begin) {
                return total;
            }
        }
        if (chunk + length >= end) {
            break;
        }
    }
    return std::nullopt;
}

[[nodiscard]] ParseResult read_archive(
    const ByteSource& source,
    std::uint64_t start,
    std::uint64_t limit,
    const SignatureMatch* signature,
    const IndexOptions& options) {
    ParseResult result;
    if (signature != nullptr) {
        result.format.name = signature->name;
        result.format.category = signature->category;
        result.format.recognized = signature->category != FormatCategory::Unknown;
        result.format.detection = signature->detection;
        result.format.mime = signature->mime;
    }

    auto* handle = archive_read_new();
    if (handle == nullptr) {
        result.failed = true;
        result.error = "libarchive: cannot allocate reader";
        return result;
    }

    archive_read_support_filter_all(handle);
    archive_read_support_format_all(handle);
    archive_read_support_format_raw(handle);

    ReadState state{
        .source = &source,
        .position = start,
        .end = std::min(source.size(), start + limit),
    };

    const auto open_rc = archive_read_open2(
        handle,
        &state,
        nullptr,
        archive_read_callback,
        archive_skip_callback,
        archive_close_callback);
    if (open_rc != ARCHIVE_OK) {
        result.failed = true;
        const auto* error = archive_error_string(handle);
        result.error = error != nullptr ? error : "libarchive: open failed";
        archive_read_free(handle);
        return result;
    }
    result.opened = true;

    archive_entry* raw_entry = nullptr;
    int header_rc = ARCHIVE_OK;
    bool first_header = true;
    while (true) {
        const auto header_offset = stream_position(handle);
        header_rc = archive_read_next_header(handle, &raw_entry);
        if (header_rc == ARCHIVE_EOF) {
            if (first_header && result.format.category == FormatCategory::Archive) {
                collect_libarchive_format(handle, result);
            }
            result.reached_eof = true;
            break;
        }
        if (header_rc != ARCHIVE_OK && header_rc != ARCHIVE_WARN) {
            result.failed = true;
            const auto* error = archive_error_string(handle);
            result.error = error != nullptr ? error : "libarchive: header read failed";
            break;
        }
        if (header_rc == ARCHIVE_WARN) {
            result.partial = true;
            const auto* error = archive_error_string(handle);
            if (error != nullptr) {
                result.error = error;
            }
        }
        if (first_header) {
            collect_libarchive_format(handle, result);
            first_header = false;
        } else if (result.format.chain.empty()) {
            collect_libarchive_format(handle, result);
        }

        const auto data_offset = stream_position(handle);
        const auto mode = archive_entry_mode(raw_entry);
        const auto type = entry_type(mode);
        const auto* raw_path = archive_entry_pathname(raw_entry);
        auto member_path = normalize_member_path(raw_path != nullptr ? raw_path : "");
        const auto declared_size = archive_entry_size(raw_entry);
        const bool collect_payload = !result.archive_format || type == "file";

        EntryDraft draft;
        draft.entry.member_path = member_path;
        draft.entry.type = type;
        draft.entry.size = declared_size > 0 ? static_cast<std::uint64_t>(declared_size) : 0;
        draft.entry.offset = header_offset;
        draft.entry.data_offset = data_offset;
        draft.entry.mode = static_cast<std::uint32_t>(mode);
        draft.entry.uid = archive_entry_uid(raw_entry);
        draft.entry.gid = archive_entry_gid(raw_entry);
        draft.entry.mtime = static_cast<std::int64_t>(archive_entry_mtime(raw_entry));
        const auto* link = archive_entry_symlink(raw_entry);
        if (link == nullptr) {
            link = archive_entry_hardlink(raw_entry);
        }
        if (link != nullptr) {
            draft.entry.link = link;
        }

        std::uint64_t data_bytes = 0;
        bool data_failed = false;
        const void* block = nullptr;
        std::size_t block_size = 0;
        la_int64_t block_offset = 0;
        int data_rc = ARCHIVE_OK;
        while ((data_rc = archive_read_data_block(handle, &block, &block_size, &block_offset)) ==
               ARCHIVE_OK) {
            data_bytes += block_size;
            if (collect_payload && !draft.payload_truncated && block_size > 0) {
                const auto current = draft.payload.size();
                if (current + block_size > options.max_member_bytes) {
                    draft.payload.clear();
                    draft.payload.shrink_to_fit();
                    draft.payload_truncated = true;
                } else {
                    const auto* begin = static_cast<const std::byte*>(block);
                    draft.payload.insert(draft.payload.end(), begin, begin + block_size);
                }
            }
        }
        if (data_rc != ARCHIVE_EOF) {
            data_failed = true;
            result.partial = true;
            const auto* error = archive_error_string(handle);
            if (error != nullptr) {
                result.error = error;
            }
        }
        if (draft.entry.size == 0 && data_bytes > 0) {
            draft.entry.size = data_bytes;
        }

        if (!result.archive_format) {
            if (!draft.payload_truncated) {
                result.raw_payload = std::move(draft.payload);
            }
        } else if (!member_path.empty()) {
            result.entries.push_back(std::move(draft));
        }

        if (data_failed) {
            result.failed = true;
            break;
        }
    }

    result.consumed = raw_position(handle);
    if (result.consumed == 0 && result.failed) {
        result.consumed = std::min(limit, std::max<std::uint64_t>(state.position - start, 1));
    }

    if (!result.archive_format && result.compressed) {
        result.format.category = FormatCategory::Compression;
        result.format.recognized = true;
        result.format.readable = true;
        if (result.format.name.empty() || result.format.name == "unknown") {
            result.format.name = result.format.compression;
            result.format.mime = mime_for_format(result.format.name);
        }
    } else if (!result.archive_format && result.format.category == FormatCategory::Filesystem) {
        result.format.readable = false;
    }

    if (result.format.chain.empty() && !result.format.name.empty() &&
        result.format.name != "unknown") {
        result.format.chain.push_back(result.format.name);
    }
    if (result.format.compression.empty() && result.compressed && !result.format.chain.empty()) {
        result.format.compression = result.format.chain.front();
    }

    archive_read_free(handle);
    return result;
}

struct SequenceContext {
    std::optional<std::string> parent_layer_id;
    std::optional<std::string> container_entry_id;
    std::string mount_path = "/";
    std::uint32_t depth = 0;
    std::uint64_t decoded_base = 0;
    std::uint64_t anchor_offset = 0;
    std::optional<std::uint64_t> image_base;
    std::vector<ProvenanceStep> provenance;
    bool root_sequence = true;
};

class IndexBuilder {
public:
    IndexBuilder(const ByteSource& source, std::string image_path, IndexOptions options)
        : source_(source),
          options_(options) {
        document_.image_path = std::move(image_path);
        document_.image_size = source.size();
    }

    [[nodiscard]] IndexDocument run() {
        SequenceContext root;
        root.mount_path = "/";
        root.image_base = 0;
        root.root_sequence = true;
        index_sequence(source_, 0, source_.size(), root);
        document_.summary.layers = document_.layers.size();
        document_.summary.entries = document_.entries.size();
        return std::move(document_);
    }

private:
    [[nodiscard]] std::string add_layer(IndexLayer layer) {
        layer.id = "L" + padded_id(++layer_sequence_);
        if (!layer.parent_id.has_value()) {
            ++document_.summary.segments;
        }
        if (layer.status == LayerStatus::Failed) {
            ++document_.summary.failed_layers;
        }
        if (layer.status == LayerStatus::Identified) {
            ++document_.summary.identified_layers;
        }
        const auto id = layer.id;
        document_.layers.push_back(std::move(layer));
        return id;
    }

    [[nodiscard]] std::string add_entry(IndexEntry entry) {
        entry.id = "E" + padded_id(++entry_sequence_);
        switch (entry.type == "directory" ? 1 : entry.type == "file" ? 2
                                              : entry.type == "symlink" ? 3
                                                                        : 4) {
        case 1:
            ++document_.summary.directories;
            break;
        case 2:
            ++document_.summary.files;
            break;
        case 3:
            ++document_.summary.links;
            break;
        default:
            break;
        }
        const auto id = entry.id;
        document_.entries.push_back(std::move(entry));
        return id;
    }

    [[nodiscard]] static std::string padded_id(std::uint64_t value) {
        std::ostringstream out;
        out << std::setw(6) << std::setfill('0') << value;
        return out.str();
    }

    void index_sequence(
        const ByteSource& source,
        std::uint64_t begin,
        std::uint64_t end,
        const SequenceContext& context) {
        if (context.depth > kMaxScanDepth) {
            return;
        }
        std::uint64_t cursor = begin;
        bool first_segment = true;
        while (cursor < end) {
            auto candidate = find_next_signature(source, cursor, end);
            if (!candidate.has_value()) {
                document_.summary.unrecognized_bytes += end - cursor;
                break;
            }
            if (candidate->offset > cursor) {
                document_.summary.unrecognized_bytes += candidate->offset - cursor;
            }
            const auto next_candidate = find_next_signature(source, candidate->offset + 1, end);
            const auto next_offset = next_candidate.has_value() ? next_candidate->offset : end;
            const auto segment_end = index_segment(
                source,
                candidate->offset,
                end,
                next_offset,
                context,
                first_segment);
            first_segment = false;
            if (segment_end <= candidate->offset) {
                cursor = candidate->offset + 1;
            } else {
                cursor = segment_end;
            }
        }
    }

    [[nodiscard]] std::uint64_t index_segment(
        const ByteSource& source,
        std::uint64_t offset,
        std::uint64_t sequence_end,
        std::uint64_t next_candidate,
        const SequenceContext& context,
        bool first_segment) {
        auto signature = detect_signature_at(source, offset);
        if (!signature.has_value()) {
            return offset + 1;
        }

        auto parsed = read_archive(
            source,
            offset,
            sequence_end - offset,
            &*signature,
            options_);

        if (parsed.compressed && parsed.consumed > 1) {
            const auto compressed_end = std::min(sequence_end, offset + parsed.consumed);
            auto embedded = find_next_signature(source, offset + 1, compressed_end);
            if (embedded.has_value()) {
                auto bounded = read_archive(
                    source,
                    offset,
                    embedded->offset - offset,
                    &*signature,
                    options_);
                if (bounded.opened && !bounded.failed) {
                    parsed = std::move(bounded);
                }
            }
        }

        std::optional<std::uint64_t> zip_span;
        if (signature->name == "zip" || parsed.format.name == "zip") {
            zip_span = find_zip_span(source, offset, sequence_end);
        }

        std::uint64_t segment_size = 0;
        if (zip_span.has_value() && *zip_span > 0) {
            segment_size = std::min(*zip_span, sequence_end - offset);
        } else if (signature->category == FormatCategory::Filesystem && signature->has_size_hint) {
            segment_size = std::min(signature->size_hint, sequence_end - offset);
        } else if (parsed.failed) {
            segment_size = next_candidate > offset ? next_candidate - offset : sequence_end - offset;
        } else if (parsed.consumed > 0) {
            segment_size = std::min(parsed.consumed, sequence_end - offset);
        } else if (signature->has_size_hint) {
            segment_size = std::min(signature->size_hint, sequence_end - offset);
        } else {
            segment_size = next_candidate > offset ? next_candidate - offset : sequence_end - offset;
        }
        if (segment_size == 0) {
            segment_size = 1;
        }
        const auto segment_end = std::min(sequence_end, offset + segment_size);

        std::string layer_path;
        if (context.root_sequence) {
            layer_path = first_segment ? "/" : "/@" + hex_offset(offset);
        } else if (offset == 0) {
            layer_path = context.mount_path;
        } else {
            layer_path = context.mount_path + "@" + hex_offset(offset);
        }

        SourceLocation layer_source;
        layer_source.parent_layer_id = context.parent_layer_id;
        layer_source.offset = context.decoded_base + offset;
        layer_source.size = segment_size;
        if (context.image_base.has_value() &&
            *context.image_base <= std::numeric_limits<std::uint64_t>::max() - offset) {
            layer_source.image_offset = *context.image_base + offset;
        }
        layer_source.anchor_offset = context.root_sequence ? offset : context.anchor_offset;
        layer_source.provenance = context.provenance;

        IndexLayer layer;
        layer.parent_id = context.parent_layer_id;
        layer.container_entry_id = context.container_entry_id;
        layer.path = layer_path;
        layer.depth = context.depth;
        layer.format = parsed.format;
        layer.source = std::move(layer_source);
        if (parsed.failed) {
            layer.status = LayerStatus::Failed;
            layer.error = parsed.error.empty() ? "archive parser rejected segment" : parsed.error;
        } else if (parsed.partial) {
            layer.status = LayerStatus::Partial;
            layer.error = parsed.error;
        } else if (!parsed.format.readable &&
                   parsed.format.category != FormatCategory::Compression) {
            layer.status = LayerStatus::Identified;
            layer.error = "format identified; path enumeration is not available";
        } else {
            layer.status = LayerStatus::Ok;
        }

        const auto layer_id = add_layer(std::move(layer));
        auto& stored_layer = document_.layers.back();
        stored_layer.source.provenance.push_back(ProvenanceStep{
            .layer_id = layer_id,
            .offset = stored_layer.source.offset,
            .size = stored_layer.source.size,
        });
        const auto layer_path_value = stored_layer.path;
        const auto layer_provenance = stored_layer.source.provenance;
        const auto layer_anchor = stored_layer.source.anchor_offset;
        const auto layer_image_offset = stored_layer.source.image_offset;
        const bool layer_is_compressed = !stored_layer.format.compression.empty();

        struct NestedPayload {
            std::vector<std::byte> bytes;
            std::optional<std::string> entry_id;
            std::uint64_t decoded_base = 0;
            std::optional<std::uint64_t> image_base;
            std::string mount_path;
        };
        std::vector<NestedPayload> nested;

        for (auto& draft : parsed.entries) {
            auto& entry = draft.entry;
            const auto entry_data_offset = entry.data_offset;
            entry.layer_id = layer_id;
            entry.path = join_path(layer_path_value, entry.member_path);
            entry.source.parent_layer_id = layer_id;
            entry.source.offset = entry.offset;
            entry.source.size = entry.size;
            entry.source.anchor_offset = layer_anchor;
            if (layer_image_offset.has_value() && !layer_is_compressed &&
                entry.data_offset <=
                    std::numeric_limits<std::uint64_t>::max() - *layer_image_offset) {
                entry.source.image_offset = *layer_image_offset + entry.data_offset;
            }
            entry.source.provenance = layer_provenance;
            entry.source.provenance.push_back(ProvenanceStep{
                .layer_id = layer_id,
                .offset = entry.offset,
                .size = entry.size,
            });
            const auto entry_path = entry.path;
            const auto entry_id = add_entry(std::move(entry));
            stored_layer.entry_ids.push_back(entry_id);
            if (options_.scan_embedded && !draft.payload.empty() && !draft.payload_truncated &&
                context.depth < options_.max_depth) {
                std::optional<std::uint64_t> child_image_base;
                if (layer_image_offset.has_value() && !layer_is_compressed &&
                    entry_data_offset <=
                        std::numeric_limits<std::uint64_t>::max() - *layer_image_offset) {
                    child_image_base = *layer_image_offset + entry_data_offset;
                }
                nested.push_back(NestedPayload{
                    .bytes = std::move(draft.payload),
                    .entry_id = entry_id,
                    .decoded_base = entry_data_offset,
                    .image_base = child_image_base,
                    .mount_path = entry_path,
                });
            }
        }

        if (options_.scan_embedded && parsed.compressed && !parsed.raw_payload.empty() &&
            context.depth < options_.max_depth) {
            nested.push_back(NestedPayload{
                .bytes = std::move(parsed.raw_payload),
                .entry_id = std::nullopt,
                .decoded_base = 0,
                .image_base = std::nullopt,
                .mount_path = layer_path_value,
            });
        }

        for (auto& payload : nested) {
            if (payload.bytes.empty()) {
                continue;
            }
            auto memory = std::make_shared<MemoryByteSource>(std::move(payload.bytes));
            if (!find_next_signature(*memory, 0, memory->size()).has_value()) {
                continue;
            }
            SequenceContext child;
            child.parent_layer_id = layer_id;
            child.container_entry_id = payload.entry_id;
            child.mount_path = payload.mount_path;
            child.depth = context.depth + 1;
            child.decoded_base = payload.decoded_base;
            child.anchor_offset = layer_anchor;
            child.image_base = payload.image_base;
            child.provenance = layer_provenance;
            child.root_sequence = false;
            index_sequence(*memory, 0, memory->size(), child);
        }

        return segment_end;
    }

    const ByteSource& source_;
    IndexOptions options_;
    IndexDocument document_;
    std::uint64_t layer_sequence_ = 0;
    std::uint64_t entry_sequence_ = 0;
};

} // namespace

IndexDocument build_index(
    const ByteSource& source,
    std::string image_path,
    const IndexOptions& options) {
    return IndexBuilder(source, std::move(image_path), options).run();
}

IndexDocument build_index(const std::filesystem::path& image, const IndexOptions& options) {
    FileByteSource source(image);
    return build_index(source, image.string(), options);
}

} // namespace fwindex
