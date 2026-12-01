#include <cstddef>
#include <cstdint>
#include <span>
#include <string_view>

namespace {

class Reader {
 public:
  explicit Reader(std::span<const std::uint8_t> input) : input_(input) {}

  bool byte(std::uint8_t& value) {
    if (offset_ >= input_.size()) {
      return false;
    }
    value = input_[offset_++];
    return true;
  }

  bool u16(std::uint16_t& value) {
    std::uint8_t high = 0;
    std::uint8_t low = 0;
    if (!byte(high) || !byte(low)) {
      return false;
    }
    value = static_cast<std::uint16_t>(
        (static_cast<std::uint16_t>(high) << 8U) | low);
    return true;
  }

  bool bytes(std::size_t length, std::string_view& value) {
    if (length > input_.size() - offset_) {
      return false;
    }
    value = std::string_view(
        reinterpret_cast<const char*>(input_.data() + offset_), length);
    offset_ += length;
    return true;
  }

 private:
  std::span<const std::uint8_t> input_;
  std::size_t offset_ = 0;
};

std::uint64_t checksum(std::string_view value) {
  std::uint64_t hash = 1469598103934665603ULL;
  for (const auto byte : value) {
    hash ^= static_cast<unsigned char>(byte);
    hash *= 1099511628211ULL;
  }
  return hash;
}

}  // namespace

extern "C" int LLVMFuzzerTestOneInput(const std::uint8_t* data,
                                      std::size_t size) {
  Reader reader(std::span<const std::uint8_t>(data, size));
  std::uint8_t record_count = 0;
  if (!reader.byte(record_count)) {
    return 0;
  }
  std::uint64_t aggregate = 0;
  for (std::uint8_t index = 0; index < record_count; ++index) {
    std::uint16_t length = 0;
    if (!reader.u16(length)) {
      return 0;
    }
    if (static_cast<std::size_t>(length) > size) {
      return 0;
    }
    std::string_view payload;
    if (!reader.bytes(length, payload)) {
      return 0;
    }
    aggregate ^= checksum(payload) + index;
  }
  if (aggregate == 0xffffffffffffffffULL) {
    volatile std::uint64_t sink = aggregate;
    (void)sink;
  }
  (void)FUZZLAB_VERSION;
  return 0;
}
