#pragma once

#include <array>
#include <cstddef>
#include <cstdint>
#include <filesystem>
#include <span>
#include <string>

namespace firmware_verifier {

class Sha256 {
 public:
  Sha256();

  void update(std::span<const std::uint8_t> data);
  void update(const void* data, std::size_t size);
  std::array<std::uint8_t, 32> finish();
  std::string finish_hex();

 private:
  void transform(const std::uint8_t* block);

  std::array<std::uint32_t, 8> state_{};
  std::array<std::uint8_t, 64> buffer_{};
  std::uint64_t bit_count_ = 0;
  std::size_t buffer_size_ = 0;
  bool finished_ = false;
};

std::string sha256_hex(std::span<const std::uint8_t> data);
std::string sha256_file_hex(const std::filesystem::path& path);

}  // namespace firmware_verifier
