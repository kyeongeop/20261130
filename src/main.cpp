#include "fuzzlab/compare.h"
#include "fuzzlab/model.h"
#include "fuzzlab/report.h"

#include <exception>
#include <fstream>
#include <iostream>
#include <stdexcept>
#include <string>
#include <string_view>

namespace {

struct Options {
    std::string baseline_path;
    std::string current_path;
    std::string output_path;
    std::string format{"text"};
    bool fail_on_new_crashes{false};
    bool help{false};
    bool version{false};
};

constexpr std::string_view usage =
    "Usage: fuzzlab-compare --baseline <result.json> --current <result.json>\n"
    "                        [--format text|json] [--output <path>]\n"
    "                        [--fail-on-new-crashes]\n"
    "\n"
    "Compare two deterministic fuzzing result snapshots. Use '-' for one stdin\n"
    "snapshot. Ordering is based only on stable signatures, point IDs, and corpus\n"
    "hashes; timestamps and run durations are ignored.\n";

Options parse_options(int argc, char** argv) {
    Options options;
    for (int index = 1; index < argc; ++index) {
        const std::string_view argument = argv[index];
        auto value_for = [&](std::string_view option) {
            if (index + 1 >= argc) {
                throw std::runtime_error("missing value for " + std::string(option));
            }
            return std::string(argv[++index]);
        };

        if (argument == "-h" || argument == "--help") {
            options.help = true;
        } else if (argument == "--version") {
            options.version = true;
        } else if (argument == "-b" || argument == "--baseline") {
            options.baseline_path = value_for(argument);
        } else if (argument == "-c" || argument == "--current") {
            options.current_path = value_for(argument);
        } else if (argument == "-o" || argument == "--output") {
            options.output_path = value_for(argument);
        } else if (argument == "-f" || argument == "--format") {
            options.format = value_for(argument);
        } else if (argument == "--fail-on-new-crashes" ||
                   argument == "--fail-on-new") {
            options.fail_on_new_crashes = true;
        } else {
            throw std::runtime_error("unknown option '" + std::string(argument) + "'");
        }
    }
    return options;
}

void write_output(std::string_view path, std::string_view contents) {
    if (path.empty() || path == "-") {
        std::cout << contents;
        if (!std::cout) {
            throw std::runtime_error("failed to write standard output");
        }
        return;
    }

    std::ofstream output{std::string(path), std::ios::binary | std::ios::trunc};
    if (!output) {
        throw std::runtime_error("cannot open output '" + std::string(path) + "'");
    }
    output.write(contents.data(), static_cast<std::streamsize>(contents.size()));
    if (!output) {
        throw std::runtime_error("failed to write output '" + std::string(path) + "'");
    }
}

}  // namespace

int main(int argc, char** argv) {
    try {
        const Options options = parse_options(argc, argv);
        if (options.help) {
            std::cout << usage;
            return 0;
        }
        if (options.version) {
            std::cout << "fuzzlab-compare 1.0.0\n";
            return 0;
        }
        if (options.baseline_path.empty() || options.current_path.empty()) {
            throw std::runtime_error(
                "--baseline and --current are required (use --help for usage)");
        }
        if (options.baseline_path == "-" && options.current_path == "-") {
            throw std::runtime_error("only one snapshot can be read from stdin");
        }
        if (options.format != "text" && options.format != "json") {
            throw std::runtime_error("--format must be 'text' or 'json'");
        }

        const fuzzlab::Snapshot baseline =
            fuzzlab::load_snapshot(options.baseline_path, "baseline");
        const fuzzlab::Snapshot current =
            fuzzlab::load_snapshot(options.current_path, "current");
        const fuzzlab::Comparison comparison = fuzzlab::compare(baseline, current);

        const std::string report = options.format == "json"
                                       ? fuzzlab::render_json(comparison)
                                       : fuzzlab::render_text(comparison);
        write_output(options.output_path, report);

        if (options.fail_on_new_crashes &&
            fuzzlab::has_added_findings(comparison)) {
            std::cerr << "fuzzlab-compare: new crash signatures detected\n";
            return 3;
        }
        return 0;
    } catch (const std::exception& error) {
        std::cerr << "fuzzlab-compare: error: " << error.what() << '\n';
        return 1;
    }
}
