#pragma once

#include <array>
#include <cstddef>
#include <cstdint>
#include <string>
#include <string_view>

namespace fuzz_evidence {

// Streaming SHA-256 implementation (FIPS 180-4). Only the C++ standard
// library is used so the exporter has no third-party dependencies.
class Sha256 {
public:
    Sha256();

    void update(const std::uint8_t* data, std::size_t length);
    void update(std::string_view data);

    // Returns the 32-byte digest and resets the hasher state.
    std::array<std::uint8_t, 32> finish();

private:
    void compress_block(const std::uint8_t* block);

    std::array<std::uint32_t, 8> state_{};
    std::array<std::uint8_t, 64> buffer_{};
    std::size_t buffer_length_ = 0;
    std::uint64_t total_length_ = 0;
};

std::array<std::uint8_t, 32> sha256_bytes(std::string_view data);
std::string sha256_hex(std::string_view data);
std::string to_hex(const std::array<std::uint8_t, 32>& digest);

}  // namespace fuzz_evidence
