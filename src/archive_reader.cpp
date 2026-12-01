#include "archive_reader.hpp"

#include <archive.h>

#include <memory>
#include <stdexcept>

namespace fw {

namespace {

struct ArchiveDeleter {
  void operator()(archive* a) const {
    if (a) {
      archive_read_close(a);
      archive_read_free(a);
    }
  }
};
using ArchivePtr = std::unique_ptr<archive, ArchiveDeleter>;

ArchivePtr make_reader() {
  ArchivePtr a(archive_read_new());
  if (!a) throw std::runtime_error("archive_read_new failed");
  archive_read_support_filter_all(a.get());
  archive_read_support_format_all(a.get());
  return a;
}

void drain(archive* a, std::uintmax_t max_file_bytes,
           const ArchiveEntryCallback& cb) {
  archive_entry* entry = nullptr;
  while (true) {
    int rc = archive_read_next_header(a, &entry);
    if (rc == ARCHIVE_EOF) return;
    if (rc == ARCHIVE_FATAL)
      throw std::runtime_error(std::string("archive read failed: ") +
                               archive_error_string(a));
    if (rc != ARCHIVE_OK) continue; // skip entries that only warn
    if (archive_entry_filetype(entry) != AE_IFREG) continue;
    const char* name = archive_entry_pathname(entry);
    if (!name) continue;
    la_int64_t size = archive_entry_size(entry);
    if (size < 0) continue;
    if (max_file_bytes && static_cast<std::uintmax_t>(size) > max_file_bytes)
      continue;
    std::vector<std::uint8_t> data(static_cast<size_t>(size));
    la_int64_t got = archive_read_data(a, data.data(), data.size());
    if (got < 0)
      throw std::runtime_error(std::string("archive data read failed: ") +
                               archive_error_string(a));
    data.resize(static_cast<size_t>(got));
    cb(name, std::move(data));
  }
}

} // namespace

void read_archive_file(const std::string& path, std::uintmax_t max_file_bytes,
                       const ArchiveEntryCallback& cb) {
  ArchivePtr a = make_reader();
  if (archive_read_open_filename(a.get(), path.c_str(), 1 << 16) != ARCHIVE_OK)
    throw std::runtime_error("cannot open archive '" + path + "': " +
                             archive_error_string(a.get()));
  drain(a.get(), max_file_bytes, cb);
}

void read_archive_memory(const void* data, std::size_t size,
                         std::uintmax_t max_file_bytes,
                         const ArchiveEntryCallback& cb) {
  ArchivePtr a = make_reader();
  if (archive_read_open_memory(a.get(), data, size) != ARCHIVE_OK)
    throw std::runtime_error(std::string("cannot read in-memory archive: ") +
                             archive_error_string(a.get()));
  drain(a.get(), max_file_bytes, cb);
}

} // namespace fw
