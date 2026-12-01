#pragma once

#include <cstdint>
#include <filesystem>
#include <optional>
#include <string>
#include <string_view>
#include <vector>

namespace fuzzlab {

using Millis = std::int64_t;

struct ProcessIdentity {
  std::int64_t pid = 0;
  std::string boot_id;
  std::uint64_t start_ticks = 0;
  std::string instance_id;
};

std::int64_t now_millis();
void sleep_millis(Millis duration);
std::string random_hex(std::size_t bytes);
std::uint64_t random_u64();

std::optional<std::string> read_file(const std::filesystem::path& path);
bool write_file(const std::filesystem::path& path, std::string_view data);
bool append_file_durable(const std::filesystem::path& path, std::string_view data);
bool atomic_write_file(const std::filesystem::path& path, std::string_view data);
bool ensure_directory(const std::filesystem::path& path);
bool fsync_directory(const std::filesystem::path& path);

std::vector<std::string> split(std::string_view text, char delimiter);
std::string trim(std::string_view text);
std::string lower_ascii(std::string_view text);
std::string json_escape(std::string_view text);
bool parse_i64(std::string_view text, std::int64_t& value);
bool parse_u64(std::string_view text, std::uint64_t& value);

std::string host_boot_id();
std::uint64_t process_start_ticks(std::int64_t pid);
bool process_is_alive(const ProcessIdentity& identity);
ProcessIdentity current_process_identity();

class FileLock {
 public:
  explicit FileLock(const std::filesystem::path& path, bool exclusive);
  ~FileLock();
  FileLock(const FileLock&) = delete;
  FileLock& operator=(const FileLock&) = delete;
  FileLock(FileLock&& other) noexcept;
  FileLock& operator=(FileLock&& other) noexcept;

  bool acquired() const { return fd_ >= 0; }

 private:
  int fd_ = -1;
};

}  // namespace fuzzlab
