#include "fwcidx/archive_reader.hpp"

#include <archive.h>
#include <archive_entry.h>

#include <algorithm>

namespace fwcidx {
namespace {

bool hasNulBytes(const std::string& content) {
    const std::size_t sample = std::min(content.size(), std::size_t(4096));
    for (std::size_t i = 0; i < sample; ++i) {
        if (content[i] == '\0') {
            return true;
        }
    }
    return false;
}

struct ArchiveHandle {
    archive* handle = nullptr;

    ArchiveHandle() {
        handle = archive_read_new();
        archive_read_support_format_all(handle);
        archive_read_support_filter_all(handle);
    }

    ~ArchiveHandle() {
        if (handle != nullptr) {
            archive_read_free(handle);
        }
    }

    ArchiveHandle(const ArchiveHandle&) = delete;
    ArchiveHandle& operator=(const ArchiveHandle&) = delete;
};

void walkArchiveImpl(const std::string& archiveBytes,
                     const std::string& prefix,
                     const ArchiveOptions& options,
                     const FileVisitor& visitor, std::size_t depth) {
    ArchiveHandle archive;
    int status = archive_read_open_memory(
        archive.handle, archiveBytes.data(), archiveBytes.size());
    if (status != ARCHIVE_OK) {
        return;
    }
    if (options.onArchiveOpened) {
        options.onArchiveOpened(prefix);
    }

    archive_entry* entry = nullptr;
    while (archive_read_next_header(archive.handle, &entry) == ARCHIVE_OK) {
        const char* rawName = archive_entry_pathname(entry);
        const mode_t type = archive_entry_filetype(entry);
        const std::string memberName = rawName != nullptr ? rawName : "";
        const std::string logicalPath =
            prefix.empty() ? memberName : prefix + "/" + memberName;

        if (type == AE_IFREG && !memberName.empty()) {
            const la_int64_t reportedSize = archive_entry_size(entry);
            if (reportedSize >= 0 &&
                static_cast<std::size_t>(reportedSize) <=
                    options.maxMemberBytes) {
                std::string content;
                content.resize(static_cast<std::size_t>(reportedSize));
                la_ssize_t total = 0;
                while (total < reportedSize) {
                    const la_ssize_t read = archive_read_data(
                        archive.handle,
                        content.data() + total,
                        static_cast<std::size_t>(reportedSize - total));
                    if (read <= 0) {
                        break;
                    }
                    total += read;
                }
                content.resize(static_cast<std::size_t>(total));

                const bool nestedArchive =
                    depth < options.maxDepth && isArchive(content);
                if (nestedArchive) {
                    walkArchiveImpl(content, logicalPath, options, visitor,
                                    depth + 1);
                } else {
                    ExtractedFile file;
                    file.logicalPath = logicalPath;
                    file.content = std::move(content);
                    file.binary = hasNulBytes(file.content);
                    visitor(file);
                }
                if (nestedArchive) {
                    // Data for this member was already consumed above.
                    continue;
                }
            }
        }
        archive_read_data_skip(archive.handle);
    }
}

} // namespace

bool isArchive(const std::string& bytes) {
    if (bytes.size() < 8) {
        return false;
    }
    ArchiveHandle archive;
    if (archive_read_open_memory(archive.handle, bytes.data(),
                                 bytes.size()) != ARCHIVE_OK) {
        return false;
    }
    archive_entry* entry = nullptr;
    const int status = archive_read_next_header(archive.handle, &entry);
    return status == ARCHIVE_OK || status == ARCHIVE_EOF;
}

void walkArchive(const std::string& archiveBytes, const std::string& prefix,
                 const ArchiveOptions& options,
                 const FileVisitor& visitor) {
    walkArchiveImpl(archiveBytes, prefix, options, visitor, 0);
}

} // namespace fwcidx
