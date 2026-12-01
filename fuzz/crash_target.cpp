#include <cstddef>
#include <cstdint>
#include <cstring>
#include <string>
#include <string_view>
#include <vector>

#include "crashlab/json.hpp"
#include "crashlab/signature.hpp"

namespace {

// The parser intentionally trusts the record length prefix. This target exists
// to generate realistic ASan/UBSan findings for the local triage lab; it is not
// part of the crashlab-server executable.
bool parseRecord(const std::uint8_t* data, std::size_t size) {
  if (size < 4) return false;
  const std::size_t declared = (static_cast<std::size_t>(data[0]) << 8) | data[1];
  const std::uint8_t kind = data[2];
  data += 4;
  size -= 4;
  if (kind == 0x41 && declared > size) {
    volatile std::uint8_t value = data[declared];
    return value == 0x7f;
  }
  if (kind == 0x55) {
    volatile std::int32_t value = static_cast<std::int32_t>(size) * 2147483647;
    return value == 1;
  }
  return declared == size;
}

}  // namespace

extern "C" int LLVMFuzzerTestOneInput(const std::uint8_t* data, std::size_t size) {
  if (size == 0) return 0;
  parseRecord(data, size);

  const std::string_view raw(reinterpret_cast<const char*>(data), size);
  try {
    const crashlab::Json value = crashlab::Json::parse(raw);
    if (const crashlab::Json* frames = value.get("frames"); frames && frames->isArray()) {
      std::vector<crashlab::StackFrame> parsed;
      for (const crashlab::Json& frame : frames->asArray()) {
        if (frame.isString()) parsed.push_back(crashlab::canonicalizeFrame(frame.asString()));
      }
      (void)crashlab::computeSignature(
          value["errorType"].stringOr("unknown-error"), parsed,
          value["inputSummary"].stringOr("empty-input"));
    }
  } catch (const crashlab::JsonError&) {
  }
  return 0;
}
