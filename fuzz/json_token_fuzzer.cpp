#include <cstddef>
#include <cstdint>
#include <string>
#include <string_view>

namespace {

// Minimal JSON token scanner used only as a fuzzing target. It intentionally
// keeps no global state so every input is handled independently.
void scanJson(std::string_view input) {
  std::string stringBuffer;
  bool inString = false;
  bool escaped = false;
  int depth = 0;

  for (char ch : input) {
    if (inString) {
      if (escaped) {
        escaped = false;
      } else if (ch == '\\') {
        escaped = true;
      } else if (ch == '"') {
        inString = false;
        stringBuffer.clear();
      } else {
        stringBuffer.push_back(ch);
      }
      continue;
    }

    switch (ch) {
      case '"':
        inString = true;
        break;
      case '{':
      case '[':
        ++depth;
        break;
      case '}':
      case ']':
        if (depth > 0) --depth;
        break;
      default:
        break;
    }
  }
  (void)depth;
}

}  // namespace

extern "C" int LLVMFuzzerTestOneInput(const std::uint8_t* data,
                                      std::size_t size) {
  scanJson(std::string_view(reinterpret_cast<const char*>(data), size));
  return 0;
}
