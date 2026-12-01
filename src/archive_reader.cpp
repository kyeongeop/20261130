#include "archive_reader.hpp"

#include "sha256.hpp"

#include <algorithm>
#include <archive.h>
#include <archive_entry.h>
#include <array>
#include <memory>
#include <set>
#include <stdexcept>
#include <string_view>

namespace firmware_verifier {
namespace {

constexpr std::size_t kMaximumSpecialFileSize = 16U * 1024U * 1024U;
constexpr std::size_t kReadBlockSize = 64U * 1024U;
constexpr std::size_t kMaximumArchiveEntries = 100000;

using ArchiveHandle =
    std::unique_ptr<archive, decltype(&archive_read_free)>;

bool is_special_file(std::string_view path) {
  return path == "manifest.json" || path == "signature.p7s" ||
         path == "signature.cms" || path == "signature.sig";
}

std::string normalize_entry_path(std::string_view raw) {
  if (raw.empty()) {
    throw std::runtime_error("archive contains an empty path");
  }
  if (raw.front() == '/' || raw.front() == '\\') {
    throw std::runtime_error("archive contains an absolute path: " +
                             std::string(raw));
  }
  while (raw.starts_with("./")) {
    raw.remove_prefix(2);
  }
  while (!raw.empty() && raw.back() == '/') {
    raw.remove_suffix(1);
  }
  if (raw.empty() || raw == ".") {
    return {};
  }

  std::string normalized;
  normalized.reserve(raw.size());
  std::size_t start = 0;
  while (start <= raw.size()) {
    const auto separator = raw.find('/', start);
    const auto end =
        separator == std::string_view::npos ? raw.size() : separator;
    const auto component = raw.substr(start, end - start);
    if (component.empty() || component == ".") {
      throw std::runtime_error("archive contains a non-canonical path: " +
                               std::string(raw));
    }
    if (component == "..") {
      throw std::runtime_error("archive path escapes its root: " +
                               std::string(raw));
    }
    if (component.find('\\') != std::string_view::npos) {
      throw std::runtime_error("archive path contains a backslash: " +
                               std::string(raw));
    }
    if (!normalized.empty()) {
      normalized.push_back('/');
    }
    normalized.append(component);
    if (separator == std::string_view::npos) {
      break;
    }
    start = separator + 1;
  }
  return normalized;
}

std::string archive_error(archive* handle, std::string_view fallback) {
  const char* message = archive_error_string(handle);
  return message != nullptr && *message != '\0' ? message
                                                : std::string(fallback);
}

}  // namespace

ArchiveSnapshot read_firmware_archive(const std::filesystem::path& path) {
  ArchiveSnapshot snapshot;
  ArchiveHandle handle(archive_read_new(), &archive_read_free);
  if (!handle) {
    snapshot.error = "cannot allocate libarchive reader";
    return snapshot;
  }
  archive_read_support_filter_all(handle.get());
  archive_read_support_format_all(handle.get());

  if (archive_read_open_filename(handle.get(), path.c_str(), kReadBlockSize) !=
      ARCHIVE_OK) {
    const auto message = archive_error(handle.get(), "cannot open archive");
    if (message.find("Unrecognized archive format") != std::string::npos ||
        message.find("unknown archive format") != std::string::npos) {
      snapshot.state = ArchiveSnapshot::State::not_archive;
    }
    snapshot.error = message;
    return snapshot;
  }

  bool saw_header = false;
  std::set<std::string> seen_paths;
  std::array<char, kReadBlockSize> buffer{};
  while (true) {
    archive_entry* entry = nullptr;
    const int header_result =
        archive_read_next_header(handle.get(), &entry);
    if (header_result == ARCHIVE_EOF) {
      break;
    }
    if (header_result == ARCHIVE_RETRY) {
      continue;
    }
    if (header_result == ARCHIVE_WARN || header_result == ARCHIVE_FAILED ||
        header_result == ARCHIVE_FATAL) {
      const auto message = archive_error(handle.get(), "archive read failed");
      if (!saw_header &&
          (message.find("Unrecognized archive format") != std::string::npos ||
           message.find("unknown archive format") != std::string::npos)) {
        snapshot.state = ArchiveSnapshot::State::not_archive;
        snapshot.error = message;
        return snapshot;
      }
      snapshot.error = message;
      return snapshot;
    }
    saw_header = true;

    const char* format_name = archive_format_name(handle.get());
    if (format_name != nullptr && std::string_view(format_name) == "raw") {
      snapshot.state = ArchiveSnapshot::State::not_archive;
      snapshot.error = "input is a raw byte stream, not an archive package";
      return snapshot;
    }

    const char* pathname = archive_entry_pathname_utf8(entry);
    if (pathname == nullptr) {
      pathname = archive_entry_pathname(entry);
    }
    if (pathname == nullptr) {
      snapshot.error = "archive entry has no path";
      return snapshot;
    }
    std::string normalized;
    try {
      normalized = normalize_entry_path(pathname);
    } catch (const std::exception& error) {
      snapshot.error = error.what();
      return snapshot;
    }
    if (normalized.empty()) {
      continue;
    }
    if (!seen_paths.insert(normalized).second) {
      snapshot.error = "archive contains duplicate entry: " + normalized;
      return snapshot;
    }
    ++snapshot.entry_count;
    if (snapshot.entry_count > kMaximumArchiveEntries) {
      snapshot.error = "archive contains too many entries";
      return snapshot;
    }

    const auto file_type = archive_entry_filetype(entry);
    if (file_type == AE_IFDIR) {
      continue;
    }
    if (file_type != AE_IFREG) {
      snapshot.error = "archive entry is not a regular file: " + normalized;
      return snapshot;
    }
    if (archive_entry_hardlink(entry) != nullptr) {
      snapshot.error = "archive entry is a hard link: " + normalized;
      return snapshot;
    }

    if (is_special_file(normalized)) {
      std::vector<unsigned char> content;
      while (true) {
        const auto count =
            archive_read_data(handle.get(), buffer.data(), buffer.size());
        if (count == 0) {
          break;
        }
        if (count < 0) {
          snapshot.error =
              "cannot read " + normalized + ": " +
              archive_error(handle.get(), "archive data read failed");
          return snapshot;
        }
        const auto size = static_cast<std::size_t>(count);
        if (content.size() + size > kMaximumSpecialFileSize) {
          snapshot.error = "special archive file is too large: " + normalized;
          return snapshot;
        }
        content.insert(content.end(), buffer.begin(),
                       buffer.begin() + static_cast<std::ptrdiff_t>(size));
      }
      snapshot.special_files.emplace(std::move(normalized),
                                     std::move(content));
      continue;
    }

    Sha256 hash;
    std::uint64_t size = 0;
    while (true) {
      const auto count =
          archive_read_data(handle.get(), buffer.data(), buffer.size());
      if (count == 0) {
        break;
      }
      if (count < 0) {
        snapshot.error = "cannot read " + normalized + ": " +
                         archive_error(handle.get(), "archive data read failed");
        return snapshot;
      }
      const auto chunk_size = static_cast<std::size_t>(count);
      hash.update(buffer.data(), chunk_size);
      size += static_cast<std::uint64_t>(chunk_size);
    }
    snapshot.payload_files.push_back(
        ArchiveFileRecord{std::move(normalized), size, hash.finish_hex()});
  }

  snapshot.state = ArchiveSnapshot::State::ok;
  return snapshot;
}

}  // namespace firmware_verifier
