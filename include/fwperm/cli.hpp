#pragma once

#include <string>
#include <vector>

#include "fwperm/filter.hpp"
#include "fwperm/scanner.hpp"

namespace fwperm::cli {

struct CommandLine {
    std::string command;
    std::vector<std::string> positional;
    ScanOptions scan_options;
    FilterSpec filter;
    std::string index_path = "fwperm-index.jsonl";
    std::string output_path;
    size_t limit = 0;
    bool json_output = false;
    bool no_header = false;
    size_t jump_length = 128;
    bool show_data = false;
    bool show_dd = false;
    bool help = false;
};

struct ParseOutcome {
    bool ok = false;
    std::string error;
    CommandLine command_line;
};

ParseOutcome parseArguments(int argc, char** argv);
void printUsage();

bool parseNumericId(const std::string& text, uint32_t& value);

}  // namespace fwperm::cli
