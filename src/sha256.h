#pragma once

#include <array>
#include <cstddef>
#include <cstdint>
#include <string>
#include <string_view>

namespace fwctl {

// FIPS 180-4 SHA-256, streaming so firmware images of any size can be hashed
// without being loaded into memory.
class Sha256 {
 public:
  static constexpr std::size_t kDigestSize = 32;

  Sha256();

  void update(const std::uint8_t* data, std::size_t size);
  void update(std::string_view data);

  // Finalises and returns the 32-byte digest; the object is reset afterwards.
  std::array<std::uint8_t, kDigestSize> finish();

  // Convenience helper returning the lower-case hex digest of a file.
  // Returns an empty string if the file cannot be opened.
  static std::string hash_file_hex(const std::string& path);

 private:
  void compress(const std::uint8_t block[64]);
  void reset();

  std::array<std::uint32_t, 8> state_{};
  std::array<std::uint8_t, 64> buffer_{};
  std::size_t buffered_ = 0;
  std::uint64_t total_bits_ = 0;
};

}  // namespace fwctl
