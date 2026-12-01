#include <stddef.h>
#include <stdint.h>

#include <cstring>
#include <vector>

namespace {

// Small length-prefixed message parser used as the sanitizer demonstration
// target. The frame layout is:
//   magic[2] = "MB", uint16 header_len, payload[header_len], uint8 tag
// The parser contains a deliberate bounds bug reachable only after the
// fuzzer learns the framing, exercising coverage guidance before the crash.
struct Message {
    std::vector<uint8_t> payload;
    uint8_t tag = 0;
};

bool parse_message(const uint8_t* data, size_t size) {
    if (size < 5) return false;
    if (data[0] != 'M' || data[1] != 'B') return false;

    uint16_t header_len =
        static_cast<uint16_t>(data[2] | (static_cast<uint16_t>(data[3]) << 8));
    if (header_len == 0 || header_len > 4096) return false;
    size_t expected = 4u + header_len + 1u;
    if (size < expected) return false;

    Message message;
    message.payload.assign(data + 4, data + 4 + header_len);
    message.tag = data[4 + header_len];

    switch (message.tag) {
        case 0x01:
            return message.payload.size() == 4;
        case 0x02:
            return message.payload.front() == message.payload.back();
        case 0x03: {
            // Deliberate off-by-one: the check accepts header_len == 8 but
            // indexes slot 8. ASan reports a heap-buffer-overflow.
            if (message.payload.size() == 8) {
                volatile uint8_t sentinel = message.payload[8];
                return sentinel == 0xFF;
            }
            return false;
        }
        default:
            return false;
    }
}

}  // namespace

extern "C" int LLVMFuzzerTestOneInput(const uint8_t* data, size_t size) {
    parse_message(data, size);
    return 0;
}
