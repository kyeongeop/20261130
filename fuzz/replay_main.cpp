#include <cstddef>
#include <cstdint>
#include <fstream>
#include <iostream>
#include <iterator>
#include <string>

extern "C" int LLVMFuzzerTestOneInput(const std::uint8_t* data, std::size_t size);

int main(int argc, char** argv) {
    if (argc != 2) {
        std::cerr << "Usage: fuzzlab-replay <input-file>\n";
        return 2;
    }

    std::ifstream input{argv[1], std::ios::binary};
    if (!input) {
        std::cerr << "fuzzlab-replay: cannot open " << argv[1] << '\n';
        return 1;
    }
    const std::string bytes{std::istreambuf_iterator<char>(input),
                            std::istreambuf_iterator<char>()};
    const auto* data = reinterpret_cast<const std::uint8_t*>(bytes.data());
    return LLVMFuzzerTestOneInput(data, bytes.size());
}
