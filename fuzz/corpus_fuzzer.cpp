#include "fuzzlab/sha256.hpp"

#include <algorithm>
#include <cstddef>
#include <cstdint>
#include <cstdlib>
#include <fstream>
#include <iostream>
#include <iterator>
#include <span>
#include <string>
#include <vector>

extern "C" int LLVMFuzzerTestOneInput(const std::uint8_t* data,
                                      std::size_t size) {
    const std::span<const std::uint8_t> bytes(data, size);
    const auto expected = fuzzlab::sha256(bytes);

    fuzzlab::Sha256 incremental;
    std::size_t offset = 0;
    std::size_t chunk = 1;
    while (offset < bytes.size()) {
        const std::size_t count =
            std::min(chunk, bytes.size() - offset);
        incremental.update(bytes.subspan(offset, count));
        offset += count;
        chunk = chunk * 2 + 1;
        if (chunk > 8192) {
            chunk = 1;
        }
    }
    if (incremental.finish() != expected) {
        std::abort();
    }
    return 0;
}

#ifdef FUZZLAB_STANDALONE_FUZZER
int main(int argc, char** argv) {
    std::vector<std::uint8_t> bytes;
    if (argc > 1) {
        std::ifstream input(argv[1], std::ios::binary);
        if (!input) {
            std::cerr << "cannot open " << argv[1] << '\n';
            return 1;
        }
        bytes.assign(std::istreambuf_iterator<char>(input),
                     std::istreambuf_iterator<char>());
    } else {
        bytes.assign(std::istreambuf_iterator<char>(std::cin),
                     std::istreambuf_iterator<char>());
    }
    return LLVMFuzzerTestOneInput(bytes.data(), bytes.size());
}
#endif
