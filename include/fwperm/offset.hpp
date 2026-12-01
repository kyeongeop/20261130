#pragma once

#include <cstdint>
#include <filesystem>
#include <string>
#include <vector>

#include "fwperm/types.hpp"

namespace fwperm {

struct OffsetContext {
    bool available = false;
    std::string reason;
    std::string source;
    int64_t header_offset = -1;
    int64_t data_offset = -1;
    int64_t data_size = 0;
    std::string archive_format;
};

OffsetContext resolveOffset(const FileEntry& entry);

std::string hexdump(const std::vector<unsigned char>& bytes,
                    int64_t base_offset);

bool readRawBytes(const std::filesystem::path& image, int64_t offset,
                  size_t length, std::vector<unsigned char>& bytes,
                  std::string& error);

}  // namespace fwperm
