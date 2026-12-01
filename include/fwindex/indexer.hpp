#pragma once

#include "fwindex/bytes.hpp"
#include "fwindex/types.hpp"

#include <cstdint>
#include <filesystem>
#include <string>

namespace fwindex {

struct IndexOptions {
    std::uint32_t max_depth = 16;
    std::uint64_t max_member_bytes = 256ULL * 1024ULL * 1024ULL;
    bool scan_embedded = true;
};

[[nodiscard]] IndexDocument build_index(
    const ByteSource& source,
    std::string image_path,
    const IndexOptions& options = {});

[[nodiscard]] IndexDocument build_index(
    const std::filesystem::path& image,
    const IndexOptions& options = {});

} // namespace fwindex
