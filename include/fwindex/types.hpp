#pragma once

#include <cstdint>
#include <optional>
#include <string>
#include <vector>

namespace fwindex {

enum class LayerStatus {
    Ok,
    Identified,
    Partial,
    Failed,
};

enum class FormatCategory {
    Compression,
    Archive,
    Filesystem,
    Firmware,
    Executable,
    Raw,
    Unknown,
};

struct ProvenanceStep {
    std::string layer_id;
    std::uint64_t offset = 0;
    std::uint64_t size = 0;
};

struct SourceLocation {
    std::optional<std::string> parent_layer_id;
    std::uint64_t offset = 0;
    std::uint64_t size = 0;
    std::optional<std::uint64_t> image_offset;
    std::uint64_t anchor_offset = 0;
    std::vector<ProvenanceStep> provenance;
};

struct FormatInfo {
    std::string name = "unknown";
    FormatCategory category = FormatCategory::Unknown;
    bool recognized = false;
    bool readable = false;
    std::string detection = "unknown";
    std::vector<std::string> chain;
    std::string compression;
    std::string mime;
};

struct IndexEntry {
    std::string id;
    std::string layer_id;
    std::string path;
    std::string member_path;
    std::string type = "other";
    std::uint64_t size = 0;
    std::uint64_t offset = 0;
    std::uint64_t data_offset = 0;
    std::uint32_t mode = 0;
    std::int64_t uid = 0;
    std::int64_t gid = 0;
    std::int64_t mtime = 0;
    std::string link;
    SourceLocation source;
};

struct IndexLayer {
    std::string id;
    std::optional<std::string> parent_id;
    std::optional<std::string> container_entry_id;
    std::string path;
    std::uint32_t depth = 0;
    FormatInfo format;
    SourceLocation source;
    LayerStatus status = LayerStatus::Ok;
    std::string error;
    std::vector<std::string> entry_ids;
};

struct IndexSummary {
    std::uint64_t segments = 0;
    std::uint64_t layers = 0;
    std::uint64_t entries = 0;
    std::uint64_t files = 0;
    std::uint64_t directories = 0;
    std::uint64_t links = 0;
    std::uint64_t failed_layers = 0;
    std::uint64_t identified_layers = 0;
    std::uint64_t unrecognized_bytes = 0;
};

struct IndexDocument {
    std::string image_path;
    std::uint64_t image_size = 0;
    std::vector<IndexLayer> layers;
    std::vector<IndexEntry> entries;
    IndexSummary summary;
};

inline const char* to_string(LayerStatus status) {
    switch (status) {
    case LayerStatus::Ok:
        return "ok";
    case LayerStatus::Identified:
        return "identified";
    case LayerStatus::Partial:
        return "partial";
    case LayerStatus::Failed:
        return "failed";
    }
    return "unknown";
}

inline const char* to_string(FormatCategory category) {
    switch (category) {
    case FormatCategory::Compression:
        return "compression";
    case FormatCategory::Archive:
        return "archive";
    case FormatCategory::Filesystem:
        return "filesystem";
    case FormatCategory::Firmware:
        return "firmware";
    case FormatCategory::Executable:
        return "executable";
    case FormatCategory::Raw:
        return "raw";
    case FormatCategory::Unknown:
        return "unknown";
    }
    return "unknown";
}

} // namespace fwindex
