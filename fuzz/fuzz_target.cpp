// Fuzz target for the in-repo frame parser.
//
// Frame wire format (deliberately tiny, see README.md):
//   magic "FZEV", one tag byte whose ASCII value is the declared payload
// length ('A' == 65, '0' == 48, ...), then that many payload bytes and
// an optional trailing '\n'.
//
// The parser under test historically allocated the decoded buffer from
// the tag byte instead of the declared payload length. Inputs whose
// payload exceeds that four-byte region therefore write past the heap
// allocation, which AddressSanitizer reports as heap-buffer-overflow.

#include <array>
#include <cstddef>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <vector>

namespace {

constexpr unsigned char kMagic0 = 'F';
constexpr unsigned char kMagic1 = 'Z';
constexpr unsigned char kMagic2 = 'E';
constexpr unsigned char kMagic3 = 'V';

struct DecodedFrame {
    unsigned char tag = 0;
    std::vector<unsigned char> payload;
};

// Returns true when data contains a complete frame header. The output
// parameters describe where the payload starts and how long it is.
bool parse_header(const std::uint8_t* data, std::size_t size,
                  std::size_t& payload_offset,
                  std::size_t& payload_length) {
    // magic(4) + tag/length(1)
    if (size < 5) {
        return false;
    }
    if (data[0] != kMagic0 || data[1] != kMagic1 ||
        data[2] != kMagic2 || data[3] != kMagic3) {
        return false;
    }
    payload_offset = 5;
    payload_length = data[4];
    // BUG (under review): the declared length is trusted without
    // checking payload_offset + payload_length against size. The copy
    // loop below then reads past the input buffer and overflows the
    // fixed four-byte destination when the declared length is large.
    return payload_offset <= size;
}

// Vulnerable decode kept as the review target: the destination is a
// fixed four-byte region instead of being sized from payload_length, so
// payloads longer than four bytes overflow the heap allocation. Do not
// "fix" this in place; the crash is the documented fuzzing finding under
// review.
DecodedFrame decode_vulnerable(const std::uint8_t* data, std::size_t size) {
    DecodedFrame frame;
    std::size_t payload_offset = 0;
    std::size_t payload_length = 0;
    if (!parse_header(data, size, payload_offset, payload_length)) {
        return frame;
    }
    frame.tag = data[4];
    constexpr std::size_t kDecodedCapacity = 4;
    const std::size_t decoded_capacity = kDecodedCapacity;
    frame.payload.resize(decoded_capacity);
    for (std::size_t i = 0; i < payload_length; ++i) {
        frame.payload[i] = data[payload_offset + i];
    }
    return frame;
}

}  // namespace

extern "C" int LLVMFuzzerTestOneInput(const std::uint8_t* data,
                                      std::size_t size) {
    DecodedFrame frame = decode_vulnerable(data, size);
    // Touch the decoded bytes so the optimizer cannot remove the copy.
    volatile unsigned char sink = 0;
    for (unsigned char byte : frame.payload) {
        sink = byte;
    }
    (void)sink;
    return 0;
}

#ifndef FUZZ_TARGET_LIBFUZZER
// Standalone replay entry point used when no libFuzzer runtime is
// available (for example when building with GCC). Reads each path given
// on the command line and feeds it through the same harness.
int main(int argc, char** argv) {
    for (int index = 1; index < argc; ++index) {
        FILE* stream = std::fopen(argv[index], "rb");
        if (stream == nullptr) {
            return 2;
        }
        std::vector<std::uint8_t> input;
        std::array<char, 4096> chunk{};
        while (std::size_t read =
                   std::fread(chunk.data(), 1, chunk.size(), stream)) {
            input.insert(input.end(), chunk.begin(),
                         chunk.begin() +
                             static_cast<std::ptrdiff_t>(read));
            if (read < chunk.size()) {
                break;
            }
        }
        std::fclose(stream);
        LLVMFuzzerTestOneInput(input.data(), input.size());
    }
    return 0;
}
#endif
