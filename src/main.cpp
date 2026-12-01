#include <filesystem>
#include <fstream>
#include <iostream>
#include <sstream>
#include <string>
#include <vector>

#include "checkpoint.hpp"
#include "config.hpp"
#include "supervisor.hpp"

namespace {

struct CliOptions {
    std::string config_path;
    std::uint64_t rounds = 1;
    bool show_help = false;
};

void print_help() {
    std::cout
        << "coverage-budget-supervisor - budgeted libFuzzer rounds\n\n"
        << "Usage:\n"
        << "  coverage-budget-supervisor --config <file.json> "
           "[--rounds <n>]\n\n"
        << "Options:\n"
        << "  --config <path>   Campaign configuration (required).\n"
        << "  --rounds <n>      Number of budgeted rounds to run "
           "(default: 1).\n"
        << "  --help            Show this message.\n\n"
        << "State is persisted under checkpoint_dir/lab_checkpoint.json and "
           "every\n"
        << "round can be resumed by re-running the same command.\n";
}

CliOptions parse_cli(int argc, char** argv) {
    CliOptions options;
    for (int i = 1; i < argc; ++i) {
        std::string argument = argv[i];
        auto require_value = [&](const std::string& flag) -> std::string {
            if (i + 1 >= argc) {
                throw std::invalid_argument("missing value for " + flag);
            }
            return argv[++i];
        };
        if (argument == "--help" || argument == "-h") {
            options.show_help = true;
        } else if (argument == "--config") {
            options.config_path = require_value(argument);
        } else if (argument == "--rounds") {
            std::string value = require_value(argument);
            options.rounds = std::stoull(value);
        } else {
            throw std::invalid_argument("unknown argument: " + argument);
        }
    }
    return options;
}

std::string read_file(const std::string& path) {
    std::ifstream stream(path);
    if (!stream) {
        throw std::runtime_error("cannot read config file: " + path);
    }
    std::ostringstream buffer;
    buffer << stream.rdbuf();
    return buffer.str();
}

}  // namespace

int main(int argc, char** argv) {
    // Keep progress visible when stdout is redirected to a pipe or file.
    std::cout.setf(std::ios::unitbuf);
    CliOptions options;
    try {
        options = parse_cli(argc, argv);
    } catch (const std::exception& error) {
        std::cerr << "argument error: " << error.what() << "\n\n";
        print_help();
        return 2;
    }

    if (options.show_help) {
        print_help();
        return 0;
    }
    if (options.config_path.empty()) {
        std::cerr << "error: --config is required\n\n";
        print_help();
        return 2;
    }
    if (options.rounds == 0) {
        std::cerr << "error: --rounds must be >= 1\n";
        return 2;
    }

    try {
        namespace fs = std::filesystem;
        std::string base_dir =
            fs::absolute(options.config_path).parent_path().string();
        covbudget::LabConfig config =
            covbudget::LabConfig::load(read_file(options.config_path),
                                       base_dir);

        covbudget::Supervisor::install_signal_handlers();
        covbudget::Supervisor supervisor(std::move(config));

        const std::string checkpoint_path =
            supervisor.config().checkpoint_dir + "/lab_checkpoint.json";

        covbudget::Checkpoint checkpoint;
        if (covbudget::checkpoint_exists(checkpoint_path)) {
            checkpoint = covbudget::checkpoint_read(checkpoint_path);
            std::cout << "[supervisor] resumed from checkpoint: "
                      << checkpoint_path
                      << " completed_rounds=" << checkpoint.completed_rounds
                      << '\n';
        } else {
            std::cout << "[supervisor] starting fresh campaign\n";
        }

        bool finding = false;
        for (std::uint64_t i = 0; i < options.rounds; ++i) {
            covbudget::RoundOutcome outcome =
                supervisor.run_round(checkpoint, checkpoint_path);
            if (outcome.reason == covbudget::StopReason::Crash ||
                outcome.reason == covbudget::StopReason::InputTimeout) {
                finding = true;
                std::cout << "[supervisor] finding recorded; campaign "
                             "pauses for triage. Re-run to continue.\n";
                break;
            }
            if (outcome.reason == covbudget::StopReason::FailedToLaunch ||
                outcome.reason == covbudget::StopReason::SupervisorError) {
                std::cerr << "[supervisor] aborting due to "
                          << covbudget::to_string(outcome.reason) << '\n';
                return 1;
            }
            if (covbudget::Supervisor::stop_requested()) {
                std::cout << "[supervisor] external stop request honored; "
                             "checkpoint saved.\n";
                break;
            }
        }

        std::cout << "[supervisor] checkpoint: " << checkpoint_path
                  << " total_rounds=" << checkpoint.completed_rounds
                  << " total_execs=" << checkpoint.total_executions
                  << " total_artifacts=" << checkpoint.total_artifacts
                  << '\n';
        return finding ? 1 : 0;
    } catch (const std::exception& error) {
        std::cerr << "supervisor failed: " << error.what() << '\n';
        return 1;
    }
}
