#include "image.h"

#include "sha256.h"

#include <archive.h>
#include <archive_entry.h>

#include <algorithm>
#include <array>
#include <cerrno>
#include <fstream>
#include <memory>
#include <stdexcept>
#include <string_view>
#include <sys/stat.h>
#include <system_error>
#include <utility>

namespace firmware_diff::detail {
namespace {

namespace fs = std::filesystem;

constexpr std::size_t kIoBlockSize = 64 * 1024;

[[noreturn]] void fail(const std::string& message) {
    throw std::runtime_error(message);
}

class ArchiveHandle {
public:
    ArchiveHandle() : handle_(archive_read_new()) {
        if (handle_ == nullptr) {
            fail("libarchive: unable to allocate read handle");
        }
        archive_read_support_filter_all(handle_);
        archive_read_support_format_all(handle_);
        archive_read_support_format_raw(handle_);
    }

    ~ArchiveHandle() {
        if (handle_ != nullptr) {
            archive_read_free(handle_);
        }
    }

    ArchiveHandle(const ArchiveHandle&) = delete;
    ArchiveHandle& operator=(const ArchiveHandle&) = delete;

    archive* get() const noexcept { return handle_; }

    void open(const fs::path& path) {
        const auto result =
            archive_read_open_filename(handle_, path.c_str(), kIoBlockSize);
        if (result != ARCHIVE_OK) {
            fail("libarchive: cannot open '" + path.string() + "': " +
                 error_string());
        }
    }

    bool next(archive_entry** entry) {
        const auto result = archive_read_next_header(handle_, entry);
        if (result == ARCHIVE_EOF) {
            return false;
        }
        if (result != ARCHIVE_OK && result != ARCHIVE_WARN) {
            fail("libarchive: cannot read header: " + error_string());
        }
        return true;
    }

    std::string error_string() const {
        const char* message = archive_error_string(handle_);
        return message == nullptr ? "unknown archive error" : message;
    }

private:
    archive* handle_ = nullptr;
};

std::string entry_pathname(archive_entry* entry) {
    const char* utf8 = archive_entry_pathname_utf8(entry);
    if (utf8 != nullptr && *utf8 != '\0') {
        return utf8;
    }
    const char* raw = archive_entry_pathname(entry);
    return raw == nullptr ? std::string{} : std::string(raw);
}

std::string entry_symlink(archive_entry* entry) {
    const char* utf8 = archive_entry_symlink_utf8(entry);
    if (utf8 != nullptr) {
        return utf8;
    }
    const char* raw = archive_entry_symlink(entry);
    return raw == nullptr ? std::string{} : std::string(raw);
}

std::string entry_hardlink(archive_entry* entry) {
    const char* utf8 = archive_entry_hardlink_utf8(entry);
    if (utf8 != nullptr) {
        return utf8;
    }
    const char* raw = archive_entry_hardlink(entry);
    return raw == nullptr ? std::string{} : std::string(raw);
}

EntryType type_from_mode(mode_t mode) {
    if (S_ISREG(mode)) {
        return EntryType::regular;
    }
    if (S_ISDIR(mode)) {
        return EntryType::directory;
    }
    if (S_ISLNK(mode)) {
        return EntryType::symlink;
    }
    return EntryType::other;
}

bool is_raw_archive(const ArchiveHandle& archive) {
    const auto format = archive_format(archive.get());
    return (format & ARCHIVE_FORMAT_BASE_MASK) == ARCHIVE_FORMAT_RAW;
}

std::string strip_container_suffix(const fs::path& path) {
    static constexpr std::array<std::string_view, 15> kSuffixes = {
        ".tar.gz", ".tar.bz2", ".tar.xz", ".tar.zst",
        ".tgz",    ".tbz2",    ".txz",   ".tzst",
        ".gz",     ".bz2",     ".xz",    ".zst",
        ".lz4",    ".zstd",    ".Z",
    };
    auto name = path.filename().string();
    for (const auto suffix : kSuffixes) {
        if (name.size() > suffix.size() &&
            name.ends_with(suffix)) {
            name.resize(name.size() - suffix.size());
            return name;
        }
    }
    return name;
}

struct DigestResult {
    std::string sha256;
    std::uint64_t size = 0;
};

DigestResult digest_archive_entry(const ArchiveHandle& archive) {
    Sha256 digest;
    std::array<char, kIoBlockSize> buffer{};
    std::uint64_t size = 0;
    for (;;) {
        const auto count =
            archive_read_data(archive.get(), buffer.data(), buffer.size());
        if (count == 0) {
            break;
        }
        if (count < 0) {
            fail("libarchive: cannot read entry data: " +
                 archive.error_string());
        }
        digest.update(buffer.data(), static_cast<std::size_t>(count));
        size += static_cast<std::uint64_t>(count);
    }
    return {digest.final_hex(), size};
}

std::map<std::string, EntryMetadata> scan_archive(const fs::path& path) {
    ArchiveHandle archive;
    archive.open(path);
    std::map<std::string, EntryMetadata> entries;
    archive_entry* entry = nullptr;
    bool first_entry = true;
    while (archive.next(&entry)) {
        const bool raw = first_entry && is_raw_archive(archive);
        first_entry = false;
        auto archive_path = entry_pathname(entry);
        auto key = raw ? strip_container_suffix(path)
                       : normalize_entry_path(std::move(archive_path));
        if (key.empty()) {
            continue;
        }

        EntryMetadata metadata;
        const auto mode = archive_entry_mode(entry);
        metadata.type = type_from_mode(mode);
        metadata.permissions =
            static_cast<std::uint32_t>(archive_entry_perm(entry));
        metadata.size = static_cast<std::uint64_t>(
            std::max<la_int64_t>(0, archive_entry_size(entry)));

        const auto hardlink = entry_hardlink(entry);
        if (!hardlink.empty()) {
            metadata.type = EntryType::hardlink;
            metadata.link_target = normalize_entry_path(hardlink);
        } else if (metadata.type == EntryType::symlink) {
            metadata.link_target = entry_symlink(entry);
        }

        if (metadata.type == EntryType::regular) {
            auto content = digest_archive_entry(archive);
            metadata.sha256 = std::move(content.sha256);
            metadata.size = content.size;
        }

        const auto [it, inserted] =
            entries.emplace(std::move(key), std::move(metadata));
        if (!inserted) {
            fail("archive contains duplicate path: " + it->first);
        }
    }
    return entries;
}

DigestResult digest_disk_file(const fs::path& path) {
    std::ifstream input(path, std::ios::binary);
    if (!input) {
        fail("cannot open file for reading: " + path.string());
    }
    Sha256 digest;
    std::array<char, kIoBlockSize> buffer{};
    std::uint64_t size = 0;
    while (input) {
        input.read(buffer.data(), static_cast<std::streamsize>(buffer.size()));
        const auto count = input.gcount();
        if (count > 0) {
            digest.update(buffer.data(), static_cast<std::size_t>(count));
            size += static_cast<std::uint64_t>(count);
        }
    }
    if (!input.eof()) {
        fail("error while reading file: " + path.string());
    }
    return {digest.final_hex(), size};
}

EntryMetadata scan_directory_entry(const fs::directory_entry& item) {
    EntryMetadata metadata;
    const auto status = item.symlink_status();
    if (fs::is_regular_file(status)) {
        metadata.type = EntryType::regular;
    } else if (fs::is_directory(status)) {
        metadata.type = EntryType::directory;
    } else if (fs::is_symlink(status)) {
        metadata.type = EntryType::symlink;
    } else {
        metadata.type = EntryType::other;
    }
    metadata.permissions =
        static_cast<std::uint32_t>(status.permissions());

    if (metadata.type == EntryType::symlink) {
        metadata.link_target = fs::read_symlink(item.path()).string();
        metadata.size = metadata.link_target.size();
    } else if (metadata.type == EntryType::regular) {
        auto content = digest_disk_file(item.path());
        metadata.sha256 = std::move(content.sha256);
        metadata.size = content.size;
    }
    return metadata;
}

std::map<std::string, EntryMetadata> scan_directory(const fs::path& root) {
    std::map<std::string, EntryMetadata> entries;
    std::error_code error;
    fs::recursive_directory_iterator iterator(
        root, fs::directory_options::none, error);
    if (error) {
        fail("cannot scan directory '" + root.string() + "': " +
             error.message());
    }
    const fs::recursive_directory_iterator end;
    while (iterator != end) {
        const auto& item = *iterator;
        const auto relative = item.path().lexically_relative(root);
        auto key = normalize_entry_path(relative.generic_string());
        if (!key.empty()) {
            auto metadata = scan_directory_entry(item);
            const auto [it, inserted] =
                entries.emplace(std::move(key), std::move(metadata));
            if (!inserted) {
                fail("duplicate path while scanning: " + it->first);
            }
        }
        iterator.increment(error);
        if (error) {
            fail("error while scanning '" + root.string() + "': " +
                 error.message());
        }
    }
    return entries;
}

class FileReader final : public ContentReader {
public:
    explicit FileReader(const fs::path& path)
        : input_(path, std::ios::binary) {
        if (!input_) {
            fail("cannot open file for reading: " + path.string());
        }
    }

    std::size_t read(char* data, std::size_t capacity) override {
        input_.read(data, static_cast<std::streamsize>(capacity));
        const auto count = input_.gcount();
        if (count < 0) {
            fail("negative read count");
        }
        if (!input_ && !input_.eof()) {
            fail("error while reading firmware file");
        }
        return static_cast<std::size_t>(count);
    }

private:
    std::ifstream input_;
};

class DirectoryImage final : public Image {
public:
    explicit DirectoryImage(const fs::path& root)
        : root_(root), entries_(scan_directory(root)) {}

    const std::map<std::string, EntryMetadata>& entries() const override {
        return entries_;
    }

    std::unique_ptr<ContentReader>
    open_content(const std::string& path) const override {
        return std::make_unique<FileReader>(root_ / fs::path(path));
    }

private:
    fs::path root_;
    std::map<std::string, EntryMetadata> entries_;
};

class ArchiveReader final : public ContentReader {
public:
    ArchiveReader(const fs::path& archive_path, const std::string& target)
        : archive_(), target_(target) {
        archive_.open(archive_path);
        archive_entry* entry = nullptr;
        bool first_entry = true;
        while (archive_.next(&entry)) {
            const bool raw = first_entry && is_raw_archive(archive_);
            first_entry = false;
            const auto key =
                raw ? strip_container_suffix(archive_path)
                    : normalize_entry_path(entry_pathname(entry));
            if (key == target_) {
                found_ = true;
                return;
            }
        }
        fail("archive entry disappeared while opening: " + target);
    }

    std::size_t read(char* data, std::size_t capacity) override {
        if (!found_) {
            return 0;
        }
        const auto count =
            archive_read_data(archive_.get(), data, capacity);
        if (count < 0) {
            fail("libarchive: cannot read entry data: " +
                 archive_.error_string());
        }
        return static_cast<std::size_t>(count);
    }

private:
    ArchiveHandle archive_;
    std::string target_;
    bool found_ = false;
};

class ArchiveImage final : public Image {
public:
    ArchiveImage(const fs::path& path,
                 std::map<std::string, EntryMetadata> entries)
        : path_(path), entries_(std::move(entries)) {}

    const std::map<std::string, EntryMetadata>& entries() const override {
        return entries_;
    }

    std::unique_ptr<ContentReader>
    open_content(const std::string& path) const override {
        return std::make_unique<ArchiveReader>(path_, path);
    }

private:
    fs::path path_;
    std::map<std::string, EntryMetadata> entries_;
};

class SingleFileImage final : public Image {
public:
    explicit SingleFileImage(const fs::path& path) {
        EntryMetadata metadata;
        metadata.type = EntryType::regular;
        const auto status = fs::status(path);
        metadata.permissions =
            static_cast<std::uint32_t>(status.permissions());
        auto content = digest_disk_file(path);
        metadata.sha256 = std::move(content.sha256);
        metadata.size = content.size;
        entries_.emplace(normalize_entry_path(path.filename().string()),
                         std::move(metadata));
        root_ = path;
    }

    const std::map<std::string, EntryMetadata>& entries() const override {
        return entries_;
    }

    std::unique_ptr<ContentReader>
    open_content(const std::string&) const override {
        return std::make_unique<FileReader>(root_);
    }

private:
    fs::path root_;
    std::map<std::string, EntryMetadata> entries_;
};

class SingleSymlinkImage final : public Image {
public:
    explicit SingleSymlinkImage(const fs::path& path) {
        EntryMetadata metadata;
        metadata.type = EntryType::symlink;
        metadata.link_target = fs::read_symlink(path).string();
        metadata.size = metadata.link_target.size();
        auto status = fs::symlink_status(path);
        metadata.permissions =
            static_cast<std::uint32_t>(status.permissions());
        entries_.emplace(normalize_entry_path(path.filename().string()),
                         std::move(metadata));
    }

    const std::map<std::string, EntryMetadata>& entries() const override {
        return entries_;
    }

    std::unique_ptr<ContentReader>
    open_content(const std::string&) const override {
        fail("symlink entries do not have inline content");
    }

private:
    std::map<std::string, EntryMetadata> entries_;
};

} // namespace

std::string normalize_entry_path(std::string path) {
    std::replace(path.begin(), path.end(), '\\', '/');
    while (path.starts_with("./")) {
        path.erase(0, 2);
    }
    while (!path.empty() && path.front() == '/') {
        path.erase(path.begin());
    }
    while (path.size() > 1 && path.back() == '/') {
        path.pop_back();
    }
    if (path.empty() || path == ".") {
        return {};
    }

    fs::path normalized = fs::path(path).lexically_normal();
    if (normalized.is_absolute()) {
        fail("absolute path is not allowed in firmware image: " + path);
    }
    for (const auto& component : normalized) {
        if (component == "..") {
            fail("parent traversal is not allowed in firmware image: " + path);
        }
    }
    auto result = normalized.generic_string();
    if (result == ".") {
        return {};
    }
    return result;
}

std::unique_ptr<Image> open_image(const fs::path& path) {
    std::error_code error;
    const auto status = fs::status(path, error);
    if (error) {
        fail("cannot inspect firmware source '" + path.string() + "': " +
             error.message());
    }
    if (fs::is_directory(status)) {
        return std::make_unique<DirectoryImage>(path);
    }
    if (fs::is_symlink(fs::symlink_status(path, error))) {
        if (error) {
            fail("cannot inspect firmware source '" + path.string() + "': " +
                 error.message());
        }
        return std::make_unique<SingleSymlinkImage>(path);
    }
    if (fs::is_regular_file(status)) {
        auto entries = scan_archive(path);
        if (!entries.empty()) {
            return std::make_unique<ArchiveImage>(path, std::move(entries));
        }
        return std::make_unique<SingleFileImage>(path);
    }
    fail("unsupported firmware source type: " + path.string());
}

} // namespace firmware_diff::detail
