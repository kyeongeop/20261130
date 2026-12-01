#include "fwindex/indexer.hpp"
#include "fwindex/json.hpp"

#include <charconv>
#include <cctype>
#include <cstdint>
#include <cstdlib>
#include <fstream>
#include <iostream>
#include <limits>
#include <optional>
#include <stdexcept>
#include <string>
#include <string_view>

namespace {

struct CliOptions {
    std::optional<std::string> image;
    std::optional<std::string> output;
    fwindex::IndexOptions index;
    bool pretty = true;
};

void print_usage(std::ostream& out) {
    out << "fwimage-index - firmware image segmentation, unpacking, and path index\n\n"
        << "Usage:\n"
        << "  fwimage-index index <image> [options]\n"
        << "  fwimage-index <image> [options]\n\n"
        << "Options:\n"
        << "  -o, --output <file>       Write JSON to a file (default: stdout)\n"
        << "  --compact                 Emit compact JSON\n"
        << "  --pretty                  Emit indented JSON (default)\n"
        << "  --max-depth <n>           Maximum nested unpack depth (default: 16)\n"
        << "  --max-member-bytes <n>    Maximum bytes retained per archive member\n"
        << "                            for nested inspection (default: 256 MiB)\n"
        << "  --no-embedded             Disable nested archive inspection\n"
        << "  -h, --help                Show this help\n"
        << "  --version                 Show version\n\n"
        << "The JSON contains a flat layer list with per-layer source offsets and a\n"
        << "path_index mapping virtual paths to entry IDs. A corrupt segment is\n"
        << "reported as a failed layer without aborting the remaining scan.\n";
}

[[nodiscard]] std::uint64_t parse_number(std::string_view text, std::string_view option) {
    std::uint64_t value = 0;
    const auto* begin = text.data();
    const auto* end = text.data() + text.size();
    auto [ptr, error] = std::from_chars(begin, end, value);
    if (error != std::errc{} || ptr != end) {
        throw std::runtime_error("invalid value for " + std::string(option) + ": " + std::string(text));
    }
    return value;
}

[[nodiscard]] std::uint64_t parse_size(std::string_view text, std::string_view option) {
    if (text.empty()) {
        throw std::runtime_error("empty value for " + std::string(option));
    }
    std::uint64_t multiplier = 1;
    const auto suffix = static_cast<char>(std::tolower(static_cast<unsigned char>(text.back())));
    if (suffix == 'k' || suffix == 'm' || suffix == 'g') {
        multiplier = suffix == 'k' ? 1024ULL : suffix == 'm' ? 1024ULL * 1024ULL
                                                             : 1024ULL * 1024ULL * 1024ULL;
        text.remove_suffix(1);
    }
    const auto base = parse_number(text, option);
    if (base > std::numeric_limits<std::uint64_t>::max() / multiplier) {
        throw std::runtime_error("value for " + std::string(option) + " is too large");
    }
    return base * multiplier;
}

[[nodiscard]] CliOptions parse_cli(int argc, char** argv) {
    CliOptions options;
    int index = 1;
    if (index < argc) {
        const std::string_view first = argv[index];
        if (first == "-h" || first == "--help") {
            print_usage(std::cout);
            std::exit(0);
        }
        if (first == "--version") {
            std::cout << "fwimage-index 1.0.0\n";
            std::exit(0);
        }
        if (first == "index" || first == "inspect" || first == "scan" || first == "build") {
            ++index;
        }
    }
    if (index < argc && std::string_view(argv[index]).rfind("--", 0) != 0 &&
        std::string_view(argv[index]).rfind("-", 0) != 0) {
        options.image = argv[index++];
    }

    while (index < argc) {
        std::string_view argument = argv[index++];
        std::optional<std::string_view> inline_value;
        if (const auto equals = argument.find('='); equals != std::string_view::npos) {
            inline_value = argument.substr(equals + 1);
            argument = argument.substr(0, equals);
        }
        const auto take_value = [&](std::string_view option) -> std::string_view {
            if (inline_value.has_value()) {
                return *inline_value;
            }
            if (index >= argc) {
                throw std::runtime_error("missing value for " + std::string(option));
            }
            return argv[index++];
        };
        if (argument == "-h" || argument == "--help") {
            print_usage(std::cout);
            std::exit(0);
        }
        if (argument == "--version") {
            std::cout << "fwimage-index 1.0.0\n";
            std::exit(0);
        }
        if (argument == "-i" || argument == "--image" || argument == "--input") {
            options.image = take_value(argument);
            continue;
        }
        if (argument == "-o" || argument == "--output" || argument == "--out") {
            options.output = take_value(argument);
            continue;
        }
        if (argument == "--pretty") {
            options.pretty = true;
            continue;
        }
        if (argument == "--compact") {
            options.pretty = false;
            continue;
        }
        if (argument == "--no-embedded") {
            options.index.scan_embedded = false;
            options.index.max_depth = 1;
            continue;
        }
        if (argument == "--max-depth") {
            options.index.max_depth = static_cast<std::uint32_t>(
                parse_number(take_value("--max-depth"), "--max-depth"));
            continue;
        }
        if (argument == "--max-member-bytes") {
            options.index.max_member_bytes =
                parse_size(take_value("--max-member-bytes"), "--max-member-bytes");
            continue;
        }
        throw std::runtime_error("unknown option: " + std::string(argument));
    }

    if (!options.image.has_value()) {
        throw std::runtime_error("missing image path");
    }
    return options;
}

} // namespace

int main(int argc, char** argv) {
    try {
        const auto options = parse_cli(argc, argv);
        auto document = fwindex::build_index(*options.image, options.index);
        auto json = fwindex::render_json(document, options.pretty);
        if (options.output.has_value()) {
            std::ofstream output(*options.output, std::ios::binary | std::ios::trunc);
            if (!output) {
                throw std::runtime_error("cannot open output: " + *options.output);
            }
            output.write(json.data(), static_cast<std::streamsize>(json.size()));
            if (!output) {
                throw std::runtime_error("cannot write output: " + *options.output);
            }
        } else {
            std::cout.write(json.data(), static_cast<std::streamsize>(json.size()));
            if (!std::cout) {
                throw std::runtime_error("cannot write JSON to stdout");
            }
        }
        return 0;
    } catch (const std::exception& error) {
        std::cerr << "fwimage-index: " << error.what() << '\n';
        return 2;
    }
}
