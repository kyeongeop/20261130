#pragma once

#include <cstdint>
#include <filesystem>
#include <optional>
#include <string>

namespace fwctl {

namespace fs = std::filesystem;

// Exit codes used by the fwctl command line interface.
enum class ExitCode : int {
  Ok = 0,
  Usage = 1,
  IoError = 2,
  UnsupportedFormat = 3,   // Degraded: evidence preserved, manual retry needed.
  RetryFailed = 4,         // Manual retry failed; prior evidence untouched.
  NotFound = 5,
};

// UTC timestamp in ISO-8601 form, e.g. 2026-12-01T10:11:12Z.
std::string utc_timestamp();

// Lower-case hex encoding of a byte buffer.
std::string to_hex(const std::uint8_t* data, std::size_t size);

// Trims surrounding whitespace and converts ASCII to lower case.
std::string trim_lower(std::string text);

// Reads the whole file into memory. Used only for small control files.
std::optional<std::string> read_text_file(const fs::path& path);

}  // namespace fwctl
