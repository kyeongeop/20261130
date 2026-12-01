#include "fwperm/scanner.hpp"

#include <fstream>
#include <system_error>
#include <sys/stat.h>
#include <unistd.h>

#include <archive.h>
#include <archive_entry.h>

#include "fwperm/string_util.hpp"

namespace fwperm {

namespace {

constexpr size_t kCopyBufferSize = 64 * 1024;

std::string joinPath(const std::string& base, const std::string& child) {
    if (base.empty() || base == "/") {
        if (child.empty()) return "/";
        return child.starts_with('/') ? child : "/" + child;
    }
    if (child.empty()) return base;
    if (child.starts_with('/')) return base + child;
    if (base.ends_with('/')) return base + child;
    return base + "/" + child;
}

std::string formatName(int format_code) {
    switch (format_code) {
        case ARCHIVE_FORMAT_RAW: return "raw";
        case ARCHIVE_FORMAT_EMPTY: return "empty";
        default: break;
    }
    const int base = format_code & ARCHIVE_FORMAT_BASE_MASK;
    switch (base) {
        case ARCHIVE_FORMAT_TAR:
            if (format_code == ARCHIVE_FORMAT_TAR_GNUTAR) return "tar-gnu";
            if (format_code == ARCHIVE_FORMAT_TAR_PAX_INTERCHANGE ||
                format_code == ARCHIVE_FORMAT_TAR_PAX_RESTRICTED) {
                return "tar-pax";
            }
            if (format_code == ARCHIVE_FORMAT_TAR_USTAR) return "tar-ustar";
            return "tar";
        case ARCHIVE_FORMAT_CPIO:
            if (format_code == ARCHIVE_FORMAT_CPIO_SVR4_NOCRC) {
                return "cpio-newc";
            }
            if (format_code == ARCHIVE_FORMAT_CPIO_POSIX) return "cpio-posix";
            return "cpio";
        case ARCHIVE_FORMAT_ZIP: return "zip";
        case ARCHIVE_FORMAT_AR:
            return format_code == ARCHIVE_FORMAT_AR_BSD ? "ar-bsd" : "ar";
        case ARCHIVE_FORMAT_7ZIP: return "7zip";
        case ARCHIVE_FORMAT_CAB: return "cab";
        case ARCHIVE_FORMAT_LHA: return "lha";
        case ARCHIVE_FORMAT_RAR: return "rar";
        case ARCHIVE_FORMAT_ISO9660: return "iso9660";
        case ARCHIVE_FORMAT_MTREE: return "mtree";
        default: return "archive-" + std::to_string(format_code);
    }
}

std::string filterName(int filter_code) {
    switch (filter_code) {
        case ARCHIVE_FILTER_NONE: return "none";
        case ARCHIVE_FILTER_GZIP: return "gzip";
        case ARCHIVE_FILTER_BZIP2: return "bzip2";
        case ARCHIVE_FILTER_COMPRESS: return "compress";
        case ARCHIVE_FILTER_LZMA: return "lzma";
        case ARCHIVE_FILTER_XZ: return "xz";
        case ARCHIVE_FILTER_UU: return "uu";
        case ARCHIVE_FILTER_LZIP: return "lzip";
        case ARCHIVE_FILTER_LZOP: return "lzop";
        case ARCHIVE_FILTER_GRZIP: return "grzip";
        case ARCHIVE_FILTER_LZ4: return "lz4";
        case ARCHIVE_FILTER_ZSTD: return "zstd";
        default: return "filter-" + std::to_string(filter_code);
    }
}

FileType entryFileType(archive_entry* entry) {
    using EntryType = mode_t;
    const EntryType mode = archive_entry_filetype(entry);
    switch (mode & S_IFMT) {
        case S_IFREG: return FileType::Regular;
        case S_IFDIR: return FileType::Directory;
        case S_IFLNK: return FileType::Symlink;
        case S_IFBLK: return FileType::BlockDevice;
        case S_IFCHR: return FileType::CharDevice;
        case S_IFIFO: return FileType::Fifo;
        case S_IFSOCK: return FileType::Socket;
        default: return FileType::Other;
    }
}

}  // namespace

Scanner::Scanner(ScanOptions options) : options_(std::move(options)) {}

void Scanner::setCacheDirectory(std::filesystem::path cache_dir) {
    cache_dir_ = std::move(cache_dir);
    keep_nested_archives_ = true;
}

void Scanner::addWarning(const std::string& message) {
    warnings_.push_back(message);
}

bool Scanner::looksLikeArchive(const std::string& path) const {
    const std::string lowered = toLower(path);
    for (const std::string& suffix : options_.archive_suffixes) {
        if (endsWith(lowered, suffix)) return true;
    }
    return false;
}

ScanResult Scanner::scan(const std::vector<std::filesystem::path>& roots) {
    ScanResult result;
    for (const std::filesystem::path& root : roots) {
        std::error_code error;
        if (!std::filesystem::exists(root, error)) {
            result.error = "root does not exist: " + root.string();
            return result;
        }
        const std::string layer = root.filename().empty()
                                      ? root.string()
                                      : root.filename().string();
        result.layers.push_back(layer);
        if (std::filesystem::is_regular_file(root) && looksLikeArchive(root.string())) {
            scanArchive(root, "", 0, result.entries, result.stats);
        } else {
            scanFilesystem(root, layer, result.entries, result.stats);
        }
    }
    for (FileEntry& entry : result.entries) {
        entry.id = next_id_++;
    }
    result.ok = true;
    result.stats.warnings = warnings_.size();
    return result;
}

void Scanner::scanFilesystem(const std::filesystem::path& root,
                             const std::string& layer,
                             std::vector<FileEntry>& entries,
                             ScanStats& stats) {
    std::error_code error;
    auto options = std::filesystem::directory_options::skip_permission_denied;
    auto iterator = std::filesystem::recursive_directory_iterator(
        root, options, error);
    const auto end = std::filesystem::recursive_directory_iterator();
    if (error) {
        addWarning("cannot iterate " + root.string() + ": " + error.message());
        return;
    }

    for (; iterator != end; iterator.increment(error)) {
        if (error) {
            addWarning("iteration error: " + error.message());
            error.clear();
            continue;
        }
        const std::filesystem::directory_entry& directory_entry = *iterator;
        std::error_code status_error;
        auto status = directory_entry.symlink_status(status_error);
        if (status_error) {
            addWarning("stat failed for " + directory_entry.path().string() +
                       ": " + status_error.message());
            continue;
        }

        FileEntry entry;
        entry.path = directory_entry.path().string();
        entry.layer = layer;
        entry.source = root.string();
        entry.raw_offset_valid = false;
        entry.header_offset = -1;
        entry.data_offset = -1;

        if (status.type() == std::filesystem::file_type::symlink) {
            std::error_code ec;
            entry.link_target =
                std::filesystem::read_symlink(directory_entry.path(), ec).string();
        }
        if (status.type() == std::filesystem::file_type::regular) {
            std::error_code ec;
            entry.size = static_cast<uint64_t>(
                std::filesystem::file_size(directory_entry.path(), ec));
        }
        struct ::stat posix_stat {};
        if (::lstat(directory_entry.path().c_str(), &posix_stat) == 0) {
            entry.uid = posix_stat.st_uid;
            entry.gid = posix_stat.st_gid;
            entry.mtime = static_cast<int64_t>(posix_stat.st_mtim.tv_sec);
            entry.mode = static_cast<uint16_t>(posix_stat.st_mode & kPermMask);
            entry.type = fileTypeFromMode(posix_stat.st_mode);
        } else {
            entry.mode = static_cast<uint16_t>(
                static_cast<unsigned int>(status.permissions()) & kPermMask);
        }
        entry.depth = static_cast<int>(iterator.depth());
        entries.push_back(std::move(entry));

        if (status.type() == std::filesystem::file_type::regular &&
            looksLikeArchive(directory_entry.path().string()) &&
            iterator.depth() < static_cast<int>(options_.max_depth)) {
            scanArchive(directory_entry.path(), layer, 1, entries, stats);
        }
    }
}

void Scanner::scanArchive(const std::filesystem::path& archive_path,
                          const std::string& parent_layer, int depth,
                          std::vector<FileEntry>& entries, ScanStats& stats,
                          const std::string& logical_name) {
    if (depth > options_.max_depth) {
        stats.archives_skipped++;
        addWarning("max archive depth reached, skipping " + archive_path.string());
        return;
    }

    archive* reader = archive_read_new();
    archive_read_support_format_all(reader);
    archive_read_support_filter_all(reader);

    const int open_result =
        archive_read_open_filename(reader, archive_path.c_str(), 10240);
    if (open_result != ARCHIVE_OK) {
        stats.archives_skipped++;
        addWarning("cannot open archive " + archive_path.string() + ": " +
                   archive_error_string(reader));
        archive_read_free(reader);
        return;
    }
    stats.archives_opened++;

    const std::string own_name =
        logical_name.empty() ? archive_path.filename().string() : logical_name;
    const std::string display_name =
        parent_layer.empty() ? own_name : parent_layer + "!" + own_name;
    std::vector<std::pair<std::filesystem::path, std::string>>
        nested_archives;
    archive_entry* archive_entry_ptr = nullptr;
    std::string archive_format_name;
    std::string compression;
    bool raw_seekable = false;

    while (true) {
        const int header_result =
            archive_read_next_header(reader, &archive_entry_ptr);
        if (header_result == ARCHIVE_EOF) break;
        if (header_result == ARCHIVE_RETRY) continue;
        if (header_result != ARCHIVE_OK && header_result != ARCHIVE_WARN) {
            addWarning("read error in " + display_name + ": " +
                       archive_error_string(reader));
            break;
        }

        if (archive_format_name.empty()) {
            archive_format_name = formatName(archive_format(reader));
            compression = filterName(archive_filter_code(reader, 0));
            raw_seekable = compression == "none";
        }

        FileEntry entry;
        entry.path = joinPath(display_name, archive_entry_pathname(archive_entry_ptr));
        entry.layer = display_name;
        entry.source = archive_path.string();
        entry.depth = depth;
        entry.archive_format = archive_format_name + "/" + compression;
        entry.type = entryFileType(archive_entry_ptr);
        entry.mode = static_cast<uint16_t>(
            archive_entry_perm(archive_entry_ptr) & kPermMask);
        entry.uid = static_cast<uint32_t>(archive_entry_uid(archive_entry_ptr));
        entry.gid = static_cast<uint32_t>(archive_entry_gid(archive_entry_ptr));
        const char* uname = archive_entry_uname(archive_entry_ptr);
        const char* gname = archive_entry_gname(archive_entry_ptr);
        if (uname) entry.owner = uname;
        if (gname) entry.group = gname;
        entry.size = static_cast<uint64_t>(
            archive_entry_size(archive_entry_ptr) > 0
                ? archive_entry_size(archive_entry_ptr)
                : 0);
        entry.mtime = static_cast<int64_t>(archive_entry_mtime(archive_entry_ptr));
        const char* symlink = archive_entry_symlink(archive_entry_ptr);
        if (symlink) entry.link_target = symlink;

        const la_int64_t header_position =
            archive_read_header_position(reader);
        entry.header_offset = header_position;
        entry.raw_offset_valid = raw_seekable && header_position >= 0;

        const la_int64_t data_start = archive_filter_bytes(reader, -1);
        const la_ssize_t entry_size = archive_entry_size(archive_entry_ptr);
        std::vector<char> sink(kCopyBufferSize);
        la_ssize_t total_read = 0;
        la_ssize_t read_bytes = 0;
        const bool extract_for_nesting =
            entry.type == FileType::Regular &&
            looksLikeArchive(entry.path) &&
            depth < options_.max_depth;

        std::filesystem::path nested_temp_path;
        std::ofstream nested_out;
        std::string nested_logical_name;
        if (extract_for_nesting) {
            std::error_code temp_error;
            const auto temp_dir =
                keep_nested_archives_
                    ? cache_dir_ / ("layer-" + std::to_string(depth + 1))
                    : std::filesystem::temp_directory_path(temp_error) /
                          ("fwperm-" + std::to_string(::getpid()));
            std::filesystem::create_directories(temp_dir, temp_error);
            nested_temp_path =
                temp_dir /
                ("nested-" + std::to_string(entries.size()) + "-" +
                 std::filesystem::path(
                     archive_entry_pathname(archive_entry_ptr))
                     .filename()
                     .string());
            nested_logical_name =
                std::filesystem::path(
                    archive_entry_pathname(archive_entry_ptr))
                    .filename()
                    .string();
            nested_out.open(nested_temp_path,
                            std::ios::binary | std::ios::trunc);
            if (!nested_out) nested_temp_path.clear();
        }

        while (true) {
            read_bytes = archive_read_data(reader, sink.data(), sink.size());
            if (read_bytes <= 0) break;
            total_read += read_bytes;
            if (nested_out) {
                nested_out.write(sink.data(), read_bytes);
            }
        }
        const la_int64_t data_end = archive_filter_bytes(reader, -1);
        if (entry_size > 0) {
            entry.data_offset = data_start;
            if (read_bytes < 0) entry.raw_offset_valid = false;
        } else {
            entry.data_offset = data_end;
        }
        (void)total_read;
        if (!raw_seekable) {
            entry.header_offset = header_position;
            entry.data_offset = data_start;
            entry.raw_offset_valid = false;
        }

        entries.push_back(std::move(entry));
        if (!nested_temp_path.empty()) {
            nested_out.close();
            nested_archives.emplace_back(nested_temp_path,
                                         nested_logical_name);
        }
    }

    archive_read_free(reader);

    for (const auto& [nested_path, nested_name] : nested_archives) {
        ScanStats nested_stats;
        scanArchive(nested_path, display_name, depth + 1, entries,
                    nested_stats, nested_name);
        stats.archives_opened += nested_stats.archives_opened;
        stats.archives_skipped += nested_stats.archives_skipped;
        if (!keep_nested_archives_) {
            std::error_code remove_error;
            std::filesystem::remove(nested_path, remove_error);
        }
    }
}

}  // namespace fwperm
