#pragma once

#include <array>
#include <cstddef>
#include <cstdint>
#include <string>
#include <string_view>

namespace firmware_diff::detail {

class Sha256 {
public:
    Sha256();

    void update(const void* data, std::size_t size);
    std::string final_hex();
    static std::string hex(std::string_view data);

private:
    void transform(const std::uint8_t block[64]);
    void flush();

    std::array<std::uint32_t, 8> state_;
    std::array<std::uint8_t, 64> buffer_{};
    std::uint64_t byte_count_ = 0;
    std::size_t buffer_size_ = 0;
    bool finished_ = false;
};

} // namespace firmware_diff::detail
