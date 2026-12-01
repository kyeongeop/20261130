#pragma once

#include <cstddef>
#include <functional>
#include <string>

namespace fwcidx {

struct ExtractedFile {
    std::string logicalPath; // e.g. firmware.zip/root/etc/shadow.cfg
    std::string content;
    bool binary = false;
};

using FileVisitor = std::function<void(const ExtractedFile&)>;

struct ArchiveOptions {
    std::size_t maxMemberBytes = 16 * 1024 * 1024;
    std::size_t maxDepth = 4;
    // Invoked once for every archive that is successfully opened, including
    // nested archives. Useful for inventory accounting.
    std::function<void(const std::string& logicalPath)> onArchiveOpened;
};

// Returns true when the buffer is a format libarchive can open.
bool isArchive(const std::string& bytes);

// Walk every regular member of an archive stored in memory. Nested archives
// are expanded recursively up to ArchiveOptions::maxDepth. `prefix` is the
// logical path prepended to each member name.
void walkArchive(const std::string& archiveBytes, const std::string& prefix,
                 const ArchiveOptions& options, const FileVisitor& visitor);

} // namespace fwcidx
