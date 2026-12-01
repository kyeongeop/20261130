#include <chrono>
#include <ctime>
#include <iomanip>
#include <iostream>
#include <map>
#include <sstream>

#include "fwperm/cli.hpp"
#include "fwperm/filter.hpp"
#include "fwperm/json.hpp"
#include "fwperm/offset.hpp"
#include "fwperm/scanner.hpp"
#include "fwperm/store.hpp"
#include "fwperm/string_util.hpp"
#include "fwperm/types.hpp"

using namespace fwperm;

namespace {

std::string currentTimestamp() {
    const auto now = std::chrono::system_clock::now();
    const std::time_t time = std::chrono::system_clock::to_time_t(now);
    std::tm tm {};
    localtime_r(&time, &tm);
    char buffer[32];
    std::strftime(buffer, sizeof(buffer), "%Y-%m-%dT%H:%M:%S%z", &tm);
    return buffer;
}

std::string offsetText(const FileEntry& entry) {
    if (!entry.raw_offset_valid) {
        return entry.header_offset >= 0
                   ? std::to_string(entry.header_offset) + " (logical)"
                   : "-";
    }
    return std::to_string(entry.header_offset);
}

void printTableHeader() {
    std::cout << std::left << std::setw(5) << "ID" << std::setw(12) << "MODE"
              << std::setw(18) << "OWNER/GROUP" << std::setw(28) << "LAYER"
              << std::setw(12) << "HEADER_OFF"
              << "DATA_OFF  PATH\n";
}

void printTableRow(const FileEntry& entry) {
    std::ostringstream line;
    const std::string identity =
        (entry.owner.empty() ? std::to_string(entry.uid) : entry.owner) +
        "/" +
        (entry.group.empty() ? std::to_string(entry.gid) : entry.group);
    line << std::left << std::setw(5) << entry.id
         << std::setw(12) << modeString(entry.mode, entry.type)
         << std::setw(18) << identity
         << std::setw(28) << entry.layer
         << std::setw(12) << offsetText(entry)
         << (entry.data_offset >= 0 ? std::to_string(entry.data_offset)
                                    : std::string("-"))
         << "  " << entry.path;
    if (entry.type == FileType::Symlink && !entry.link_target.empty()) {
        line << " -> " << entry.link_target;
    }
    if (!entry.raw_offset_valid && entry.header_offset >= 0) {
        line << "  [compressed: logical only]";
    }
    std::cout << line.str() << '\n';
}

json::Value entryToJson(const FileEntry& entry) {
    json::Object object;
    object.emplace("id", json::Value(static_cast<int64_t>(entry.id)));
    object.emplace("path", json::Value(entry.path));
    object.emplace("type", json::Value(fileTypeName(entry.type)));
    char mode_buffer[8];
    std::snprintf(mode_buffer, sizeof(mode_buffer), "0%04o",
                  entry.mode & kPermMask);
    object.emplace("mode", json::Value(std::string(mode_buffer)));
    object.emplace("mode_text", json::Value(modeString(entry.mode, entry.type)));
    object.emplace("special", json::Value(specialBitsString(entry.mode)));
    object.emplace("uid", json::Value(static_cast<int64_t>(entry.uid)));
    object.emplace("gid", json::Value(static_cast<int64_t>(entry.gid)));
    object.emplace("owner", json::Value(entry.owner));
    object.emplace("group", json::Value(entry.group));
    object.emplace("size", json::Value(static_cast<int64_t>(entry.size)));
    object.emplace("layer", json::Value(entry.layer));
    object.emplace("source", json::Value(entry.source));
    object.emplace("depth", json::Value(entry.depth));
    object.emplace("header_offset", json::Value(entry.header_offset));
    object.emplace("data_offset", json::Value(entry.data_offset));
    object.emplace("raw_offset_valid", json::Value(entry.raw_offset_valid));
    object.emplace("archive_format", json::Value(entry.archive_format));
    if (!entry.link_target.empty()) {
        object.emplace("link_target", json::Value(entry.link_target));
    }
    return json::Value(std::move(object));
}

int runScan(const cli::CommandLine& command_line) {
    if (command_line.positional.empty()) {
        std::cerr << "scan requires at least one ROOT path\n";
        return 2;
    }
    std::vector<std::filesystem::path> roots;
    for (const std::string& root : command_line.positional) {
        roots.emplace_back(root);
    }
    Scanner scanner(command_line.scan_options);
    const std::filesystem::path cache_dir =
        std::filesystem::path(command_line.index_path + ".cache");
    std::error_code cache_error;
    std::filesystem::create_directories(cache_dir, cache_error);
    if (!cache_error) {
        scanner.setCacheDirectory(cache_dir);
    }
    ScanResult result = scanner.scan(roots);
    if (!result.ok) {
        std::cerr << "scan failed: " << result.error << '\n';
        return 1;
    }

    IndexMeta meta;
    meta.created_at = currentTimestamp();
    meta.max_depth = command_line.scan_options.max_depth;
    meta.entry_count = result.entries.size();
    meta.nested_cache = cache_dir.string();
    for (const auto& root : roots) meta.roots.push_back(root.string());

    if (!IndexStore::write(command_line.index_path, meta, result.entries)) {
        std::cerr << "failed writing index: " << command_line.index_path
                  << '\n';
        return 1;
    }

    if (command_line.json_output) {
        json::Object summary;
        summary.emplace("index", json::Value(command_line.index_path));
        summary.emplace("entries",
                        json::Value(static_cast<int64_t>(result.entries.size())));
        summary.emplace("archives_opened",
                        json::Value(static_cast<int64_t>(
                            result.stats.archives_opened)));
        summary.emplace("archives_skipped",
                        json::Value(static_cast<int64_t>(
                            result.stats.archives_skipped)));
        summary.emplace("warnings",
                        json::Value(static_cast<int64_t>(
                            result.stats.warnings)));
        std::cout << json::serialize(json::Value(std::move(summary)))
                  << '\n';
    } else {
        std::cout << "scanned " << result.entries.size()
                  << " entries from " << roots.size() << " root(s); "
                  << "archives opened: " << result.stats.archives_opened
                  << ", skipped: " << result.stats.archives_skipped
                  << ", warnings: " << result.stats.warnings << '\n';
        std::cout << "index written to " << command_line.index_path << '\n';
        for (const std::string& warning : scanner.warnings()) {
            std::cerr << "warning: " << warning << '\n';
        }
    }
    return 0;
}

int runQuery(const cli::CommandLine& command_line) {
    IndexStore::LoadResult loaded =
        IndexStore::load(command_line.index_path);
    if (!loaded.ok) {
        std::cerr << "load failed: " << loaded.error << '\n';
        return 1;
    }
    QueryFilter filter(command_line.filter);
    std::vector<const FileEntry*> matches;
    for (const FileEntry& entry : loaded.entries) {
        if (filter.matches(entry)) {
            matches.push_back(&entry);
            if (command_line.limit != 0 &&
                matches.size() >= command_line.limit) {
                break;
            }
        }
    }

    if (command_line.json_output) {
        json::Array rows;
        for (const FileEntry* entry : matches) {
            rows.push_back(entryToJson(*entry));
        }
        std::cout << json::serialize(json::Value(std::move(rows))) << '\n';
        return 0;
    }

    std::cout << "filter: " << describeFilter(command_line.filter)
              << " | index entries: " << loaded.entries.size()
              << " | matches: " << matches.size() << '\n';
    if (!command_line.no_header && !matches.empty()) printTableHeader();
    for (const FileEntry* entry : matches) printTableRow(*entry);
    return 0;
}

int runLayers(const cli::CommandLine& command_line) {
    IndexStore::LoadResult loaded =
        IndexStore::load(command_line.index_path);
    if (!loaded.ok) {
        std::cerr << "load failed: " << loaded.error << '\n';
        return 1;
    }
    struct LayerInfo {
        uint64_t count = 0;
        uint64_t raw_valid = 0;
        std::string source;
        std::string format;
    };
    std::map<std::string, LayerInfo> layers;
    for (const FileEntry& entry : loaded.entries) {
        LayerInfo& info = layers[entry.layer];
        info.count++;
        if (entry.raw_offset_valid) info.raw_valid++;
        if (info.source.empty()) info.source = entry.source;
        if (info.format.empty()) info.format = entry.archive_format;
    }
    if (command_line.json_output) {
        json::Array rows;
        for (const auto& [name, info] : layers) {
            json::Object object;
            object.emplace("layer", json::Value(name));
            object.emplace("entries",
                           json::Value(static_cast<int64_t>(info.count)));
            object.emplace("raw_offset_entries",
                           json::Value(static_cast<int64_t>(info.raw_valid)));
            object.emplace("source", json::Value(info.source));
            object.emplace("format", json::Value(info.format));
            rows.push_back(json::Value(std::move(object)));
        }
        std::cout << json::serialize(json::Value(std::move(rows))) << '\n';
        return 0;
    }
    std::cout << "LAYER                         ENTRIES  RAW_OFFSETS  SOURCE\n";
    for (const auto& [name, info] : layers) {
        std::ostringstream line;
        line << std::left << std::setw(30) << name << std::right
             << std::setw(8) << info.count << std::setw(13)
             << info.raw_valid << "  " << info.source;
        if (!info.format.empty()) line << " (" << info.format << ")";
        std::cout << line.str() << '\n';
    }
    return 0;
}

int runJump(const cli::CommandLine& command_line) {
    if (command_line.positional.empty()) {
        std::cerr << "jump requires an entry ID\n";
        return 2;
    }
    uint32_t wanted_id = 0;
    if (!cli::parseNumericId(command_line.positional.front(), wanted_id)) {
        std::cerr << "bad entry ID: " << command_line.positional.front()
                  << '\n';
        return 2;
    }
    IndexStore::LoadResult loaded =
        IndexStore::load(command_line.index_path);
    if (!loaded.ok) {
        std::cerr << "load failed: " << loaded.error << '\n';
        return 1;
    }
    const FileEntry* target = nullptr;
    for (const FileEntry& entry : loaded.entries) {
        if (entry.id == wanted_id) {
            target = &entry;
            break;
        }
    }
    if (target == nullptr) {
        std::cerr << "no entry with id " << wanted_id << '\n';
        return 1;
    }

    OffsetContext context = resolveOffset(*target);
    std::cout << "entry  : " << target->id << " " << target->path << '\n';
    std::cout << "source : " << target->source << '\n';
    std::cout << "layer  : " << target->layer << '\n';
    std::cout << "header : " << target->header_offset
              << "  data: " << target->data_offset
              << "  size: " << target->size << '\n';
    if (!context.available) {
        std::cout << "raw offset unavailable: " << context.reason << '\n';
        if (!target->archive_format.empty()) {
            std::cout << "archive: " << target->archive_format << '\n';
        }
        return 1;
    }

    const int64_t start = command_line.show_data ? context.data_offset
                                                 : context.header_offset;
    if (command_line.show_dd) {
        std::cout << "dd if=" << target->source << " bs=1 skip=" << start
                  << " count=" << command_line.jump_length << " status=none | xxd\n";
    }

    std::vector<unsigned char> bytes;
    std::string error;
    if (!readRawBytes(target->source, start, command_line.jump_length, bytes,
                      error)) {
        std::cerr << "raw read failed: " << error << '\n';
        return 1;
    }
    std::cout << hexdump(bytes, start);
    return 0;
}

}  // namespace

int main(int argc, char** argv) {
    cli::ParseOutcome parsed = cli::parseArguments(argc, argv);
    if (!parsed.ok) {
        std::cerr << "argument error: " << parsed.error << "\n\n";
        cli::printUsage();
        return 2;
    }
    if (parsed.command_line.help) {
        cli::printUsage();
        return 0;
    }
    const std::string& command = parsed.command_line.command;
    if (command == "scan") return runScan(parsed.command_line);
    if (command == "query") return runQuery(parsed.command_line);
    if (command == "layers") return runLayers(parsed.command_line);
    if (command == "jump") return runJump(parsed.command_line);
    return 2;
}
