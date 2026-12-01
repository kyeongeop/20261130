#pragma once

#ifdef FWAUDIT_SYSTEM_ARCHIVE_HEADER

#include <archive.h>
#include <archive_entry.h>

#else

#include <cstddef>
#include <cstdint>
#include <sys/types.h>

extern "C" {

struct archive;
struct archive_entry;

struct archive* archive_read_new(void);
int archive_read_support_filter_all(struct archive*);
int archive_read_support_format_all(struct archive*);
int archive_read_support_format_raw(struct archive*);
int archive_read_open_filename(struct archive*, const char*, size_t);
int archive_read_next_header(struct archive*, struct archive_entry**);
ssize_t archive_read_data(struct archive*, void*, size_t);
int archive_read_close(struct archive*);
int archive_read_free(struct archive*);

const char* archive_error_string(struct archive*);
const char* archive_format_name(struct archive*);
int archive_filter_count(struct archive*);
const char* archive_filter_name(struct archive*, int);

const char* archive_entry_pathname(struct archive_entry*);
const char* archive_entry_symlink(struct archive_entry*);
const char* archive_entry_hardlink(struct archive_entry*);
unsigned int archive_entry_filetype(struct archive_entry*);
mode_t archive_entry_mode(struct archive_entry*);
std::int64_t archive_entry_size(struct archive_entry*);
std::int64_t archive_entry_uid(struct archive_entry*);
std::int64_t archive_entry_gid(struct archive_entry*);
int archive_entry_xattr_count(struct archive_entry*);
int archive_entry_xattr_reset(struct archive_entry*);
int archive_entry_xattr_next(struct archive_entry*, const char**, const void**,
                             size_t*);

}

inline constexpr int kArchiveOk = 0;
inline constexpr int kArchiveEof = 1;
inline constexpr int kArchiveRetry = -10;
inline constexpr int kArchiveWarn = -20;
inline constexpr int kArchiveFailed = -25;
inline constexpr int kArchiveFatal = -30;

#endif
