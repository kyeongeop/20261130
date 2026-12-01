#pragma once

#include <cstdint>
#include <string>
#include <vector>

namespace fwctl {

struct ArchiveEntry {
  std::string path;
  std::uintmax_t size = 0;
  bool is_directory = false;
};

struct ArchiveReadResult {
  bool recognized = false;
  std::string container_type;       // Canonical name supplied/resolved.
  std::string format_name;          // libarchive format description.
  std::string compression_name;     // Outer filter chain description.
  std::uintmax_t offset = 0;        // Offset actually used.
  std::vector<ArchiveEntry> entries;
  std::string error;
};

struct SupportedFormat {
  std::string name;
  std::string description;
};

// Formats an operator may enter on a retry request.
std::vector<SupportedFormat> supported_formats();

// Normalises user input ("TAR", " tar " -> "tar"); returns empty string when
// the name is not a supported manual override.
std::string resolve_container_type(const std::string& requested);

// Attempts to open the file as an archive, starting at byte offset. When
// requested_type is empty every enabled libarchive format is probed;
// otherwise only the matching format support is enabled.
ArchiveReadResult read_archive(const std::string& path, std::uintmax_t offset,
                               const std::string& requested_type);

}  // namespace fwctl
