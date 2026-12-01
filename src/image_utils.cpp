#include "image_internal.hpp"

#include "fwaudit/error.hpp"
#include "fwaudit/sha256.hpp"

#include <algorithm>
#include <array>
#include <chrono>
#include <cctype>
#include <ctime>
#include <fstream>
#include <sstream>

namespace fwaudit::detail {

NormalizedPath normalize_image_path(std::string_view raw) {
    NormalizedPath result;
    if (raw.empty()) {
        result.valid = false;
        return result;
    }
    if (raw.front() == '/' || raw.starts_with("./")) {
        result.absolute = raw.front() == '/';
    }

    std::vector<std::string> parts;
    std::size_t start = 0;
    while (start <= raw.size()) {
        const std::size_t slash = raw.find('/', start);
        const std::size_t end = slash == std::string_view::npos ? raw.size() : slash;
        const std::string_view part = raw.substr(start, end - start);
        if (part.empty() || part == ".") {
            // Collapse repeated separators and redundant current-directory parts.
        } else if (part == "..") {
            result.traversal = true;
            if (!parts.empty()) {
                parts.pop_back();
            }
        } else {
            for (const char c : part) {
                if (c == '\0') {
                    result.valid = false;
                }
            }
            parts.emplace_back(part);
        }
        if (slash == std::string_view::npos) {
            break;
        }
        start = slash + 1;
    }

    result.path = "/";
    for (std::size_t i = 0; i < parts.size(); ++i) {
        if (i != 0) {
            result.path.push_back('/');
        }
        result.path += parts[i];
    }
    if (parts.empty()) {
        result.path = "/";
    }
    return result;
}

std::string file_sha256(const std::filesystem::path& path) {
    std::ifstream input(path, std::ios::binary);
    if (!input) {
        throw Error("cannot open file for hashing: " + path.string());
    }
    Sha256 hasher;
    std::array<char, 64 * 1024> buffer{};
    while (input) {
        input.read(buffer.data(), static_cast<std::streamsize>(buffer.size()));
        const std::streamsize count = input.gcount();
        if (count > 0) {
            hasher.update(buffer.data(), static_cast<std::size_t>(count));
        }
    }
    if (!input.eof()) {
        throw Error("failed while reading file for hashing: " + path.string());
    }
    return hasher.finish_hex();
}

std::string mode_string(std::uint32_t mode) {
    std::ostringstream output;
    output << '0' << std::oct << ((mode >> 9U) & 07U)
           << ((mode >> 6U) & 07U) << ((mode >> 3U) & 07U) << (mode & 07U);
    return output.str();
}

std::string file_type_name(unsigned filetype) {
    constexpr unsigned kRegular = 0100000U;
    constexpr unsigned kDirectory = 0040000U;
    constexpr unsigned kSymlink = 0120000U;
    constexpr unsigned kCharacter = 0020000U;
    constexpr unsigned kBlock = 0060000U;
    constexpr unsigned kFifo = 0010000U;
    constexpr unsigned kSocket = 0140000U;
    switch (filetype) {
    case kRegular: return "file";
    case kDirectory: return "directory";
    case kSymlink: return "symlink";
    case kCharacter: return "character-device";
    case kBlock: return "block-device";
    case kFifo: return "fifo";
    case kSocket: return "socket";
    default: return "unknown";
    }
}

std::string now_utc() {
    const auto now = std::chrono::system_clock::now();
    const std::time_t seconds = std::chrono::system_clock::to_time_t(now);
    std::tm utc{};
    gmtime_r(&seconds, &utc);
    char buffer[32]{};
    std::strftime(buffer, sizeof(buffer), "%Y-%m-%dT%H:%M:%SZ", &utc);
    return buffer;
}

std::string lower_ascii(std::string value) {
    std::transform(value.begin(), value.end(), value.begin(), [](unsigned char c) {
        return static_cast<char>(std::tolower(c));
    });
    return value;
}

bool starts_with(std::string_view text, std::string_view prefix) {
    return text.size() >= prefix.size() &&
           text.substr(0, prefix.size()) == prefix;
}

bool ends_with(std::string_view text, std::string_view suffix) {
    return text.size() >= suffix.size() &&
           text.substr(text.size() - suffix.size()) == suffix;
}

} // namespace fwaudit::detail
