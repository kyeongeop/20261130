#include <array>
#include <cstdlib>
#include <exception>
#include <filesystem>
#include <iostream>
#include <map>
#include <sstream>
#include <string>
#include <string_view>
#include <vector>

#include "fuzz_evidence/evidence.hpp"

namespace {

using fuzz_evidence::ArtifactSpec;
using fuzz_evidence::EvidenceRole;

struct CliArgs {
    std::string label = "fuzz-evidence";
    std::string output_dir;
    std::map<EvidenceRole, std::string> sources;
    std::map<EvidenceRole, std::string> reasons;
    std::string binary_path;
    bool show_help = false;
};

struct RoleOption {
    std::string_view flag;
    EvidenceRole role;
};

constexpr std::array<RoleOption, 4> kArtifactOptions = {{
    {"--run-config", EvidenceRole::RunConfiguration},
    {"--crash-log", EvidenceRole::CrashLog},
    {"--minimized-input", EvidenceRole::MinimizedInput},
    {"--statistics", EvidenceRole::Statistics},
}};

std::string_view trim(std::string_view value) {
    while (!value.empty() &&
           (value.front() == ' ' || value.front() == '=')) {
        value.remove_prefix(1);
    }
    while (!value.empty() &&
           (value.back() == ' ' || value.back() == '=')) {
        value.remove_suffix(1);
    }
    return value;
}

std::pair<std::string_view, std::string_view> split_option(
    std::string_view argument) {
    const std::size_t equals = argument.find('=');
    if (equals == std::string_view::npos) {
        return {argument, ""};
    }
    return {argument.substr(0, equals), trim(argument.substr(equals + 1))};
}

void print_help(std::ostream& out) {
    out <<
R"(fuzz-evidence: export a review-ready fuzzing evidence package

Usage:
  fuzz-evidence --label LABEL --output DIR [options]

Required:
  --label NAME             Package label written into manifest.json.
  --output DIR             Package directory (created if necessary).
  --binary PATH            Fuzz target binary hashed into binary-digest.txt.

Evidence options (repeatable; each accepts a path or a missing reason):
  --run-config PATH        Run configuration (JSON).
  --crash-log PATH         Sanitizer/crash log.
  --minimized-input PATH   Minimized crash input.
  --statistics PATH        Final fuzzing statistics.
  --missing ROLE=REASON    Mark a role missing instead of supplying a path.
                           ROLE is one of: run_configuration, crash_log,
                           minimized_input, statistics, binary_digest.

Misc:
  -h, --help               Show this help text.

Every required role is always represented in the package: supplied files
are copied and hashed; missing roles get a .missing.txt marker and a
"missing" manifest entry. The package exits non-zero only on I/O or usage
errors, not on missing evidence.
)";
}

EvidenceRole parse_role(std::string_view name) {
    if (name == "run_configuration") {
        return EvidenceRole::RunConfiguration;
    }
    if (name == "crash_log") {
        return EvidenceRole::CrashLog;
    }
    if (name == "minimized_input") {
        return EvidenceRole::MinimizedInput;
    }
    if (name == "statistics") {
        return EvidenceRole::Statistics;
    }
    if (name == "binary_digest") {
        return EvidenceRole::BinaryDigest;
    }
    throw std::runtime_error("unknown evidence role: " +
                             std::string(name));
}

CliArgs parse_args(int argc, char** argv) {
    CliArgs args;
    for (int i = 1; i < argc; ++i) {
        const std::string_view argument = argv[i];
        if (argument == "-h" || argument == "--help") {
            args.show_help = true;
            return args;
        }
        const auto [flag, inline_value] = split_option(argument);
        const auto next_value = [&](std::string_view name) -> std::string {
            if (!inline_value.empty()) {
                return std::string(inline_value);
            }
            if (i + 1 >= argc) {
                throw std::runtime_error(std::string(name) +
                                         " requires a value");
            }
            return std::string(argv[++i]);
        };

        if (flag == "--label") {
            args.label = next_value(flag);
        } else if (flag == "--output") {
            args.output_dir = next_value(flag);
        } else if (flag == "--binary") {
            args.binary_path = next_value(flag);
        } else if (flag == "--missing") {
            const std::string value = next_value(flag);
            const std::size_t equals = value.find('=');
            if (equals == std::string::npos) {
                throw std::runtime_error(
                    "--missing expects ROLE=REASON, got: " + value);
            }
            const EvidenceRole role =
                parse_role(std::string_view(value).substr(0, equals));
            args.reasons[role] = value.substr(equals + 1);
        } else {
            bool matched = false;
            for (const RoleOption& option : kArtifactOptions) {
                if (flag == option.flag) {
                    args.sources[option.role] = next_value(flag);
                    matched = true;
                    break;
                }
            }
            if (!matched) {
                throw std::runtime_error("unknown argument: " +
                                         std::string(argument));
            }
        }
    }
    return args;
}

}  // namespace

int main(int argc, char** argv) {
    try {
        CliArgs args = parse_args(argc, argv);
        if (args.show_help) {
            print_help(std::cout);
            return EXIT_SUCCESS;
        }
        if (args.output_dir.empty()) {
            std::cerr << "error: --output is required\n\n";
            print_help(std::cerr);
            return EXIT_FAILURE;
        }

        fuzz_evidence::ExportOptions options;
        options.label = args.label;
        options.output_dir = args.output_dir;
        options.binary_path =
            args.binary_path.empty() ? std::optional<std::string>()
                                     : args.binary_path;

        const EvidenceRole all_roles[] = {
            EvidenceRole::RunConfiguration, EvidenceRole::CrashLog,
            EvidenceRole::MinimizedInput, EvidenceRole::Statistics,
            EvidenceRole::BinaryDigest};
        for (EvidenceRole role : all_roles) {
            ArtifactSpec spec;
            spec.role = role;
            const auto source = args.sources.find(role);
            if (source != args.sources.end()) {
                spec.source_path = source->second;
            }
            const auto reason = args.reasons.find(role);
            if (reason != args.reasons.end()) {
                spec.missing_reason = reason->second;
            } else if (!spec.source_path) {
                spec.missing_reason = "artifact option was not supplied";
            }
            if (role == EvidenceRole::BinaryDigest) {
                if (args.reasons.count(role) != 0) {
                    spec.missing_reason = args.reasons[role];
                }
            }
            options.artifacts.push_back(spec);
        }

        const fuzz_evidence::ExportResult result =
            fuzz_evidence::export_package(options);
        std::cout << "package_root=" << result.package_root << '\n'
                  << "status="
                  << (result.complete() ? "complete" : "incomplete")
                  << '\n'
                  << "present=" << result.present_count
                  << " missing=" << result.missing_count << '\n'
                  << "manifest=" << result.manifest_path << '\n'
                  << "checklist=" << result.checklist_path << '\n'
                  << "checksums=" << result.checksums_path << '\n';
        return EXIT_SUCCESS;
    } catch (const std::exception& error) {
        std::cerr << "fuzz-evidence: " << error.what() << '\n';
        return EXIT_FAILURE;
    }
}
