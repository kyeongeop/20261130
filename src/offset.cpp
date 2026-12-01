#include "fwperm/offset.hpp"

#include <cstdio>
#include <fstream>

namespace fwperm {

OffsetContext resolveOffset(const FileEntry& entry) {
    OffsetContext context;
    context.source = entry.source;
    context.header_offset = entry.header_offset;
    context.data_offset = entry.data_offset;
    context.data_size = static_cast<int64_t>(entry.size);
    context.archive_format = entry.archive_format;

    if (entry.source.empty()) {
        context.reason = "entry comes from a live directory, no image offset";
        return context;
    }
    if (!entry.raw_offset_valid) {
        context.reason =
            "compression/filter makes raw byte offsets non-seekable; "
            "logical offsets recorded but not usable with dd/seek";
        return context;
    }
    if (entry.header_offset < 0) {
        context.reason = "archive backend did not report a header position";
        return context;
    }
    context.available = true;
    return context;
}

bool readRawBytes(const std::filesystem::path& image, int64_t offset,
                  size_t length, std::vector<unsigned char>& bytes,
                  std::string& error) {
    std::ifstream in(image, std::ios::binary);
    if (!in) {
        error = "cannot open image: " + image.string();
        return false;
    }
    in.seekg(offset);
    if (!in) {
        error = "cannot seek to offset " + std::to_string(offset);
        return false;
    }
    bytes.resize(length);
    in.read(reinterpret_cast<char*>(bytes.data()),
            static_cast<std::streamsize>(length));
    const std::streamsize got = in.gcount();
    if (got <= 0) {
        error = "no bytes readable at offset " + std::to_string(offset);
        return false;
    }
    bytes.resize(static_cast<size_t>(got));
    return true;
}

static char printable(unsigned char byte) {
    return (byte >= 0x20 && byte < 0x7f) ? static_cast<char>(byte) : '.';
}

std::string hexdump(const std::vector<unsigned char>& bytes,
                    int64_t base_offset) {
    std::string out;
    char line[80];
    for (size_t row = 0; row < bytes.size(); row += 16) {
        std::snprintf(line, sizeof(line), "%010llx  ",
                      static_cast<long long>(base_offset + row));
        out += line;
        char ascii[17];
        for (size_t col = 0; col < 16; ++col) {
            if (row + col < bytes.size()) {
                const unsigned char byte = bytes[row + col];
                std::snprintf(line, sizeof(line), "%02x ", byte);
                out += line;
                ascii[col] = printable(byte);
            } else {
                out += "   ";
                ascii[col] = ' ';
            }
            if (col == 7) out += ' ';
        }
        ascii[16] = '\0';
        std::snprintf(line, sizeof(line), " |%s|\n", ascii);
        out += line;
    }
    return out;
}

}  // namespace fwperm
