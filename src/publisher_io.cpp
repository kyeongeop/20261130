#include "publisher_internal.hpp"

#include "fwaudit/error.hpp"

#include <algorithm>
#include <charconv>
#include <fstream>
#include <iomanip>
#include <sstream>
#include <system_error>

namespace fwaudit::detail {

std::string read_text_file(const std::filesystem::path& path) {
    std::ifstream input(path, std::ios::binary);
    if (!input) {
        throw Error("cannot open file: " + path.string());
    }
    std::ostringstream contents;
    contents << input.rdbuf();
    if (!input.good() && !input.eof()) {
        throw Error("failed while reading file: " + path.string());
    }
    return contents.str();
}

void write_new_file(const std::filesystem::path& path,
                    const std::string& contents) {
    std::ofstream output(path, std::ios::binary | std::ios::out | std::ios::trunc);
    if (!output) {
        throw Error("cannot create file: " + path.string());
    }
    output.write(contents.data(), static_cast<std::streamsize>(contents.size()));
    output.flush();
    if (!output) {
        throw Error("failed while writing file: " + path.string());
    }
}

Json read_json_file(const std::filesystem::path& path) {
    try {
        return Json::parse(read_text_file(path));
    } catch (const Error& error) {
        throw Error("cannot parse " + path.string() + ": " + error.what());
    }
}

std::optional<std::uint64_t> parse_version_name(const std::string& name) {
    if (name.size() < 5 || name[0] != 'v') {
        return std::nullopt;
    }
    for (std::size_t i = 1; i < name.size(); ++i) {
        if (name[i] < '0' || name[i] > '9') {
            return std::nullopt;
        }
    }
    std::uint64_t value = 0;
    const auto result = std::from_chars(name.data() + 1,
                                        name.data() + name.size(), value);
    if (result.ec != std::errc{} || result.ptr != name.data() + name.size() ||
        value == 0) {
        return std::nullopt;
    }
    return value;
}

std::string version_name(std::uint64_t version) {
    std::ostringstream output;
    output << 'v' << std::setw(4) << std::setfill('0') << version;
    return output.str();
}

std::vector<std::uint64_t> version_numbers(
    const std::filesystem::path& directory) {
    std::vector<std::uint64_t> versions;
    std::error_code error;
    if (!std::filesystem::exists(directory, error)) {
        return versions;
    }
    std::filesystem::directory_iterator iterator(directory, error);
    if (error) {
        throw Error("cannot list report directory: " + directory.string() +
                    ": " + error.message());
    }
    const std::filesystem::directory_iterator end;
    for (; iterator != end; iterator.increment(error)) {
        const auto& entry = *iterator;
        if (!entry.is_directory(error) || error) {
            error.clear();
            continue;
        }
        if (auto version = parse_version_name(entry.path().filename().string())) {
            versions.push_back(*version);
        }
    }
    if (error) {
        throw Error("cannot list report directory: " + directory.string() +
                    ": " + error.message());
    }
    std::sort(versions.begin(), versions.end());
    return versions;
}

std::string validate_report_id(const std::string& report_id) {
    if (report_id.empty() || report_id.size() > 128) {
        throw Error("report id must contain between 1 and 128 characters");
    }
    if (report_id == "." || report_id == ".." ||
        report_id.front() == '.') {
        throw Error("report id must not start with a dot");
    }
    for (const char c : report_id) {
        const bool safe = (c >= 'a' && c <= 'z') ||
                          (c >= 'A' && c <= 'Z') ||
                          (c >= '0' && c <= '9') || c == '-' || c == '_' ||
                          c == '.';
        if (!safe) {
            throw Error("report id contains an unsafe character: " +
                        std::string(1, c));
        }
    }
    return report_id;
}

Json load_publication(const std::filesystem::path& version_directory) {
    Json publication =
        read_json_file(version_directory / "publication.json");
    if (!publication.is_object()) {
        throw Error("publication metadata is not an object");
    }
    return publication;
}

} // namespace fwaudit::detail
