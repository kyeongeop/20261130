#include "fuzzlab/corpus_store.hpp"

#include "fuzzlab/sha256.hpp"
#include "fuzzlab/time_utils.hpp"

#include <algorithm>
#include <array>
#include <atomic>
#include <cctype>
#include <charconv>
#include <fstream>
#include <limits>
#include <map>
#include <set>
#include <sstream>
#include <stdexcept>
#include <system_error>
#include <utility>

namespace fuzzlab {
namespace {

constexpr std::string_view kManifestHeader = "fuzzlab-corpus\t1";
constexpr std::size_t kIoBufferSize = 64 * 1024;

bool is_hex(char value) {
    return (value >= '0' && value <= '9') || (value >= 'a' && value <= 'f') ||
           (value >= 'A' && value <= 'F');
}

char to_lower(char value) {
    return static_cast<char>(
        std::tolower(static_cast<unsigned char>(value)));
}

std::string lower_ascii(std::string value) {
    std::transform(value.begin(), value.end(), value.begin(),
                   [](char character) { return to_lower(character); });
    return value;
}

std::string trim_ascii(std::string_view value) {
    std::size_t begin = 0;
    std::size_t end = value.size();
    while (begin < end && std::isspace(
                              static_cast<unsigned char>(value[begin])) != 0) {
        ++begin;
    }
    while (end > begin && std::isspace(
                             static_cast<unsigned char>(value[end - 1])) != 0) {
        --end;
    }
    return std::string(value.substr(begin, end - begin));
}

std::vector<std::string> split(std::string_view value, char separator) {
    std::vector<std::string> parts;
    std::size_t begin = 0;
    for (;;) {
        const std::size_t end = value.find(separator, begin);
        if (end == std::string_view::npos) {
            parts.emplace_back(value.substr(begin));
            return parts;
        }
        parts.emplace_back(value.substr(begin, end - begin));
        begin = end + 1;
    }
}

std::string percent_encode(std::string_view value) {
    constexpr char kHex[] = "0123456789ABCDEF";
    std::string result;
    result.reserve(value.size());
    for (unsigned char character : value) {
        const bool safe =
            std::isalnum(character) != 0 || character == '-' ||
            character == '_' || character == '.' || character == '~' ||
            character == '/';
        if (safe) {
            result.push_back(static_cast<char>(character));
        } else {
            result.push_back('%');
            result.push_back(kHex[character >> 4U]);
            result.push_back(kHex[character & 0x0fU]);
        }
    }
    return result;
}

int hex_value(char character) {
    if (character >= '0' && character <= '9') {
        return character - '0';
    }
    if (character >= 'a' && character <= 'f') {
        return character - 'a' + 10;
    }
    if (character >= 'A' && character <= 'F') {
        return character - 'A' + 10;
    }
    return -1;
}

std::string percent_decode(std::string_view value) {
    std::string result;
    result.reserve(value.size());
    for (std::size_t i = 0; i < value.size(); ++i) {
        if (value[i] != '%') {
            result.push_back(value[i]);
            continue;
        }
        if (i + 2 >= value.size()) {
            throw std::runtime_error("truncated percent escape in manifest");
        }
        const int high = hex_value(value[i + 1]);
        const int low = hex_value(value[i + 2]);
        if (high < 0 || low < 0) {
            throw std::runtime_error("invalid percent escape in manifest");
        }
        result.push_back(static_cast<char>((high << 4) | low));
        i += 2;
    }
    return result;
}

template <typename Integer>
Integer parse_integer(std::string_view text, const char* field_name) {
    Integer value{};
    const auto [end, error] =
        std::from_chars(text.data(), text.data() + text.size(), value);
    if (error != std::errc{} || end != text.data() + text.size()) {
        throw std::runtime_error(std::string("invalid ") + field_name +
                                 " in manifest");
    }
    return value;
}

void validate_digest(std::string_view digest) {
    if (digest.size() != 64 ||
        !std::all_of(digest.begin(), digest.end(), is_hex)) {
        throw std::invalid_argument("sample digest must be 64 hex characters");
    }
}

std::string join_tags(const std::vector<std::string>& tags) {
    std::string result;
    for (std::size_t i = 0; i < tags.size(); ++i) {
        if (i != 0) {
            result.push_back(',');
        }
        result += percent_encode(tags[i]);
    }
    return result;
}

std::vector<std::string> decode_tags(std::string_view encoded) {
    std::vector<std::string> result;
    if (encoded.empty()) {
        return result;
    }
    for (const std::string& item : split(encoded, ',')) {
        result.push_back(percent_decode(item));
    }
    return result;
}

std::filesystem::path normalized_absolute(const std::filesystem::path& path) {
    std::error_code error;
    auto absolute = std::filesystem::absolute(path, error);
    if (error) {
        return path.lexically_normal();
    }
    return absolute.lexically_normal();
}

bool path_is_within(const std::filesystem::path& candidate,
                    const std::filesystem::path& parent) {
    const auto normalized_candidate = normalized_absolute(candidate);
    const auto normalized_parent = normalized_absolute(parent);
    auto candidate_it = normalized_candidate.begin();
    for (auto parent_it = normalized_parent.begin();
         parent_it != normalized_parent.end(); ++parent_it, ++candidate_it) {
        if (candidate_it == normalized_candidate.end() ||
            *candidate_it != *parent_it) {
            return false;
        }
    }
    return true;
}

void sort_and_unique_tags(std::vector<std::string>& tags) {
    std::sort(tags.begin(), tags.end());
    tags.erase(std::unique(tags.begin(), tags.end()), tags.end());
}

void sort_paths(std::vector<ObservedPath>& paths) {
    std::sort(paths.begin(), paths.end(),
              [](const ObservedPath& left, const ObservedPath& right) {
                  if (left.first_seen_ns != right.first_seen_ns) {
                      return left.first_seen_ns < right.first_seen_ns;
                  }
                  return left.path < right.path;
              });
}

struct CopiedFile {
    std::string digest;
    std::uint64_t size = 0;
    std::filesystem::path temporary;
};

void collect_regular_files(const std::filesystem::path& input,
                           const std::filesystem::path& store_root,
                           std::set<std::string>& sources,
                           std::vector<std::string>& errors) {
    std::error_code error;
    const auto status = std::filesystem::status(input, error);
    if (error) {
        errors.push_back("cannot inspect " + input.string() + ": " +
                         error.message());
        return;
    }
    if (!std::filesystem::exists(status)) {
        errors.push_back("input does not exist: " + input.string());
        return;
    }
    if (path_is_within(input, store_root)) {
        errors.push_back("refusing to import from the corpus store: " +
                         input.string());
        return;
    }
    if (std::filesystem::is_regular_file(status)) {
        sources.insert(normalized_absolute(input).string());
        return;
    }
    if (!std::filesystem::is_directory(status)) {
        errors.push_back("input is not a regular file or directory: " +
                         input.string());
        return;
    }

    std::filesystem::recursive_directory_iterator iterator(
        input, std::filesystem::directory_options::skip_permission_denied,
        error);
    const std::filesystem::recursive_directory_iterator end;
    if (error) {
        errors.push_back("cannot traverse " + input.string() + ": " +
                         error.message());
        return;
    }

    while (iterator != end) {
        const auto entry_path = iterator->path();
        if (path_is_within(entry_path, store_root)) {
            if (iterator->is_directory(error)) {
                iterator.disable_recursion_pending();
            }
            error.clear();
            iterator.increment(error);
            continue;
        }

        if (iterator->is_regular_file(error)) {
            sources.insert(normalized_absolute(entry_path).string());
        } else if (error) {
            errors.push_back("cannot inspect " + entry_path.string() + ": " +
                             error.message());
            error.clear();
        }
        iterator.increment(error);
        if (error) {
            errors.push_back("cannot continue traversing " + input.string() +
                             ": " + error.message());
            error.clear();
        }
    }
}

CopiedFile copy_with_digest(const std::filesystem::path& source,
                            const std::filesystem::path& temporary_directory) {
    static std::atomic<std::uint64_t> sequence{0};
    const std::string filename =
        "import-" + std::to_string(now_ns()) + "-" +
        std::to_string(sequence.fetch_add(1, std::memory_order_relaxed)) +
        ".part";
    const auto temporary = temporary_directory / filename;

    std::ifstream input(source, std::ios::binary);
    if (!input) {
        throw std::runtime_error("cannot open input file: " + source.string());
    }
    std::ofstream output(temporary, std::ios::binary | std::ios::trunc);
    if (!output) {
        throw std::runtime_error("cannot create temporary import file: " +
                                 temporary.string());
    }

    Sha256 digest;
    std::array<char, kIoBufferSize> buffer{};
    std::uint64_t size = 0;
    try {
        while (input) {
            input.read(buffer.data(),
                       static_cast<std::streamsize>(buffer.size()));
            const std::streamsize read = input.gcount();
            if (read <= 0) {
                break;
            }
            output.write(buffer.data(), read);
            if (!output) {
                throw std::runtime_error("failed while copying " +
                                         source.string());
            }
            digest.update(std::span<const std::uint8_t>(
                reinterpret_cast<const std::uint8_t*>(buffer.data()),
                static_cast<std::size_t>(read)));
            size += static_cast<std::uint64_t>(read);
        }
        if (!input.eof()) {
            throw std::runtime_error("failed while reading " + source.string());
        }
        output.flush();
        if (!output) {
            throw std::runtime_error("failed while writing temporary copy of " +
                                     source.string());
        }
    } catch (...) {
        output.close();
        std::filesystem::remove(temporary);
        throw;
    }
    output.close();
    if (!output) {
        std::filesystem::remove(temporary);
        throw std::runtime_error("failed to close temporary copy of " +
                                 source.string());
    }

    return {to_hex(digest.finish()), size, temporary};
}

bool install_object(const CopiedFile& copied,
                    const std::filesystem::path& destination) {
    std::error_code error;
    std::filesystem::create_directories(destination.parent_path(), error);
    if (error) {
        throw std::runtime_error("cannot create object directory: " +
                                 error.message());
    }

    if (std::filesystem::exists(destination, error) && !error) {
        const auto existing_size = std::filesystem::file_size(destination, error);
        if (!error && existing_size == copied.size) {
            std::filesystem::remove(copied.temporary);
            return false;
        }
        error.clear();
        std::filesystem::remove(destination, error);
        if (error) {
            throw std::runtime_error("cannot replace damaged corpus object " +
                                     destination.string() + ": " +
                                     error.message());
        }
    }
    error.clear();

    std::filesystem::rename(copied.temporary, destination, error);
    if (error) {
        if (std::filesystem::exists(destination)) {
            std::filesystem::remove(copied.temporary);
            return false;
        }
        std::filesystem::remove(copied.temporary);
        throw std::runtime_error("cannot store corpus object " +
                                 destination.string() + ": " +
                                 error.message());
    }
    return true;
}

std::pair<std::string, std::uint64_t> digest_file(
    const std::filesystem::path& path) {
    std::ifstream input(path, std::ios::binary);
    if (!input) {
        throw std::runtime_error("cannot open " + path.string());
    }
    Sha256 digest;
    std::array<char, kIoBufferSize> buffer{};
    std::uint64_t size = 0;
    while (input) {
        input.read(buffer.data(),
                   static_cast<std::streamsize>(buffer.size()));
        const std::streamsize read = input.gcount();
        if (read <= 0) {
            break;
        }
        digest.update(std::span<const std::uint8_t>(
            reinterpret_cast<const std::uint8_t*>(buffer.data()),
            static_cast<std::size_t>(read)));
        size += static_cast<std::uint64_t>(read);
    }
    if (!input.eof()) {
        throw std::runtime_error("failed while reading " + path.string());
    }
    return {to_hex(digest.finish()), size};
}

}  // namespace

std::string normalize_tag(std::string_view tag) {
    std::string result = trim_ascii(tag);
    if (result.empty()) {
        throw std::invalid_argument("tag must not be empty");
    }
    for (unsigned char character : result) {
        if (character < 0x20U || character == 0x7fU || character == ',' ||
            std::isspace(character) != 0) {
            throw std::invalid_argument(
                "tags must not contain commas, whitespace, or control bytes");
        }
    }
    return result;
}

CorpusStore::CorpusStore(std::filesystem::path root)
    : root_(std::move(root)) {}

const std::filesystem::path& CorpusStore::root() const noexcept {
    return root_;
}

std::filesystem::path CorpusStore::manifest_path() const {
    return root_ / "manifest.tsv";
}

std::filesystem::path CorpusStore::object_path(
    std::string_view digest) const {
    validate_digest(digest);
    return root_ / "objects" / std::string(digest.substr(0, 2)) /
           std::string(digest.substr(2));
}

void CorpusStore::initialize() {
    std::error_code error;
    std::filesystem::create_directories(root_ / "objects", error);
    if (error) {
        throw std::runtime_error("cannot create corpus store at " +
                                 root_.string() + ": " + error.message());
    }
    ensure_loaded();
    if (!std::filesystem::exists(manifest_path())) {
        save();
    }
}

void CorpusStore::ensure_loaded() const {
    if (!loaded_) {
        load();
        loaded_ = true;
    }
}

void CorpusStore::load() const {
    samples_.clear();
    const auto path = manifest_path();
    if (!std::filesystem::exists(path)) {
        return;
    }

    std::ifstream input(path);
    if (!input) {
        throw std::runtime_error("cannot open corpus manifest: " +
                                 path.string());
    }

    std::string header;
    if (!std::getline(input, header) || header != kManifestHeader) {
        throw std::runtime_error("unsupported or corrupt corpus manifest: " +
                                 path.string());
    }

    std::map<std::string, Sample> by_id;
    std::map<std::string, std::vector<ObservedPath>> paths_by_id;
    std::string line;
    std::size_t line_number = 1;
    while (std::getline(input, line)) {
        ++line_number;
        if (line.empty() || line[0] == '#') {
            continue;
        }
        const auto fields = split(line, '\t');
        try {
            if (fields[0] == "sample" && fields.size() == 6) {
                Sample sample;
                sample.digest = lower_ascii(fields[1]);
                validate_digest(sample.digest);
                sample.size = parse_integer<std::uint64_t>(fields[2], "size");
                sample.first_seen_ns =
                    parse_integer<std::int64_t>(fields[3], "first-seen time");
                sample.last_seen_ns =
                    parse_integer<std::int64_t>(fields[4], "last-seen time");
                sample.tags = decode_tags(fields[5]);
                for (const auto& tag : sample.tags) {
                    (void)normalize_tag(tag);
                }
                sort_and_unique_tags(sample.tags);
                if (!by_id.emplace(sample.digest, std::move(sample)).second) {
                    throw std::runtime_error("duplicate sample record");
                }
            } else if (fields[0] == "path" && fields.size() == 5) {
                ObservedPath observed;
                const std::string digest = lower_ascii(fields[1]);
                validate_digest(digest);
                observed.first_seen_ns =
                    parse_integer<std::int64_t>(fields[2], "path first-seen");
                observed.last_seen_ns =
                    parse_integer<std::int64_t>(fields[3], "path last-seen");
                observed.path = percent_decode(fields[4]);
                if (observed.path.empty()) {
                    throw std::runtime_error("empty path record");
                }
                paths_by_id[digest].push_back(std::move(observed));
            } else {
                throw std::runtime_error("unknown or malformed record");
            }
        } catch (const std::exception& error) {
            throw std::runtime_error("corpus manifest line " +
                                     std::to_string(line_number) + ": " +
                                     error.what());
        }
    }
    if (input.bad()) {
        throw std::runtime_error("error while reading corpus manifest");
    }

    for (auto& [digest, paths] : paths_by_id) {
        auto found = by_id.find(digest);
        if (found == by_id.end()) {
            throw std::runtime_error(
                "corpus manifest contains paths for unknown sample " + digest);
        }
        std::map<std::string, ObservedPath> merged;
        for (auto& observed : paths) {
            auto [it, inserted] = merged.emplace(observed.path, observed);
            if (!inserted) {
                it->second.first_seen_ns =
                    std::min(it->second.first_seen_ns, observed.first_seen_ns);
                it->second.last_seen_ns =
                    std::max(it->second.last_seen_ns, observed.last_seen_ns);
            }
        }
        for (auto& [unused, observed] : merged) {
            (void)unused;
            found->second.paths.push_back(std::move(observed));
        }
        sort_paths(found->second.paths);
    }

    samples_.reserve(by_id.size());
    for (auto& [unused, sample] : by_id) {
        (void)unused;
        samples_.push_back(std::move(sample));
    }
}

void CorpusStore::save() const {
    std::error_code error;
    std::filesystem::create_directories(root_, error);
    if (error) {
        throw std::runtime_error("cannot create corpus store: " +
                                 error.message());
    }

    auto samples = samples_;
    std::sort(samples.begin(), samples.end(),
              [](const Sample& left, const Sample& right) {
                  return left.digest < right.digest;
              });

    const auto target = manifest_path();
    const auto temporary = target.string() + ".tmp";
    {
        std::ofstream output(temporary, std::ios::binary | std::ios::trunc);
        if (!output) {
            throw std::runtime_error("cannot write corpus manifest: " +
                                     temporary);
        }
        output << kManifestHeader << '\n';
        for (const Sample& sample : samples) {
            output << "sample\t" << sample.digest << '\t' << sample.size
                   << '\t' << sample.first_seen_ns << '\t'
                   << sample.last_seen_ns << '\t' << join_tags(sample.tags)
                   << '\n';
            for (const ObservedPath& path : sample.paths) {
                output << "path\t" << sample.digest << '\t'
                       << path.first_seen_ns << '\t' << path.last_seen_ns
                       << '\t' << percent_encode(path.path) << '\n';
            }
        }
        output.flush();
        if (!output) {
            throw std::runtime_error("failed while writing corpus manifest");
        }
    }

    std::filesystem::rename(temporary, target, error);
    if (error) {
        std::filesystem::remove(target, error);
        error.clear();
        std::filesystem::rename(temporary, target, error);
    }
    if (error) {
        std::filesystem::remove(temporary);
        throw std::runtime_error("cannot replace corpus manifest: " +
                                 error.message());
    }
}

std::vector<Sample> CorpusStore::samples() const {
    ensure_loaded();
    auto result = samples_;
    std::sort(result.begin(), result.end(),
              [](const Sample& left, const Sample& right) {
                  if (left.first_seen_ns != right.first_seen_ns) {
                      return left.first_seen_ns < right.first_seen_ns;
                  }
                  return left.digest < right.digest;
              });
    return result;
}

std::vector<Sample> CorpusStore::samples_with_tags(
    const std::vector<std::string>& tags) const {
    std::vector<std::string> required;
    required.reserve(tags.size());
    for (const std::string& tag : tags) {
        required.push_back(normalize_tag(tag));
    }

    auto result = samples();
    result.erase(
        std::remove_if(result.begin(), result.end(),
                       [&required](const Sample& sample) {
                           for (const std::string& tag : required) {
                               if (std::find(sample.tags.begin(),
                                             sample.tags.end(),
                                             tag) == sample.tags.end()) {
                                   return true;
                               }
                           }
                           return false;
                       }),
        result.end());
    return result;
}

std::string CorpusStore::resolve(std::string_view selector) const {
    ensure_loaded();
    std::string value = trim_ascii(selector);
    if (value.starts_with("sha256:")) {
        value.erase(0, 7);
    }
    value = lower_ascii(value);
    if (value.empty() ||
        !std::all_of(value.begin(), value.end(), is_hex)) {
        throw std::invalid_argument(
            "sample selector must be a SHA-256 digest or hex prefix");
    }

    std::vector<std::string> matches;
    for (const Sample& sample : samples_) {
        if (sample.digest.starts_with(value)) {
            matches.push_back(sample.digest);
        }
    }
    if (matches.empty()) {
        throw std::runtime_error("no sample matches selector " + value);
    }
    if (matches.size() > 1) {
        throw std::runtime_error("sample selector " + value +
                                 " is ambiguous (" +
                                 std::to_string(matches.size()) +
                                 " matches); use more characters");
    }
    return matches.front();
}

std::optional<Sample> CorpusStore::find(std::string_view selector) const {
    ensure_loaded();
    const std::string digest = resolve(selector);
    const auto found =
        std::find_if(samples_.begin(), samples_.end(),
                     [&digest](const Sample& sample) {
                         return sample.digest == digest;
                     });
    if (found == samples_.end()) {
        return std::nullopt;
    }
    return *found;
}

ImportResult CorpusStore::import(
    const std::vector<std::filesystem::path>& inputs,
    const ImportOptions& options) {
    ensure_loaded();

    std::vector<std::string> requested_tags;
    requested_tags.reserve(options.tags.size());
    for (const std::string& tag : options.tags) {
        requested_tags.push_back(normalize_tag(tag));
    }
    sort_and_unique_tags(requested_tags);

    std::error_code error;
    std::filesystem::create_directories(root_ / "objects", error);
    if (error) {
        throw std::runtime_error("cannot create corpus store: " +
                                 error.message());
    }
    const auto temporary_directory = root_ / "tmp";
    std::filesystem::create_directories(temporary_directory, error);
    if (error) {
        throw std::runtime_error("cannot create temporary directory: " +
                                 error.message());
    }

    std::set<std::string> sources;
    ImportResult result;
    for (const auto& input : inputs) {
        collect_regular_files(input, root_, sources, result.errors);
    }
    result.files_scanned = sources.size();

    bool changed = false;
    for (const std::string& source_string : sources) {
        const std::filesystem::path source(source_string);
        CopiedFile copied;
        try {
            copied = copy_with_digest(source, temporary_directory);
        } catch (const std::exception& failure) {
            result.errors.push_back(failure.what());
            continue;
        }

        auto existing =
            std::find_if(samples_.begin(), samples_.end(),
                         [&copied](const Sample& sample) {
                             return sample.digest == copied.digest;
                         });
        const std::int64_t seen_at = now_ns();
        if (existing != samples_.end()) {
            try {
                install_object(copied, object_path(copied.digest));
            } catch (const std::exception& failure) {
                result.errors.push_back(failure.what());
                continue;
            }
            existing->last_seen_ns = std::max(existing->last_seen_ns, seen_at);

            auto observed =
                std::find_if(existing->paths.begin(), existing->paths.end(),
                             [&source_string](const ObservedPath& candidate) {
                                 return candidate.path == source_string;
                             });
            if (observed == existing->paths.end()) {
                existing->paths.push_back(
                    {source_string, seen_at, seen_at});
            } else {
                observed->last_seen_ns =
                    std::max(observed->last_seen_ns, seen_at);
            }
            sort_paths(existing->paths);

            existing->tags.insert(existing->tags.end(),
                                  requested_tags.begin(),
                                  requested_tags.end());
            sort_and_unique_tags(existing->tags);
            result.duplicate_files += 1;
            result.duplicate_ids.push_back(copied.digest);
            result.files.push_back({source_string, copied.digest, true});
            changed = true;
            continue;
        }

        try {
            install_object(copied, object_path(copied.digest));
        } catch (const std::exception& failure) {
            result.errors.push_back(failure.what());
            continue;
        }

        Sample sample;
        sample.digest = copied.digest;
        sample.size = copied.size;
        sample.first_seen_ns = seen_at;
        sample.last_seen_ns = seen_at;
        sample.tags = requested_tags;
        sample.paths.push_back({source_string, seen_at, seen_at});
        samples_.push_back(std::move(sample));
        result.new_samples += 1;
        result.new_ids.push_back(copied.digest);
        result.files.push_back({source_string, copied.digest, false});
        changed = true;
    }

    if (changed) {
        save();
    }
    return result;
}

Sample CorpusStore::add_tags(std::string_view selector,
                             const std::vector<std::string>& tags) {
    ensure_loaded();
    std::vector<std::string> normalized;
    normalized.reserve(tags.size());
    for (const std::string& tag : tags) {
        normalized.push_back(normalize_tag(tag));
    }

    const std::string digest = resolve(selector);
    auto found =
        std::find_if(samples_.begin(), samples_.end(),
                     [&digest](const Sample& sample) {
                         return sample.digest == digest;
                     });
    if (found == samples_.end()) {
        throw std::runtime_error("sample disappeared from the index");
    }
    found->tags.insert(found->tags.end(), normalized.begin(),
                       normalized.end());
    sort_and_unique_tags(found->tags);
    save();
    return *found;
}

Sample CorpusStore::remove_tags(std::string_view selector,
                                const std::vector<std::string>& tags) {
    ensure_loaded();
    std::vector<std::string> normalized;
    normalized.reserve(tags.size());
    for (const std::string& tag : tags) {
        normalized.push_back(normalize_tag(tag));
    }

    const std::string digest = resolve(selector);
    auto found =
        std::find_if(samples_.begin(), samples_.end(),
                     [&digest](const Sample& sample) {
                         return sample.digest == digest;
                     });
    if (found == samples_.end()) {
        throw std::runtime_error("sample disappeared from the index");
    }
    found->tags.erase(
        std::remove_if(found->tags.begin(), found->tags.end(),
                       [&normalized](const std::string& tag) {
                           return std::find(normalized.begin(),
                                            normalized.end(),
                                            tag) != normalized.end();
                       }),
        found->tags.end());
    save();
    return *found;
}

Sample CorpusStore::set_tags(std::string_view selector,
                             const std::vector<std::string>& tags) {
    ensure_loaded();
    std::vector<std::string> normalized;
    normalized.reserve(tags.size());
    for (const std::string& tag : tags) {
        normalized.push_back(normalize_tag(tag));
    }
    sort_and_unique_tags(normalized);

    const std::string digest = resolve(selector);
    auto found =
        std::find_if(samples_.begin(), samples_.end(),
                     [&digest](const Sample& sample) {
                         return sample.digest == digest;
                     });
    if (found == samples_.end()) {
        throw std::runtime_error("sample disappeared from the index");
    }
    found->tags = std::move(normalized);
    save();
    return *found;
}

VerifyResult CorpusStore::verify() const {
    ensure_loaded();
    VerifyResult result;
    for (const Sample& sample : samples_) {
        ++result.checked;
        const auto path = object_path(sample.digest);
        std::error_code error;
        if (!std::filesystem::is_regular_file(path, error) || error) {
            ++result.missing;
            result.errors.push_back("missing object " + sample.digest +
                                    " at " + path.string());
            continue;
        }
        try {
            const auto [digest, size] = digest_file(path);
            if (digest != sample.digest || size != sample.size) {
                ++result.corrupt;
                result.errors.push_back("corrupt object " + sample.digest +
                                        " at " + path.string());
            }
        } catch (const std::exception& failure) {
            ++result.corrupt;
            result.errors.push_back(failure.what());
        }
    }
    return result;
}

}  // namespace fuzzlab
