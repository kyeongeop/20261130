#include <cstring>
#include <filesystem>
#include <fstream>
#include <iostream>
#include <string>

#include "fwcidx/report.hpp"
#include "fwcidx/scanner.hpp"

namespace {

void printUsage(const char* executable) {
    std::cerr
        << "Usage: " << executable
        << " [options] <firmware-file-or-directory>\n\n"
        << "Build an embedded credential index for a firmware image, an "
           "archive or a\n"
           "source tree. Secret values are masked unless --reveal is given.\n\n"
        << "Options:\n"
        << "  -o, --output <file>   Write the report to a file instead of "
           "stdout.\n"
        << "  -f, --format <fmt>    json (default) or text.\n"
        << "      --reveal          Include full secret values (off by "
           "default).\n"
        << "      --no-entropy      Disable the high-entropy string "
           "heuristic.\n"
        << "      --max-file <mb>   Per-file size limit in MiB (default 16).\n"
        << "  -h, --help            Show this help text.\n";
}

bool parseSizeT(const std::string& text, std::size_t& target) {
    try {
        std::size_t consumed = 0;
        const unsigned long long value = std::stoull(text, &consumed);
        if (consumed != text.size()) {
            return false;
        }
        target = static_cast<std::size_t>(value);
        return true;
    } catch (...) {
        return false;
    }
}

} // namespace

int main(int argc, char** argv) {
    std::string inputPath;
    std::string outputPath;
    std::string format = "json";
    fwcidx::ScanOptions options;

    for (int i = 1; i < argc; ++i) {
        const std::string arg = argv[i];
        auto requireValue = [&](const std::string& flag) -> std::string {
            if (i + 1 >= argc) {
                std::cerr << "Missing value for " << flag << '\n';
                std::exit(2);
            }
            return argv[++i];
        };
        if (arg == "-h" || arg == "--help") {
            printUsage(argv[0]);
            return 0;
        }
        if (arg == "-o" || arg == "--output") {
            outputPath = requireValue(arg);
        } else if (arg == "-f" || arg == "--format") {
            format = requireValue(arg);
        } else if (arg == "--reveal") {
            options.revealValues = true;
        } else if (arg == "--no-entropy") {
            options.detector.enableEntropyHeuristic = false;
        } else if (arg == "--max-file") {
            std::size_t megabytes = 0;
            if (!parseSizeT(requireValue(arg), megabytes) || megabytes == 0) {
                std::cerr << "Invalid --max-file value\n";
                return 2;
            }
            options.detector.maxFileBytes = megabytes * 1024ULL * 1024ULL;
            options.archive.maxMemberBytes = options.detector.maxFileBytes;
        } else if (!arg.empty() && arg[0] == '-') {
            std::cerr << "Unknown option: " << arg << '\n';
            printUsage(argv[0]);
            return 2;
        } else if (inputPath.empty()) {
            inputPath = arg;
        } else {
            std::cerr << "Unexpected positional argument: " << arg << '\n';
            return 2;
        }
    }

    if (inputPath.empty()) {
        printUsage(argv[0]);
        return 2;
    }
    if (format != "json" && format != "text") {
        std::cerr << "Unsupported format: " << format
                  << " (expected json or text)\n";
        return 2;
    }
    std::error_code error;
    if (!std::filesystem::exists(inputPath, error) || error) {
        std::cerr << "Input path does not exist: " << inputPath << '\n';
        return 1;
    }

    fwcidx::CredentialScanner scanner(options);
    const fwcidx::CredentialIndex index = scanner.scan(inputPath);

    fwcidx::ReportOptions reportOptions;
    reportOptions.revealValues = options.revealValues;
    reportOptions.pretty = true;
    const std::string report = format == "json"
                                   ? fwcidx::toJson(index, reportOptions)
                                   : fwcidx::toText(index, reportOptions);

    if (outputPath.empty()) {
        std::cout << report << '\n';
    } else {
        std::ofstream stream(outputPath, std::ios::binary | std::ios::trunc);
        if (!stream) {
            std::cerr << "Cannot open output file: " << outputPath << '\n';
            return 1;
        }
        stream << report << '\n';
    }
    return 0;
}
