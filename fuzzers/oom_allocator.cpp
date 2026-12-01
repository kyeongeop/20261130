#include <stddef.h>
#include <stdint.h>

#include <cstdlib>

namespace {

// Allocation-heavy target used to exercise the RSS memory budget. A single
// marker byte triggers a large allocation that crosses a small rss_limit_mb,
// so the OOM path and reproducer retention are deterministic to test.
constexpr size_t kLargeBlockBytes = 150u * 1024u * 1024u;

}  // namespace

extern "C" int LLVMFuzzerTestOneInput(const uint8_t* data, size_t size) {
    if (size > 0 && data[0] == 0x42) {
        volatile char* block =
            static_cast<volatile char*>(std::malloc(kLargeBlockBytes));
        if (block != nullptr) {
            block[0] = 1;
            block[kLargeBlockBytes - 1] = 2;
        }
    }
    return 0;
}
