#pragma once
// Unified read-only view over a firmware root filesystem, backed either by
// an extracted directory on disk (std::filesystem) or by an image archive
// (tar/tar.gz/cpio/... via libarchive) loaded into memory.
#include <filesystem>
#include <map>
#include <memory>
#include <optional>
#include <string>
#include <vector>

namespace bootchain {

enum class EntryType { File, Directory, Symlink, Other };

class Rootfs {
public:
  virtual ~Rootfs() = default;

  // All paths are absolute within the image, e.g. "/etc/inittab".
  virtual std::optional<EntryType> type(const std::string& path) const = 0;
  virtual std::optional<std::string> read_file(const std::string& path) const = 0;
  virtual std::optional<std::string> read_link(const std::string& path) const = 0;
  // Names (not full paths) of direct children; empty if not a directory.
  virtual std::vector<std::string> list_dir(const std::string& path) const = 0;

  bool exists(const std::string& path) const { return type(path).has_value(); }
  bool is_file(const std::string& path) const {
    return type(path) == EntryType::File;
  }
  bool is_dir(const std::string& path) const {
    return type(path) == EntryType::Directory;
  }
  // True when the path exists as a file, or as a symlink whose target
  // (resolved inside the image) exists.
  bool executable_exists(const std::string& path) const;

  // Open a rootfs from a directory or from an image archive. Returns null
  // and fills err on failure.
  static std::unique_ptr<Rootfs> open(const std::filesystem::path& source,
                                      std::string& err);
};

} // namespace bootchain
