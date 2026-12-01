#include "firmware_diff/firmware_diff.h"

#include <charconv>
#include <cstdint>
#include <exception>
#include <filesystem>
#include <iostream>
#include <stdexcept>
#include <string>
#include <string_view>

namespace {

struct Arguments {
    bool json = false;
    bool help = false;
    firmware_diff::CompareOptions compare{};
    std::filesystem::path old_path;
    std::filesystem::path new_path;
};

void print_usage(std::ostream& out) {
    out << "usage: firmware-diff [options] OLD NEW\n"
        << "\n"
        << "Compare two firmware directories or archives by entry path.\n"
        << "\n"
        << "options:\n"
        << "  --json                 emit a machine-readable JSON report\n"
        << "  --block-size BYTES     content comparison block size (default 65536)\n"
        << "  -h, --help             show this help\n"
        << "\n"
        << "exit status: 0=identical, 1=different, 2=error\n";
}

std::uint64_t parse_size(std::string_view value) {
    std::uint64_t result = 0;
    const auto [end, error] =
        std::from_chars(value.data(), value.data() + value.size(), result);
    if (error != std::errc{} || end != value.data() + value.size() ||
        result == 0) {
        throw std::invalid_argument("invalid byte size: " + std::string(value));
    }
    return result;
}

Arguments parse_arguments(int argc, char** argv) {
    Arguments arguments;
    bool options_done = false;
    for (int index = 1; index < argc; ++index) {
        const std::string_view argument(argv[index]);
        if (!options_done && argument == "--") {
            options_done = true;
            continue;
        }
        if (!options_done && (argument == "-h" || argument == "--help")) {
            arguments.help = true;
            continue;
        }
        if (!options_done && argument == "--json") {
            arguments.json = true;
            continue;
        }
        if (!options_done && argument == "--block-size") {
            if (++index >= argc) {
                throw std::invalid_argument("--block-size requires a value");
            }
            arguments.compare.block_size = parse_size(argv[index]);
            continue;
        }
        if (!options_done && argument.starts_with("--block-size=")) {
            arguments.compare.block_size =
                parse_size(argument.substr(std::string_view("--block-size=")
                                               .size()));
            continue;
        }
        if (!options_done && argument.starts_with('-') && argument != "-") {
            throw std::invalid_argument("unknown option: " +
                                        std::string(argument));
        }
        if (arguments.old_path.empty()) {
            arguments.old_path = std::filesystem::path(argument);
        } else if (arguments.new_path.empty()) {
            arguments.new_path = std::filesystem::path(argument);
        } else {
            throw std::invalid_argument("unexpected argument: " +
                                        std::string(argument));
        }
    }
    if (!arguments.help &&
        (arguments.old_path.empty() || arguments.new_path.empty())) {
        throw std::invalid_argument("OLD and NEW are required");
    }
    return arguments;
}

} // namespace

int main(int argc, char** argv) {
    try {
        const auto arguments = parse_arguments(argc, argv);
        if (arguments.help) {
            print_usage(std::cout);
            return 0;
        }
        const auto result = firmware_diff::compareFirmware(
            arguments.old_path, arguments.new_path, arguments.compare);
        std::cout << (arguments.json ? firmware_diff::render_json(result)
                                     : firmware_diff::render_text(result));
        return result.empty() ? 0 : 1;
    } catch (const std::exception& error) {
        std::cerr << "firmware-diff: " << error.what() << '\n';
        print_usage(std::cerr);
        return 2;
    }
}
