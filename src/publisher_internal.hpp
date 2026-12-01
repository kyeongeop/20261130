#pragma once

#include "fwaudit/json.hpp"

#include <cstdint>
#include <filesystem>
#include <optional>
#include <string>
#include <vector>

namespace fwaudit::detail {

std::string read_text_file(const std::filesystem::path& path);
void write_new_file(const std::filesystem::path& path,
                    const std::string& contents);
Json read_json_file(const std::filesystem::path& path);

std::optional<std::uint64_t> parse_version_name(const std::string& name);
std::string version_name(std::uint64_t version);
std::vector<std::uint64_t> version_numbers(const std::filesystem::path& directory);

std::string validate_report_id(const std::string& report_id);
Json load_publication(const std::filesystem::path& version_directory);

} // namespace fwaudit::detail
