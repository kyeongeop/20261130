#include "parser.h"

#include <cstdint>
#include <cstdio>
#include <fstream>
#include <iterator>
#include <vector>

int main(int argc, char** argv) {
    if (argc != 2) {
        std::fprintf(stderr, "usage: replay <input-file>\n");
        return 64;
    }

    std::ifstream input(argv[1], std::ios::binary);
    if (!input) {
        std::fprintf(stderr, "replay: cannot open %s\n", argv[1]);
        return 66;
    }

    std::vector<char> bytes((std::istreambuf_iterator<char>(input)),
                            std::istreambuf_iterator<char>());
    volatile int checksum = lab::run_parser(
        reinterpret_cast<const std::uint8_t*>(bytes.data()), bytes.size());
    std::printf("checksum=%d\n", checksum);
    return 0;
}
