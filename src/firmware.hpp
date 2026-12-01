#pragma once

#include <cstdint>
#include <string>
#include <vector>

namespace fw {

// One regular file inside the firmware image, held in memory.
struct VirtualFile {
  std::string path; // normalized, relative, '/'-separated, no leading '/'
  std::vector<std::uint8_t> data;
};

// A firmware image flattened into an in-memory file list. Built either
// from an extracted rootfs directory or from an archive (tar/cpio/...).
class FirmwareImage {
public:
  const std::vector<VirtualFile>& files() const { return files_; }

  // First file whose path equals `path`, or nullptr.
  const VirtualFile* find(const std::string& path) const;

  // All files whose path ends with `suffix` (e.g. ".ipk").
  std::vector<const VirtualFile*> with_suffix(const std::string& suffix) const;

  void add(VirtualFile f) { files_.push_back(std::move(f)); }

private:
  std::vector<VirtualFile> files_;
};

// Loads a firmware image from `path`: a directory is scanned
// recursively, anything else is handed to libarchive. Files larger
// than `max_file_bytes` are skipped (0 = unlimited).
// Throws std::runtime_error on failure.
FirmwareImage load_firmware(const std::string& path,
                            std::uintmax_t max_file_bytes);

} // namespace fw
