#pragma once

#include <cstdint>
#include <filesystem>
#include <span>
#include <string>

namespace fuzzlab {

std::string sha256_hex(std::span<const std::uint8_t> bytes);
std::string sha256_file(const std::filesystem::path& path);

}  // namespace fuzzlab

