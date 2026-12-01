#pragma once

#include "firmware_diff/firmware_diff.h"

#include <cstddef>
#include <filesystem>
#include <map>
#include <memory>
#include <string>

namespace firmware_diff::detail {

class ContentReader {
public:
    virtual ~ContentReader() = default;
    virtual std::size_t read(char* data, std::size_t capacity) = 0;
};

class Image {
public:
    virtual ~Image() = default;

    Image(const Image&) = delete;
    Image& operator=(const Image&) = delete;

    [[nodiscard]] virtual const std::map<std::string, EntryMetadata>&
    entries() const = 0;
    [[nodiscard]] virtual std::unique_ptr<ContentReader>
    open_content(const std::string& path) const = 0;

protected:
    Image() = default;
};

std::unique_ptr<Image> open_image(const std::filesystem::path& path);

std::string normalize_entry_path(std::string path);

} // namespace firmware_diff::detail
