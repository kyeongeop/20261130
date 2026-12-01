#include <cstddef>
#include <cstdint>
#include <limits>
#include <string_view>

namespace {

bool parseDecimal(std::string_view text, std::int64_t& value) {
  if (text.empty()) return false;
  bool negative = false;
  std::size_t index = 0;
  if (text[0] == '-' || text[0] == '+') {
    negative = text[0] == '-';
    index = 1;
  }
  if (index == text.size()) return false;

  std::uint64_t accumulator = 0;
  for (; index < text.size(); ++index) {
    const char ch = text[index];
    if (ch < '0' || ch > '9') return false;
    const std::uint64_t digit = static_cast<std::uint64_t>(ch - '0');
    if (accumulator >
        (std::numeric_limits<std::uint64_t>::max() - digit) / 10) {
      return false;
    }
    accumulator = accumulator * 10 + digit;
  }

  constexpr auto maxPositive =
      static_cast<std::uint64_t>(std::numeric_limits<std::int64_t>::max());
  if (!negative && accumulator > maxPositive) return false;
  if (negative && accumulator > maxPositive + 1) return false;
  value = negative ? -static_cast<std::int64_t>(accumulator)
                   : static_cast<std::int64_t>(accumulator);
  return true;
}

}  // namespace

extern "C" int LLVMFuzzerTestOneInput(const std::uint8_t* data,
                                      std::size_t size) {
  std::string_view text(reinterpret_cast<const char*>(data), size);
  std::int64_t value = 0;
  if (parseDecimal(text, value)) {
    volatile std::int64_t sink = value;
    (void)sink;
  }
  return 0;
}
