#include "fwaudit/error.hpp"
#include "fwaudit/json.hpp"
#include "fwaudit/publisher.hpp"
#include "fwaudit/report.hpp"

#include <charconv>
#include <algorithm>
#include <cstdint>
#include <filesystem>
#include <fstream>
#include <iomanip>
#include <initializer_list>
#include <iostream>
#include <map>
#include <optional>
#include <set>
#include <sstream>
#include <string>
#include <string_view>
#include <vector>

namespace {

using fwaudit::Error;
using fwaudit::Json;

constexpr int kExitError = 1;
constexpr int kExitUsage = 2;
constexpr int kExitVerification = 3;

struct Options {
    std::vector<std::string> positional;
    std::map<std::string, std::vector<std::string>> values;
    std::set<std::string> flags;
};

void print_usage(std::ostream& output) {
    output
        << "fw-audit-report - immutable firmware audit report publisher\n\n"
        << "Usage:\n"
        << "  fw-audit-report publish --image IMAGE --store DIR [options]\n"
        << "  fw-audit-report list --store DIR [--report-id ID] [--json]\n"
        << "  fw-audit-report show --store DIR --report-id ID [--version N]\n"
        << "                          [--markdown | --json]\n"
        << "  fw-audit-report verify --store DIR [--json]\n\n"
        << "Publish options:\n"
        << "  --image IMAGE          Firmware archive or directory to inventory\n"
        << "  --store DIR            Publication store (created if absent)\n"
        << "  --audit-input FILE     Audit findings JSON produced by the audit step\n"
        << "  --report-id ID         Stable report lineage; defaults to image SHA-256\n"
        << "  --auditor NAME         Auditor recorded in the report\n"
        << "  --conclusion VALUE     approved, rejected, or needs_review\n"
        << "  --rationale TEXT       Conclusion rationale\n"
        << "  --note TEXT            Handoff note for the device team\n"
        << "  --json                 Print machine-readable publication metadata\n\n"
        << "Every publish creates the next immutable version; existing versions are "
           "never overwritten.\n";
}

[[noreturn]] void usage_error(const std::string& message) {
    throw Error("usage: " + message);
}

Options parse_options(const std::vector<std::string>& args,
                      const std::set<std::string>& value_options,
                      const std::set<std::string>& flag_options) {
    Options options;
    for (std::size_t i = 0; i < args.size(); ++i) {
        const std::string& argument = args[i];
        if (argument == "-h" || argument == "--help") {
            options.flags.insert("help");
            continue;
        }
        if (argument == "--") {
            for (++i; i < args.size(); ++i) {
                options.positional.push_back(args[i]);
            }
            break;
        }
        if (argument.size() < 2 || argument[0] != '-') {
            options.positional.push_back(argument);
            continue;
        }
        if (!argument.starts_with("--")) {
            usage_error("unknown option " + argument);
        }
        std::string name = argument.substr(2);
        std::optional<std::string> inline_value;
        if (const std::size_t equals = name.find('=');
            equals != std::string::npos) {
            inline_value = name.substr(equals + 1);
            name.resize(equals);
        }
        if (flag_options.contains(name)) {
            if (inline_value) {
                usage_error("option --" + name + " does not take a value");
            }
            options.flags.insert(name);
            continue;
        }
        if (!value_options.contains(name)) {
            usage_error("unknown option --" + name);
        }
        std::string value;
        if (inline_value) {
            value = *inline_value;
        } else {
            if (i + 1 >= args.size()) {
                usage_error("option --" + name + " requires a value");
            }
            value = args[++i];
        }
        options.values[name].push_back(std::move(value));
    }
    return options;
}

std::optional<std::string> option(
    const Options& options, std::initializer_list<std::string_view> names) {
    std::optional<std::string> found;
    for (const std::string_view name : names) {
        const auto it = options.values.find(std::string(name));
        if (it == options.values.end()) {
            continue;
        }
        if (it->second.size() > 1) {
            usage_error("option --" + std::string(name) + " was provided twice");
        }
        if (found) {
            usage_error("conflicting options were provided");
        }
        found = it->second.front();
    }
    return found;
}

std::optional<std::uint64_t> version_option(const Options& options) {
    const auto text = option(options, {"version"});
    if (!text) {
        return std::nullopt;
    }
    std::uint64_t version = 0;
    const auto result = std::from_chars(text->data(),
                                        text->data() + text->size(), version);
    if (result.ec != std::errc{} || result.ptr != text->data() + text->size() ||
        version == 0) {
        usage_error("--version must be a positive integer");
    }
    return version;
}

std::string read_file(const std::filesystem::path& path) {
    std::ifstream input(path, std::ios::binary);
    if (!input) {
        throw Error("cannot open file: " + path.string());
    }
    std::ostringstream contents;
    contents << input.rdbuf();
    return contents.str();
}

void print_publication_json(const fwaudit::Publication& publication) {
    Json output(Json::Object{});
    output["report_id"] = publication.report_id;
    output["version"] = publication.version;
    output["version_id"] = publication.version_id;
    output["directory"] = publication.directory.string();
    output["report"] = publication.report_path.string();
    output["report_sha256"] = publication.report_sha256;
    output["conclusion"] = publication.conclusion;
    output["frozen"] = true;
    std::cout << output.dump(2);
}

std::string version_label(std::uint64_t version) {
    std::ostringstream output;
    output << 'v' << std::setw(4) << std::setfill('0') << version;
    return output.str();
}

int command_publish(const std::vector<std::string>& args) {
    const auto options = parse_options(
        args,
        {"image", "firmware", "firmware-image", "store", "output", "out",
         "reports", "report-dir", "audit-input", "audit", "input", "findings",
         "audit-json", "report-id", "subject", "auditor", "conclusion",
         "rationale", "note", "version"},
        {"json", "help"});
    if (options.flags.contains("help")) {
        print_usage(std::cout);
        return 0;
    }

    fwaudit::PublishRequest request;
    if (auto image = option(options, {"image", "firmware", "firmware-image"})) {
        request.image = *image;
    }
    if (options.positional.size() > 1) {
        usage_error("publish accepts at most one positional image path");
    }
    if (request.image.empty() && !options.positional.empty()) {
        request.image = options.positional.front();
    }
    if (request.image.empty()) {
        usage_error("publish requires --image IMAGE");
    }
    if (auto store = option(options, {"store", "output", "out", "reports",
                                      "report-dir"})) {
        request.store = *store;
    }
    if (request.store.empty()) {
        usage_error("publish requires --store DIR");
    }
    if (auto audit = option(options, {"audit-input", "audit", "input",
                                      "findings", "audit-json"})) {
        request.audit_file = *audit;
    }
    if (auto report_id = option(options, {"report-id", "subject"})) {
        request.report_id = *report_id;
    }
    if (auto auditor = option(options, {"auditor"})) {
        request.auditor = *auditor;
    }
    if (auto conclusion = option(options, {"conclusion"})) {
        request.conclusion = *conclusion;
    }
    if (auto rationale = option(options, {"rationale"})) {
        request.rationale = *rationale;
    }
    if (auto note = option(options, {"note"})) {
        request.note = *note;
    }
    if (options.values.contains("version")) {
        usage_error("publish does not accept --version");
    }

    const fwaudit::Publication publication = fwaudit::publish_report(request);
    if (options.flags.contains("json")) {
        print_publication_json(publication);
    } else {
        std::cout << "published report_id=" << publication.report_id
                  << " version=" << publication.version
                  << " conclusion=" << publication.conclusion << "\n"
                  << "report: " << publication.report_path.string() << "\n"
                  << "report_sha256: " << publication.report_sha256 << "\n";
    }
    return 0;
}

int command_list(const std::vector<std::string>& args) {
    const auto options =
        parse_options(args, {"store", "output", "out", "reports", "report-dir",
                             "report-id", "subject"},
                      {"json", "help"});
    if (options.flags.contains("help")) {
        print_usage(std::cout);
        return 0;
    }
    if (!options.positional.empty()) {
        usage_error("list does not accept positional arguments");
    }
    const auto store = option(options, {"store", "output", "out", "reports",
                                        "report-dir"});
    if (!store) {
        usage_error("list requires --store DIR");
    }
    const auto filter = option(options, {"report-id", "subject"});
    auto reports = fwaudit::list_reports(*store);
    if (filter) {
        reports.erase(
            std::remove_if(reports.begin(), reports.end(),
                           [&](const fwaudit::ReportSummary& report) {
                               return report.report_id != *filter;
                           }),
            reports.end());
    }

    if (options.flags.contains("json")) {
        Json output(Json::Object{});
        output["schema"] = "fwaudit.report-list/v1";
        Json entries(Json::Array{});
        for (const auto& report : reports) {
            Json entry(Json::Object{});
            entry["report_id"] = report.report_id;
            entry["version"] = report.version;
            entry["version_id"] = version_label(report.version);
            entry["conclusion"] = report.conclusion;
            entry["published_at"] = report.published_at;
            entry["directory"] = report.directory.string();
            entries.push(std::move(entry));
        }
        output["reports"] = std::move(entries);
        std::cout << output.dump(2);
    } else {
        for (const auto& report : reports) {
            std::cout << report.report_id << "\t" << report.version << "\t"
                      << report.conclusion << "\t" << report.published_at << "\t"
                      << report.directory.string() << "\n";
        }
    }
    return 0;
}

int command_show(const std::vector<std::string>& args) {
    const auto options = parse_options(
        args, {"store", "output", "out", "reports", "report-dir", "report-id",
               "subject", "version"},
        {"json", "markdown", "help"});
    if (options.flags.contains("help")) {
        print_usage(std::cout);
        return 0;
    }
    if (!options.positional.empty()) {
        usage_error("show does not accept positional arguments");
    }
    if (options.flags.contains("json") && options.flags.contains("markdown")) {
        usage_error("show accepts either --json or --markdown, not both");
    }
    const auto store = option(options, {"store", "output", "out", "reports",
                                        "report-dir"});
    if (!store) {
        usage_error("show requires --store DIR");
    }
    const auto version = version_option(options);
    auto report_id = option(options, {"report-id", "subject"});
    if (!report_id) {
        const auto reports = fwaudit::list_reports(*store);
        std::set<std::string> ids;
        for (const auto& report : reports) ids.insert(report.report_id);
        if (ids.size() != 1) {
            usage_error("show requires --report-id when the store has zero or "
                        "multiple report lineages");
        }
        report_id = *ids.begin();
    }
    const auto directory =
        fwaudit::resolve_report_version(*store, *report_id, version);
    if (options.flags.contains("markdown")) {
        std::cout << read_file(directory / "report.md");
    } else {
        std::cout << fwaudit::read_report(directory).dump(2);
    }
    return 0;
}

int command_verify(const std::vector<std::string>& args) {
    const auto options =
        parse_options(args, {"store", "output", "out", "reports", "report-dir"},
                      {"json", "help"});
    if (options.flags.contains("help")) {
        print_usage(std::cout);
        return 0;
    }
    if (!options.positional.empty()) {
        usage_error("verify does not accept positional arguments");
    }
    const auto store = option(options, {"store", "output", "out", "reports",
                                        "report-dir"});
    if (!store) {
        usage_error("verify requires --store DIR");
    }
    std::vector<std::string> errors;
    const bool ok = fwaudit::verify_store(*store, errors);
    if (options.flags.contains("json")) {
        Json output(Json::Object{});
        output["schema"] = "fwaudit.verify-result/v1";
        output["ok"] = ok;
        Json error_array(Json::Array{});
        for (const std::string& error : errors) error_array.push(error);
        output["errors"] = std::move(error_array);
        std::cout << output.dump(2);
    } else if (ok) {
        std::cout << "all published reports are intact and immutable\n";
    } else {
        for (const std::string& error : errors) {
            std::cerr << "verify: " << error << "\n";
        }
    }
    return ok ? 0 : kExitVerification;
}

} // namespace

int main(int argc, char** argv) {
    try {
        std::vector<std::string> arguments;
        for (int i = 1; i < argc; ++i) {
            arguments.emplace_back(argv[i]);
        }
        if (arguments.empty()) {
            print_usage(std::cerr);
            return kExitUsage;
        }
        if (arguments.front() == "--version") {
            std::cout << "fw-audit-report 1.0.0\n";
            return 0;
        }
        if (arguments.front() == "--help" || arguments.front() == "-h" ||
            arguments.front() == "help") {
            print_usage(std::cout);
            return 0;
        }

        std::string command = arguments.front();
        if (!command.empty() && command.front() == '-') {
            command = "publish";
        } else {
            arguments.erase(arguments.begin());
        }
        if (command == "publish" || command == "audit" || command == "scan") {
            return command_publish(arguments);
        }
        if (command == "list" || command == "ls") {
            return command_list(arguments);
        }
        if (command == "show" || command == "get") {
            return command_show(arguments);
        }
        if (command == "verify") {
            return command_verify(arguments);
        }
        usage_error("unknown command '" + command + "'");
    } catch (const fwaudit::Error& error) {
        std::cerr << "fw-audit-report: " << error.what() << "\n";
        const std::string message = error.what();
        return message.starts_with("usage:") ? kExitUsage : kExitError;
    } catch (const std::filesystem::filesystem_error& error) {
        std::cerr << "fw-audit-report: filesystem error: " << error.what() << "\n";
        return kExitError;
    } catch (const std::exception& error) {
        std::cerr << "fw-audit-report: " << error.what() << "\n";
        return kExitError;
    }
}
