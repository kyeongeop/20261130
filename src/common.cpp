#include "fuzzlab/common.h"

#include <fcntl.h>
#include <signal.h>
#include <sys/file.h>
#include <sys/stat.h>
#include <sys/types.h>
#include <unistd.h>

#include <algorithm>
#include <array>
#include <cerrno>
#include <chrono>
#include <cstring>
#include <fstream>
#include <iterator>
#include <random>
#include <sstream>
#include <system_error>
#include <thread>

namespace fuzzlab {
namespace {

bool write_all(int fd, std::string_view data) {
  std::size_t written = 0;
  while (written < data.size()) {
    const auto result = ::write(fd, data.data() + written, data.size() - written);
    if (result < 0) {
      if (errno == EINTR) {
        continue;
      }
      return false;
    }
    if (result == 0) {
      return false;
    }
    written += static_cast<std::size_t>(result);
  }
  return true;
}

}  // namespace

std::int64_t now_millis() {
  const auto now = std::chrono::system_clock::now().time_since_epoch();
  return std::chrono::duration_cast<std::chrono::milliseconds>(now).count();
}

void sleep_millis(Millis duration) {
  if (duration > 0) {
    std::this_thread::sleep_for(std::chrono::milliseconds(duration));
  }
}

std::uint64_t random_u64() {
  std::uint64_t value = 0;
  const int fd = ::open("/dev/urandom", O_RDONLY | O_CLOEXEC);
  if (fd >= 0) {
    const auto count = ::read(fd, &value, sizeof(value));
    ::close(fd);
    if (count == static_cast<ssize_t>(sizeof(value))) {
      return value;
    }
  }
  std::random_device device;
  return (static_cast<std::uint64_t>(device()) << 32U) ^
         static_cast<std::uint64_t>(device()) ^
         static_cast<std::uint64_t>(now_millis());
}

std::string random_hex(std::size_t bytes) {
  static constexpr char kHex[] = "0123456789abcdef";
  std::string result;
  result.reserve(bytes * 2U);
  while (result.size() < bytes * 2U) {
    const auto value = random_u64();
    for (int shift = 60; shift >= 0 && result.size() < bytes * 2U; shift -= 4) {
      result.push_back(kHex[(value >> static_cast<unsigned>(shift)) & 0xFU]);
    }
  }
  return result;
}

std::optional<std::string> read_file(const std::filesystem::path& path) {
  std::ifstream input(path, std::ios::binary);
  if (!input) {
    return std::nullopt;
  }
  return std::string(std::istreambuf_iterator<char>(input),
                     std::istreambuf_iterator<char>());
}

bool write_file(const std::filesystem::path& path, std::string_view data) {
  const int fd = ::open(path.c_str(), O_WRONLY | O_CREAT | O_TRUNC | O_CLOEXEC, 0600);
  if (fd < 0) {
    return false;
  }
  const bool ok = write_all(fd, data) && ::fsync(fd) == 0;
  const bool closed = ::close(fd) == 0;
  return ok && closed;
}

bool append_file_durable(const std::filesystem::path& path, std::string_view data) {
  const int fd =
      ::open(path.c_str(), O_WRONLY | O_CREAT | O_APPEND | O_CLOEXEC, 0600);
  if (fd < 0) {
    return false;
  }
  const bool ok = write_all(fd, data) && ::fsync(fd) == 0;
  const bool closed = ::close(fd) == 0;
  return ok && closed;
}

bool fsync_directory(const std::filesystem::path& path) {
  const int fd = ::open(path.c_str(), O_RDONLY | O_DIRECTORY | O_CLOEXEC);
  if (fd < 0) {
    return false;
  }
  const bool ok = ::fsync(fd) == 0;
  ::close(fd);
  return ok;
}

bool atomic_write_file(const std::filesystem::path& path, std::string_view data) {
  const auto parent = path.parent_path().empty() ? std::filesystem::path(".")
                                                 : path.parent_path();
  if (!ensure_directory(parent)) {
    return false;
  }
  const auto temporary =
      parent / ("." + path.filename().string() + ".tmp." + random_hex(6));
  if (!write_file(temporary, data)) {
    ::unlink(temporary.c_str());
    return false;
  }
  if (::rename(temporary.c_str(), path.c_str()) != 0) {
    ::unlink(temporary.c_str());
    return false;
  }
  return fsync_directory(parent);
}

bool ensure_directory(const std::filesystem::path& path) {
  std::error_code error;
  if (std::filesystem::is_directory(path, error)) {
    return true;
  }
  return std::filesystem::create_directories(path, error) && !error;
}

std::vector<std::string> split(std::string_view text, char delimiter) {
  std::vector<std::string> result;
  std::size_t begin = 0;
  while (begin <= text.size()) {
    const auto end = text.find(delimiter, begin);
    if (end == std::string_view::npos) {
      result.emplace_back(text.substr(begin));
      break;
    }
    result.emplace_back(text.substr(begin, end - begin));
    begin = end + 1U;
  }
  return result;
}

std::string trim(std::string_view text) {
  std::size_t begin = 0;
  while (begin < text.size() &&
         (text[begin] == ' ' || text[begin] == '\t' || text[begin] == '\r' ||
          text[begin] == '\n')) {
    ++begin;
  }
  std::size_t end = text.size();
  while (end > begin &&
         (text[end - 1U] == ' ' || text[end - 1U] == '\t' ||
          text[end - 1U] == '\r' || text[end - 1U] == '\n')) {
    --end;
  }
  return std::string(text.substr(begin, end - begin));
}

std::string lower_ascii(std::string_view text) {
  std::string result(text);
  std::transform(result.begin(), result.end(), result.begin(), [](char value) {
    if (value >= 'A' && value <= 'Z') {
      return static_cast<char>(value - 'A' + 'a');
    }
    return value;
  });
  return result;
}

std::string json_escape(std::string_view text) {
  std::string result;
  result.reserve(text.size() + 8U);
  for (const char value : text) {
    switch (value) {
      case '"':
        result += "\\\"";
        break;
      case '\\':
        result += "\\\\";
        break;
      case '\n':
        result += "\\n";
        break;
      case '\r':
        result += "\\r";
        break;
      case '\t':
        result += "\\t";
        break;
      default:
        if (static_cast<unsigned char>(value) < 0x20U) {
          constexpr char kHex[] = "0123456789abcdef";
          result += "\\u00";
          result.push_back(kHex[(static_cast<unsigned char>(value) >> 4U) & 0xFU]);
          result.push_back(kHex[static_cast<unsigned char>(value) & 0xFU]);
        } else {
          result.push_back(value);
        }
    }
  }
  return result;
}

bool parse_i64(std::string_view text, std::int64_t& value) {
  try {
    std::size_t used = 0;
    const auto parsed = std::stoll(std::string(text), &used, 10);
    if (used != text.size()) {
      return false;
    }
    value = parsed;
    return true;
  } catch (...) {
    return false;
  }
}

bool parse_u64(std::string_view text, std::uint64_t& value) {
  try {
    std::size_t used = 0;
    const auto parsed = std::stoull(std::string(text), &used, 10);
    if (used != text.size()) {
      return false;
    }
    value = parsed;
    return true;
  } catch (...) {
    return false;
  }
}

std::string host_boot_id() {
  const auto value = read_file("/proc/sys/kernel/random/boot_id");
  return value ? trim(*value) : "unavailable";
}

std::uint64_t process_start_ticks(std::int64_t pid) {
  if (pid <= 0) {
    return 0;
  }
  const auto value = read_file("/proc/" + std::to_string(pid) + "/stat");
  if (!value) {
    return 0;
  }
  const auto close_paren = value->rfind(')');
  if (close_paren == std::string::npos || close_paren + 2U >= value->size()) {
    return 0;
  }
  const auto fields = split(value->substr(close_paren + 2U), ' ');
  if (fields.size() < 20U) {
    return 0;
  }
  std::uint64_t ticks = 0;
  if (!parse_u64(fields[19], ticks)) {
    return 0;
  }
  return ticks;
}

bool process_is_alive(const ProcessIdentity& identity) {
  if (identity.pid <= 0) {
    return false;
  }
  if (!identity.boot_id.empty() && identity.boot_id != "unavailable" &&
      identity.boot_id != host_boot_id()) {
    return false;
  }
  if (::kill(static_cast<pid_t>(identity.pid), 0) != 0 && errno != EPERM) {
    return false;
  }
  const auto stat =
      read_file("/proc/" + std::to_string(identity.pid) + "/stat");
  if (!stat) {
    return false;
  }
  const auto close_paren = stat->rfind(')');
  if (close_paren == std::string::npos || close_paren + 2U >= stat->size()) {
    return false;
  }
  const auto state = (*stat)[close_paren + 2U];
  if (state == 'Z' || state == 'X') {
    return false;
  }
  if (identity.start_ticks != 0 &&
      process_start_ticks(identity.pid) != identity.start_ticks) {
    return false;
  }
  return true;
}

ProcessIdentity current_process_identity() {
  ProcessIdentity identity;
  identity.pid = static_cast<std::int64_t>(::getpid());
  identity.boot_id = host_boot_id();
  identity.start_ticks = process_start_ticks(identity.pid);
  identity.instance_id = random_hex(16);
  return identity;
}

FileLock::FileLock(const std::filesystem::path& path, bool exclusive) {
  ensure_directory(path.parent_path());
  fd_ = ::open(path.c_str(), O_RDWR | O_CREAT | O_CLOEXEC, 0600);
  if (fd_ < 0) {
    return;
  }
  const int operation = exclusive ? LOCK_EX : LOCK_SH;
  if (::flock(fd_, operation | LOCK_NB) != 0) {
    ::close(fd_);
    fd_ = -1;
  }
}

FileLock::~FileLock() {
  if (fd_ >= 0) {
    ::flock(fd_, LOCK_UN);
    ::close(fd_);
  }
}

FileLock::FileLock(FileLock&& other) noexcept : fd_(other.fd_) {
  other.fd_ = -1;
}

FileLock& FileLock::operator=(FileLock&& other) noexcept {
  if (this != &other) {
    if (fd_ >= 0) {
      ::flock(fd_, LOCK_UN);
      ::close(fd_);
    }
    fd_ = other.fd_;
    other.fd_ = -1;
  }
  return *this;
}

}  // namespace fuzzlab
