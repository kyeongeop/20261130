#include "fuzzlab/corpus_store.hpp"
#include "fuzzlab/time_utils.hpp"

#include <algorithm>
#include <cstdlib>
#include <filesystem>
#include <iomanip>
#include <iostream>
#include <map>
#include <optional>
#include <set>
#include <sstream>
#include <stdexcept>
#include <string>
#include <string_view>
#include <vector>

namespace {

using fuzzlab::CorpusStore;
using fuzzlab::Sample;

constexpr std::string_view kVersion = "1.0.0";

struct GlobalOptions {
    std::filesystem::path store;
    std::vector<std::string> arguments;
};

[[nodiscard]] std::string usage() {
    return R"(fuzzlab - content-addressed corpus manager for local fuzzing

Usage:
  fuzzlab [--store PATH] <command> [options]

Commands:
  init                         Initialize an empty corpus store
  import [--tag TAG]... PATH...  Import files or directories
  list [--tag TAG]... [--json]   List samples and provenance
  show SELECTOR [--json]         Show one sample (full ID or unique prefix)
  tag add SELECTOR TAG...        Add tags to a sample
  tag remove SELECTOR TAG...     Remove tags from a sample
  tag set SELECTOR TAG...        Replace all tags on a sample
  tag list                       Show tag names and sample counts
  export SELECTOR PATH           Export one object to a file
  materialize DIR [--tag TAG]... Export a flat corpus for libFuzzer
  verify [--json]                Re-hash every stored object
  stats                          Show corpus totals

Global options:
  -s, --store PATH   Store directory (default: $FUZZLAB_STORE or .fuzz-corpus)
  -h, --help         Show this help
  --version          Show version

Sample identity is SHA-256(content). Re-importing the same bytes after a
rename or move keeps the same ID, first-seen timestamp, and tags.
)";
}

[[nodiscard]] std::string json_escape(std::string_view value) {
    std::ostringstream output;
    for (unsigned char character : value) {
        switch (character) {
            case '"':
                output << "\\\"";
                break;
            case '\\':
                output << "\\\\";
                break;
            case '\b':
                output << "\\b";
                break;
            case '\f':
                output << "\\f";
                break;
            case '\n':
                output << "\\n";
                break;
            case '\r':
                output << "\\r";
                break;
            case '\t':
                output << "\\t";
                break;
            default:
                if (character < 0x20U) {
                    output << "\\u" << std::hex << std::setw(4)
                           << std::setfill('0')
                           << static_cast<unsigned int>(character) << std::dec
                           << std::setfill(' ');
                } else {
                    output << static_cast<char>(character);
                }
                break;
        }
    }
    return output.str();
}

void print_string_array(const std::vector<std::string>& values) {
    std::cout << '[';
    for (std::size_t i = 0; i < values.size(); ++i) {
        if (i != 0) {
            std::cout << ", ";
        }
        std::cout << '"' << json_escape(values[i]) << '"';
    }
    std::cout << ']';
}

[[nodiscard]] std::string first_source(const Sample& sample) {
    return sample.paths.empty() ? std::string{} : sample.paths.front().path;
}

[[nodiscard]] std::string joined_tags(const std::vector<std::string>& tags) {
    std::string result;
    for (std::size_t i = 0; i < tags.size(); ++i) {
        if (i != 0) {
            result.push_back(',');
        }
        result += tags[i];
    }
    return result;
}

void print_sample_json(const Sample& sample, unsigned int indent) {
    const std::string padding(indent, ' ');
    const std::string inner(indent + 2, ' ');
    std::cout << padding << "{\n";
    std::cout << inner << "\"id\": \"" << sample.digest << "\",\n";
    std::cout << inner << "\"size\": " << sample.size << ",\n";
    std::cout << inner << "\"first_seen\": \""
              << fuzzlab::format_timestamp_utc(sample.first_seen_ns)
              << "\",\n";
    std::cout << inner << "\"last_seen\": \""
              << fuzzlab::format_timestamp_utc(sample.last_seen_ns)
              << "\",\n";
    std::cout << inner << "\"source\": \""
              << json_escape(first_source(sample)) << "\",\n";
    std::cout << inner << "\"tags\": ";
    print_string_array(sample.tags);
    std::cout << ",\n";
    std::cout << inner << "\"paths\": [\n";
    for (std::size_t i = 0; i < sample.paths.size(); ++i) {
        const auto& path = sample.paths[i];
        std::cout << inner << "  {\"path\": \"" << json_escape(path.path)
                  << "\", \"first_seen\": \""
                  << fuzzlab::format_timestamp_utc(path.first_seen_ns)
                  << "\", \"last_seen\": \""
                  << fuzzlab::format_timestamp_utc(path.last_seen_ns)
                  << "\"}";
        if (i + 1 != sample.paths.size()) {
            std::cout << ',';
        }
        std::cout << '\n';
    }
    std::cout << inner << "]\n";
    std::cout << padding << '}';
}

[[nodiscard]] std::string option_value(const std::string& argument,
                                       std::string_view option) {
    if (argument.starts_with(std::string(option) + "=")) {
        return argument.substr(option.size() + 1);
    }
    return {};
}

void require_tag_value(std::size_t& index, const std::vector<std::string>& args,
                       std::string& tag) {
    if (index + 1 >= args.size()) {
        throw std::invalid_argument("missing value for --tag");
    }
    tag = args[++index];
}

int command_import(CorpusStore& store,
                   const std::vector<std::string>& args) {
    fuzzlab::ImportOptions options;
    std::vector<std::filesystem::path> inputs;
    bool json = false;
    bool options_enabled = true;

    for (std::size_t index = 1; index < args.size(); ++index) {
        const std::string& argument = args[index];
        if (options_enabled && argument == "--") {
            options_enabled = false;
        } else if (options_enabled && argument == "--tag") {
            std::string tag;
            require_tag_value(index, args, tag);
            options.tags.push_back(tag);
        } else if (options_enabled && argument.starts_with("--tag=")) {
            options.tags.push_back(option_value(argument, "--tag"));
        } else if (options_enabled && argument == "--json") {
            json = true;
        } else if (options_enabled && argument.starts_with('-')) {
            throw std::invalid_argument("unknown import option: " + argument);
        } else {
            inputs.emplace_back(argument);
        }
    }
    if (inputs.empty()) {
        throw std::invalid_argument("import requires at least one path");
    }

    const auto result = store.import(inputs, options);
    if (json) {
        std::cout << "{\n"
                  << "  \"files_scanned\": " << result.files_scanned << ",\n"
                  << "  \"new_samples\": " << result.new_samples << ",\n"
                  << "  \"duplicate_files\": " << result.duplicate_files
                  << ",\n"
                  << "  \"files\": [\n";
        for (std::size_t i = 0; i < result.files.size(); ++i) {
            const auto& file = result.files[i];
            std::cout << "    {\"source\": \"" << json_escape(file.source)
                      << "\", \"id\": \"" << file.digest
                      << "\", \"duplicate\": "
                      << (file.duplicate ? "true" : "false") << "}";
            if (i + 1 != result.files.size()) {
                std::cout << ',';
            }
            std::cout << '\n';
        }
        std::cout << "  ],\n  \"errors\": ";
        print_string_array(result.errors);
        std::cout << "\n}\n";
    } else {
        std::cout << "Scanned " << result.files_scanned << " file(s): "
                  << result.new_samples << " new sample(s), "
                  << result.duplicate_files << " duplicate file(s).\n";
        for (const auto& file : result.files) {
            std::cout << (file.duplicate ? "DUPLICATE " : "NEW       ")
                      << file.digest.substr(0, 16) << "  " << file.source
                      << '\n';
        }
        if (!result.errors.empty()) {
            std::cout << "\nErrors:\n";
            for (const std::string& error : result.errors) {
                std::cout << "  " << error << '\n';
            }
        }
    }
    return result.errors.empty() ? 0 : 1;
}

int command_list(CorpusStore& store,
                 const std::vector<std::string>& args) {
    std::vector<std::string> tags;
    bool json = false;
    for (std::size_t index = 1; index < args.size(); ++index) {
        const std::string& argument = args[index];
        if (argument == "--tag") {
            std::string tag;
            require_tag_value(index, args, tag);
            tags.push_back(tag);
        } else if (argument.starts_with("--tag=")) {
            tags.push_back(option_value(argument, "--tag"));
        } else if (argument == "--json") {
            json = true;
        } else {
            throw std::invalid_argument("unknown list option: " + argument);
        }
    }

    const auto samples =
        tags.empty() ? store.samples() : store.samples_with_tags(tags);
    if (json) {
        std::cout << "{\n  \"samples\": [\n";
        for (std::size_t i = 0; i < samples.size(); ++i) {
            print_sample_json(samples[i], 4);
            if (i + 1 != samples.size()) {
                std::cout << ',';
            }
            std::cout << '\n';
        }
        std::cout << "  ]\n}\n";
        return 0;
    }

    if (samples.empty()) {
        std::cout << "No matching samples.\n";
        return 0;
    }
    std::cout << "ID                                                               "
                 " SIZE       FIRST SEEN (UTC)              TAGS"
                 "                       SOURCE\n";
    for (const Sample& sample : samples) {
        std::cout << sample.digest << "  " << std::right << std::setw(10)
                  << sample.size << "  " << std::left
                  << fuzzlab::format_timestamp_utc(sample.first_seen_ns)
                  << "  " << std::setw(30)
                  << joined_tags(sample.tags).substr(0, 30) << "  "
                  << first_source(sample) << '\n';
    }
    return 0;
}

int command_show(CorpusStore& store,
                 const std::vector<std::string>& args) {
    std::string selector;
    bool json = false;
    for (std::size_t index = 1; index < args.size(); ++index) {
        if (args[index] == "--json") {
            json = true;
        } else if (selector.empty() && !args[index].starts_with('-')) {
            selector = args[index];
        } else {
            throw std::invalid_argument("unknown show argument: " +
                                        args[index]);
        }
    }
    if (selector.empty()) {
        throw std::invalid_argument("show requires a sample selector");
    }

    const auto sample = store.find(selector);
    if (!sample.has_value()) {
        throw std::runtime_error("sample not found: " + selector);
    }
    if (json) {
        print_sample_json(*sample, 0);
        std::cout << '\n';
        return 0;
    }

    std::cout << "ID          " << sample->digest << '\n'
              << "Size        " << sample->size << " bytes\n"
              << "First seen  "
              << fuzzlab::format_timestamp_utc(sample->first_seen_ns) << '\n'
              << "Last seen   "
              << fuzzlab::format_timestamp_utc(sample->last_seen_ns) << '\n'
              << "Source      " << first_source(*sample) << '\n'
              << "Tags        " << joined_tags(sample->tags) << '\n'
              << "Object      "
              << std::filesystem::absolute(store.object_path(sample->digest))
                     .string()
              << '\n';
    if (!sample->paths.empty()) {
        std::cout << "Observed paths:\n";
        for (const auto& path : sample->paths) {
            std::cout << "  " << path.path << "  ("
                      << fuzzlab::format_timestamp_utc(path.first_seen_ns)
                      << " -> "
                      << fuzzlab::format_timestamp_utc(path.last_seen_ns)
                      << ")\n";
        }
    }
    return 0;
}

int command_tag(CorpusStore& store,
                const std::vector<std::string>& args) {
    if (args.size() < 2) {
        throw std::invalid_argument(
            "tag requires one of: add, remove, set, list");
    }
    const std::string& action = args[1];
    if (action == "list") {
        bool json = false;
        for (std::size_t index = 2; index < args.size(); ++index) {
            if (args[index] == "--json") {
                json = true;
            } else {
                throw std::invalid_argument("unknown tag list option: " +
                                            args[index]);
            }
        }
        std::map<std::string, std::size_t> counts;
        for (const Sample& sample : store.samples()) {
            for (const std::string& tag : sample.tags) {
                ++counts[tag];
            }
        }
        if (json) {
            std::cout << "{\"tags\": [";
            std::size_t index = 0;
            for (const auto& [tag, count] : counts) {
                if (index++ != 0) {
                    std::cout << ", ";
                }
                std::cout << "{\"tag\": \"" << json_escape(tag)
                          << "\", \"samples\": " << count << '}';
            }
            std::cout << "]}\n";
            return 0;
        }
        if (counts.empty()) {
            std::cout << "No tags.\n";
            return 0;
        }
        std::cout << "TAG                            SAMPLES\n";
        for (const auto& [tag, count] : counts) {
            std::cout << std::left << std::setw(30) << tag << "  " << count
                      << '\n';
        }
        return 0;
    }

    if (action != "add" && action != "remove" && action != "set") {
        throw std::invalid_argument("unknown tag action: " + action);
    }
    if (args.size() < 4) {
        throw std::invalid_argument("tag " + action +
                                    " requires a selector and at least one tag");
    }
    std::string selector = args[2];
    std::vector<std::string> tags;
    bool json = false;
    for (std::size_t index = 3; index < args.size(); ++index) {
        if (args[index] == "--json") {
            json = true;
        } else if (args[index].starts_with('-')) {
            throw std::invalid_argument("unknown tag option: " + args[index]);
        } else {
            tags.push_back(args[index]);
        }
    }
    if (tags.empty()) {
        throw std::invalid_argument("no tags supplied");
    }

    Sample updated;
    if (action == "add") {
        updated = store.add_tags(selector, tags);
    } else if (action == "remove") {
        updated = store.remove_tags(selector, tags);
    } else {
        updated = store.set_tags(selector, tags);
    }
    if (json) {
        print_sample_json(updated, 0);
        std::cout << '\n';
    } else {
        std::cout << "Updated " << updated.digest.substr(0, 16) << ": "
                  << (updated.tags.empty() ? "(no tags)"
                                           : joined_tags(updated.tags))
                  << '\n';
    }
    return 0;
}

int command_verify(CorpusStore& store,
                   const std::vector<std::string>& args) {
    bool json = false;
    for (std::size_t index = 1; index < args.size(); ++index) {
        if (args[index] == "--json") {
            json = true;
        } else {
            throw std::invalid_argument("unknown verify option: " +
                                        args[index]);
        }
    }
    const auto result = store.verify();
    if (json) {
        std::cout << "{\"checked\": " << result.checked
                  << ", \"missing\": " << result.missing
                  << ", \"corrupt\": " << result.corrupt
                  << ", \"errors\": ";
        print_string_array(result.errors);
        std::cout << "}\n";
    } else if (result.missing == 0 && result.corrupt == 0) {
        std::cout << "OK: verified " << result.checked << " object(s).\n";
    } else {
        std::cout << "Verification failed: " << result.checked
                  << " checked, " << result.missing << " missing, "
                  << result.corrupt << " corrupt.\n";
        for (const std::string& error : result.errors) {
            std::cout << "  " << error << '\n';
        }
    }
    return result.errors.empty() ? 0 : 1;
}

int command_export(CorpusStore& store,
                   const std::vector<std::string>& args) {
    if (args.size() != 3) {
        throw std::invalid_argument("export requires SELECTOR and PATH");
    }
    const auto sample = store.find(args[1]);
    if (!sample.has_value()) {
        throw std::runtime_error("sample not found: " + args[1]);
    }
    std::filesystem::path destination(args[2]);
    std::error_code error;
    if (std::filesystem::is_directory(destination, error)) {
        destination /= sample->digest + ".bin";
    }
    if (!destination.parent_path().empty()) {
        std::filesystem::create_directories(destination.parent_path(), error);
        if (error) {
            throw std::runtime_error("cannot create export directory: " +
                                     error.message());
        }
    }
    std::filesystem::copy_file(
        store.object_path(sample->digest), destination,
        std::filesystem::copy_options::overwrite_existing, error);
    if (error) {
        throw std::runtime_error("cannot export sample: " + error.message());
    }
    std::cout << "Exported " << sample->digest.substr(0, 16) << " to "
              << std::filesystem::absolute(destination).string() << '\n';
    return 0;
}

int command_materialize(CorpusStore& store,
                        const std::vector<std::string>& args) {
    std::filesystem::path destination;
    std::vector<std::string> tags;
    bool json = false;
    for (std::size_t index = 1; index < args.size(); ++index) {
        const std::string& argument = args[index];
        if (argument == "--tag") {
            std::string tag;
            require_tag_value(index, args, tag);
            tags.push_back(tag);
        } else if (argument.starts_with("--tag=")) {
            tags.push_back(option_value(argument, "--tag"));
        } else if (argument == "--json") {
            json = true;
        } else if (destination.empty() && !argument.starts_with('-')) {
            destination = argument;
        } else {
            throw std::invalid_argument("unknown materialize argument: " +
                                        argument);
        }
    }
    if (destination.empty()) {
        throw std::invalid_argument("materialize requires an output directory");
    }

    const auto samples =
        tags.empty() ? store.samples() : store.samples_with_tags(tags);
    std::error_code error;
    std::filesystem::create_directories(destination, error);
    if (error) {
        throw std::runtime_error("cannot create materialized corpus: " +
                                 error.message());
    }
    std::vector<std::string> written;
    for (const Sample& sample : samples) {
        const auto target = destination / (sample.digest + ".bin");
        std::filesystem::copy_file(
            store.object_path(sample.digest), target,
            std::filesystem::copy_options::overwrite_existing, error);
        if (error) {
            throw std::runtime_error("cannot write " + target.string() + ": " +
                                     error.message());
        }
        written.push_back(target.string());
    }
    if (json) {
        std::cout << "{\"written\": ";
        print_string_array(written);
        std::cout << "}\n";
    } else {
        std::cout << "Materialized " << written.size() << " sample(s) into "
                  << std::filesystem::absolute(destination).string() << '\n';
    }
    return 0;
}

int command_stats(CorpusStore& store,
                  const std::vector<std::string>& args) {
    bool json = false;
    for (std::size_t index = 1; index < args.size(); ++index) {
        if (args[index] == "--json") {
            json = true;
        } else {
            throw std::invalid_argument("unknown stats option: " + args[index]);
        }
    }
    const auto samples = store.samples();
    std::uint64_t total_bytes = 0;
    std::set<std::string> tags;
    std::size_t observed_paths = 0;
    for (const Sample& sample : samples) {
        total_bytes += sample.size;
        tags.insert(sample.tags.begin(), sample.tags.end());
        observed_paths += sample.paths.size();
    }
    if (json) {
        std::cout << "{\"samples\": " << samples.size()
                  << ", \"bytes\": " << total_bytes
                  << ", \"tags\": " << tags.size()
                  << ", \"observed_paths\": " << observed_paths << "}\n";
    } else {
        std::cout << "Samples         " << samples.size() << '\n'
                  << "Unique bytes    " << total_bytes << '\n'
                  << "Tags            " << tags.size() << '\n'
                  << "Observed paths  " << observed_paths << '\n';
    }
    return 0;
}

}  // namespace

int main(int argc, char** argv) {
    try {
        GlobalOptions global;
        const char* environment_store = std::getenv("FUZZLAB_STORE");
        global.store = environment_store != nullptr ? environment_store
                                                    : ".fuzz-corpus";

        std::vector<std::string> arguments;
        for (int index = 1; index < argc; ++index) {
            arguments.emplace_back(argv[index]);
        }

        std::size_t index = 0;
        while (index < arguments.size()) {
            if (arguments[index] == "--store" || arguments[index] == "-s") {
                if (index + 1 >= arguments.size()) {
                    throw std::invalid_argument("missing value for --store");
                }
                global.store = arguments[index + 1];
                index += 2;
            } else if (arguments[index].starts_with("--store=")) {
                global.store = option_value(arguments[index], "--store");
                ++index;
            } else {
                break;
            }
        }
        global.arguments.assign(arguments.begin() +
                                    static_cast<std::ptrdiff_t>(index),
                                arguments.end());

        if (global.arguments.empty() || global.arguments[0] == "--help" ||
            global.arguments[0] == "-h" || global.arguments[0] == "help") {
            std::cout << usage();
            return 0;
        }
        if (global.arguments[0] == "--version" ||
            global.arguments[0] == "version") {
            std::cout << "fuzzlab " << kVersion << '\n';
            return 0;
        }

        CorpusStore store(global.store);
        const std::string& command = global.arguments[0];
        if (command == "init") {
            if (global.arguments.size() != 1) {
                throw std::invalid_argument("init takes no arguments");
            }
            store.initialize();
            std::cout << "Initialized corpus store at "
                      << std::filesystem::absolute(store.root()).string()
                      << '\n';
            return 0;
        }
        if (command == "import") {
            return command_import(store, global.arguments);
        }
        if (command == "list") {
            return command_list(store, global.arguments);
        }
        if (command == "show") {
            return command_show(store, global.arguments);
        }
        if (command == "tag") {
            return command_tag(store, global.arguments);
        }
        if (command == "tags") {
            std::vector<std::string> tag_arguments{"tag", "list"};
            tag_arguments.insert(tag_arguments.end(),
                                 global.arguments.begin() + 1,
                                 global.arguments.end());
            return command_tag(store, tag_arguments);
        }
        if (command == "verify") {
            return command_verify(store, global.arguments);
        }
        if (command == "export") {
            return command_export(store, global.arguments);
        }
        if (command == "materialize") {
            return command_materialize(store, global.arguments);
        }
        if (command == "stats") {
            return command_stats(store, global.arguments);
        }
        throw std::invalid_argument("unknown command: " + command);
    } catch (const std::invalid_argument& error) {
        std::cerr << "error: " << error.what() << "\n\nRun 'fuzzlab --help'.\n";
        return 2;
    } catch (const std::exception& error) {
        std::cerr << "error: " << error.what() << '\n';
        return 1;
    }
}
