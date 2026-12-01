#include <charconv>
#include <cstddef>
#include <cstdint>
#include <cstdlib>
#include <cstring>
#include <limits>
#include <optional>
#include <string_view>
#include <system_error>

namespace {

std::uint64_t g_seed = 0;
volatile std::uint8_t g_sink = 0;

std::optional<std::uint64_t> parse_seed(std::string_view text) {
  std::uint64_t value = 0;
  const auto result =
      std::from_chars(text.data(), text.data() + text.size(), value);
  if (text.empty() || result.ec != std::errc{} ||
      result.ptr != text.data() + text.size()) {
    return std::nullopt;
  }
  return value;
}

std::uint64_t mix(std::uint64_t value) {
  value += 0x9e3779b97f4a7c15ULL;
  value = (value ^ (value >> 30U)) * 0xbf58476d1ce4e5b9ULL;
  value = (value ^ (value >> 27U)) * 0x94d049bb133111ebULL;
  return value ^ (value >> 31U);
}

bool starts_with(const std::uint8_t* data, std::size_t size,
                 std::string_view prefix) {
  return size >= prefix.size() &&
         std::memcmp(data, prefix.data(), prefix.size()) == 0;
}

}  // namespace

extern "C" int LLVMFuzzerInitialize(int* argc, char*** argv) {
  if (const char* environment_seed = std::getenv("FUZZLAB_SEED")) {
    if (const auto parsed = parse_seed(environment_seed)) {
      g_seed = *parsed;
    }
  }
  if (argc != nullptr && argv != nullptr && *argv != nullptr) {
    for (int index = 1; index < *argc; ++index) {
      const std::string_view argument((*argv)[index]);
      if (argument.rfind("-seed=", 0) == 0) {
        if (const auto parsed = parse_seed(argument.substr(6))) {
          g_seed = *parsed;
        }
      }
    }
  }
  return 0;
}

extern "C" int LLVMFuzzerTestOneInput(const std::uint8_t* data,
                                      std::size_t size) {
  if (size >= 4 && starts_with(data, size, "BOOM")) {
    auto* buffer = new std::uint8_t[4]{};
    g_sink = buffer[8];
    delete[] buffer;
  }

  if (size >= 5 && starts_with(data, size, "OVER")) {
    std::int32_t value = std::numeric_limits<std::int32_t>::max();
    value += static_cast<std::int32_t>(data[4] & 1U);
    g_sink = static_cast<std::uint8_t>(value);
  }

  std::uint64_t fingerprint = g_seed ^ static_cast<std::uint64_t>(size);
  for (std::size_t index = 0; index < size; ++index) {
    fingerprint = mix(fingerprint ^ data[index]);
  }
  g_sink ^= static_cast<std::uint8_t>(fingerprint);
  return 0;
}

