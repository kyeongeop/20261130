#pragma once

#include <cstddef>
#include <cstdint>
#include <filesystem>
#include <map>
#include <string>
#include <vector>

namespace firmware_verifier {

struct ArchiveFileRecord {
  std::string path;
  std::uint64_t size = 0;
  std::string sha256;
};

struct ArchiveSnapshot {
  enum class State { not_archive, ok, failed };

  State state = State::failed;
  std::string error;
  std::map<std::string, std::vector<unsigned char>> special_files;
  std::vector<ArchiveFileRecord> payload_files;
  std::size_t entry_count = 0;
};

ArchiveSnapshot read_firmware_archive(const std::filesystem::path& path);

}  // namespace firmware_verifier
