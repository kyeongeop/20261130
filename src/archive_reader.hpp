#pragma once

#include <cstdint>
#include <functional>
#include <string>
#include <vector>

namespace fw {

// Callback invoked for every regular file found in an archive.
// `path` is the entry name as stored in the archive.
using ArchiveEntryCallback =
    std::function<void(const std::string& path, std::vector<std::uint8_t> data)>;

// Streams every regular file out of an archive file on disk.
// Throws std::runtime_error when the archive cannot be opened or read.
void read_archive_file(const std::string& path,
                       std::uintmax_t max_file_bytes,
                       const ArchiveEntryCallback& cb);

// Same for an archive already held in memory (e.g. .ipk/.deb payloads
// extracted from a firmware image).
void read_archive_memory(const void* data, std::size_t size,
                         std::uintmax_t max_file_bytes,
                         const ArchiveEntryCallback& cb);

} // namespace fw
