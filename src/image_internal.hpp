#pragma once

#include "fwaudit/image_scan.hpp"

#include <filesystem>
#include <string>
#include <string_view>
#include <vector>

namespace fwaudit::detail {

struct NormalizedPath {
    std::string path;
    bool absolute = false;
    bool traversal = false;
    bool valid = true;
};

NormalizedPath normalize_image_path(std::string_view raw);
std::string file_sha256(const std::filesystem::path& path);
std::string mode_string(std::uint32_t mode);
std::string file_type_name(unsigned filetype);

ImageScan scan_archive(const std::filesystem::path& image,
                       std::string source,
                       std::uint64_t size,
                       std::string image_sha256);

ImageScan scan_directory(const std::filesystem::path& image, std::string source);

void parse_software_inventory(const std::string& path,
                              std::string_view contents,
                              std::vector<Component>& components);
void add_auto_boot_chain(std::vector<Component>& components,
                         std::vector<BootStep>& boot_chain);
void sort_and_deduplicate(ImageScan& scan);

std::string now_utc();
std::string lower_ascii(std::string value);
bool starts_with(std::string_view text, std::string_view prefix);
bool ends_with(std::string_view text, std::string_view suffix);

} // namespace fwaudit::detail
