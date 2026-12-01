#include "fwperm/cli.hpp"

#include <cstdlib>
#include <iostream>

#include "fwperm/string_util.hpp"

namespace fwperm::cli {

namespace {

bool parseUint32(const std::string& text, uint32_t& value) {
    try {
        size_t consumed = 0;
        int base = 10;
        if (text.starts_with("0x") || text.starts_with("0X")) {
            base = 16;
        } else if (text.size() > 1 && text.starts_with("0")) {
            base = 8;
        }
        unsigned long parsed = std::stoul(text, &consumed, base);
        if (consumed != text.size()) return false;
        value = static_cast<uint32_t>(parsed);
        return true;
    } catch (...) {
        return false;
    }
}

}  // namespace

bool parseNumericId(const std::string& text, uint32_t& value) {
    return parseUint32(text, value);
}

namespace {

bool parseMode(const std::string& text, uint16_t& value) {
    uint32_t parsed = 0;
    if (!parseUint32(text, parsed)) return false;
    value = static_cast<uint16_t>(parsed) & kPermMask;
    return true;
}

FileType parseType(const std::string& text) {
    const std::string lowered = toLower(trim(text));
    if (lowered == "file" || lowered == "regular" || lowered == "f") {
        return FileType::Regular;
    }
    if (lowered == "dir" || lowered == "directory" || lowered == "d") {
        return FileType::Directory;
    }
    if (lowered == "symlink" || lowered == "link" || lowered == "l") {
        return FileType::Symlink;
    }
    if (lowered == "block" || lowered == "b") return FileType::BlockDevice;
    if (lowered == "char" || lowered == "c") return FileType::CharDevice;
    if (lowered == "fifo" || lowered == "p") return FileType::Fifo;
    if (lowered == "socket" || lowered == "s") return FileType::Socket;
    return FileType::Other;
}

bool addSpecial(FilterSpec& filter, const std::string& token) {
    const std::string lowered = toLower(trim(token));
    if (lowered == "setuid" || lowered == "suid" || lowered == "4000") {
        filter.any_special.push_back(kSetuid);
    } else if (lowered == "setgid" || lowered == "sgid" || lowered == "2000") {
        filter.any_special.push_back(kSetgid);
    } else if (lowered == "sticky" || lowered == "1000") {
        filter.any_special.push_back(kSticky);
    } else if (lowered == "all") {
        filter.all_special =
            static_cast<uint16_t>(kSetuid | kSetgid | kSticky);
    } else {
        return false;
    }
    filter.has_special_filter = true;
    return true;
}

bool requireValue(int index, int argc, char** argv, std::string& error) {
    if (index + 1 >= argc) {
        error = std::string("missing value for ") + argv[index];
        return false;
    }
    return true;
}

}  // namespace

ParseOutcome parseArguments(int argc, char** argv) {
    ParseOutcome outcome;
    CommandLine& cli = outcome.command_line;
    if (argc < 2) {
        outcome.error = "missing subcommand";
        return outcome;
    }
    cli.command = argv[1];
    if (cli.command == "-h" || cli.command == "--help" ||
        cli.command == "help") {
        cli.help = true;
        outcome.ok = true;
        return outcome;
    }
    if (cli.command != "scan" && cli.command != "query" &&
        cli.command != "jump" && cli.command != "layers") {
        outcome.error = "unknown subcommand: " + cli.command;
        return outcome;
    }

    for (int i = 2; i < argc; ++i) {
        const std::string arg = argv[i];
        auto next = [&](std::string& value) -> bool {
            if (!requireValue(i, argc, argv, outcome.error)) return false;
            value = argv[++i];
            return true;
        };

        if (arg == "--help" || arg == "-h") {
            cli.help = true;
            outcome.ok = true;
            return outcome;
        }
        if (arg == "--index") {
            if (!next(cli.index_path)) return outcome;
        } else if (arg == "--output" || arg == "-o") {
            if (!next(cli.output_path)) return outcome;
        } else if (arg == "--json") {
            cli.json_output = true;
        } else if (arg == "--no-header") {
            cli.no_header = true;
        } else if (arg == "--limit") {
            std::string value;
            if (!next(value)) return outcome;
            uint32_t parsed = 0;
            if (!parseUint32(value, parsed)) {
                outcome.error = "bad --limit: " + value;
                return outcome;
            }
            cli.limit = parsed;
        } else if (arg == "--max-depth") {
            std::string value;
            if (!next(value)) return outcome;
            uint32_t parsed = 0;
            if (!parseUint32(value, parsed) || parsed > 32) {
                outcome.error = "bad --max-depth: " + value;
                return outcome;
            }
            cli.scan_options.max_depth = static_cast<int>(parsed);
        } else if (arg == "--path" || arg == "--path-glob") {
            std::string value;
            if (!next(value)) return outcome;
            cli.filter.path_globs.push_back(value);
        } else if (arg == "--path-contains") {
            std::string value;
            if (!next(value)) return outcome;
            cli.filter.path_substrings.push_back(value);
        } else if (arg == "--owner") {
            std::string value;
            if (!next(value)) return outcome;
            uint32_t numeric = 0;
            if (parseUint32(value, numeric)) {
                cli.filter.owner_ids.push_back(numeric);
            } else {
                cli.filter.owners.push_back(value);
            }
        } else if (arg == "--group") {
            std::string value;
            if (!next(value)) return outcome;
            uint32_t numeric = 0;
            if (parseUint32(value, numeric)) {
                cli.filter.group_ids.push_back(numeric);
            } else {
                cli.filter.groups.push_back(value);
            }
        } else if (arg == "--layer") {
            std::string value;
            if (!next(value)) return outcome;
            cli.filter.layers.push_back(value);
        } else if (arg == "--type") {
            std::string value;
            if (!next(value)) return outcome;
            const FileType type = parseType(value);
            if (type == FileType::Other) {
                outcome.error = "bad --type: " + value;
                return outcome;
            }
            cli.filter.types.push_back(type);
        } else if (arg == "--special") {
            std::string value;
            if (!next(value)) return outcome;
            for (const std::string& token : split(value, ',')) {
                if (!addSpecial(cli.filter, token)) {
                    outcome.error = "bad --special token: " + token;
                    return outcome;
                }
            }
        } else if (arg == "--mode-any") {
            std::string value;
            if (!next(value)) return outcome;
            if (!parseMode(value, cli.filter.mode_any)) {
                outcome.error = "bad --mode-any: " + value;
                return outcome;
            }
        } else if (arg == "--mode-all") {
            std::string value;
            if (!next(value)) return outcome;
            if (!parseMode(value, cli.filter.mode_all)) {
                outcome.error = "bad --mode-all: " + value;
                return outcome;
            }
        } else if (arg == "--world-writable") {
            cli.filter.world_writable = true;
        } else if (arg == "--world-writable-no-sticky") {
            cli.filter.world_writable = true;
            cli.filter.world_writable_only = true;
        } else if (arg == "--raw-only") {
            cli.filter.include_no_raw_offset = false;
        } else if (arg == "--length") {
            std::string value;
            if (!next(value)) return outcome;
            uint32_t parsed = 0;
            if (!parseUint32(value, parsed) || parsed == 0) {
                outcome.error = "bad --length: " + value;
                return outcome;
            }
            cli.jump_length = parsed;
        } else if (arg == "--data") {
            cli.show_data = true;
        } else if (arg == "--dd") {
            cli.show_dd = true;
        } else if (arg.starts_with("--")) {
            outcome.error = "unknown option: " + arg;
            return outcome;
        } else {
            cli.positional.push_back(arg);
        }
    }

    outcome.ok = true;
    return outcome;
}

void printUsage() {
    std::cout <<
R"(fwperm - firmware file permission query tool

Usage:
  fwperm scan [--max-depth N] [--index FILE] [--json] ROOT [ROOT...]
  fwperm query [--index FILE] [FILTER...] [--limit N] [--json] [--no-header]
  fwperm jump  [--index FILE] ID [--length N] [--data] [--dd]
  fwperm layers [--index FILE]

Filters (repeatable, combined with AND inside one query):
  --path GLOB           glob match against full entry path (* ?)
  --path-contains TEXT  case-insensitive substring match on path
  --owner NAME|UID      owner name or numeric uid
  --group NAME|GID      group name or numeric gid
  --layer NAME          source layer (image/layer name, supports ! nesting)
  --type TYPE           file|dir|symlink|block|char|fifo|socket
  --special LIST        setuid,setgid,sticky or all, comma separated
  --mode-any OCTAL      any of the permission/special bits present
  --mode-all OCTAL      all listed bits must be present
  --world-writable      entries granting write bit to others
  --world-writable-no-sticky  world writable without sticky bit
  --raw-only            only entries with a seekable raw image offset

Jump:
  ID                    entry id printed by query
  --length N            bytes to dump (default 128)
  --data                start dump at payload instead of archive header
  --dd                  print an equivalent dd command
)";
}

}  // namespace fwperm::cli
