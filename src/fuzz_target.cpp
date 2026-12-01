#include "parser.h"

#include <cstddef>
#include <cstdint>

extern "C" int LLVMFuzzerTestOneInput(const std::uint8_t* data,
                                      std::size_t size) {
    if (size == 0 || size > (1u << 20)) {
        return 0;
    }
    volatile int checksum = lab::run_parser(data, size);
    (void)checksum;
    return 0;
}
