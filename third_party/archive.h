// Minimal libarchive read-API declarations, ABI-compatible with the system
// libarchive (3.x). Used only when the system development headers are not
// installed; the implementation still comes from the system shared library.
#pragma once

#include <cstdint>
#include <cstddef>

extern "C" {

struct archive;
struct archive_entry;

using la_int64_t = std::int64_t;
using la_ssize_t = std::ptrdiff_t;

// Status codes returned by most archive_* functions.
#define ARCHIVE_OK 0
#define ARCHIVE_EOF 1
#define ARCHIVE_WARN -20
#define ARCHIVE_FAILED -25
#define ARCHIVE_FATAL -30

// File type bits, matching stat(2) / archive_entry_filetype().
#define AE_IFMT 0170000
#define AE_IFREG 0100000
#define AE_IFLNK 0120000
#define AE_IFDIR 0040000

struct archive* archive_read_new();
int archive_read_support_filter_all(struct archive*);
int archive_read_support_format_all(struct archive*);
int archive_read_open_filename(struct archive*, const char* filename,
                               std::size_t block_size);
int archive_read_open_memory(struct archive*, const void* buff,
                             std::size_t size);
int archive_read_next_header(struct archive*, struct archive_entry**);
la_int64_t archive_read_data(struct archive*, void* buff, std::size_t size);
int archive_read_close(struct archive*);
int archive_read_free(struct archive*);
const char* archive_error_string(struct archive*);

const char* archive_entry_pathname(struct archive_entry*);
la_int64_t archive_entry_size(struct archive_entry*);
unsigned int archive_entry_filetype(struct archive_entry*);

} // extern "C"
