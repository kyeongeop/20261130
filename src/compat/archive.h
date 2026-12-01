#ifndef FIRMWARE_VERIFIER_COMPAT_ARCHIVE_H
#define FIRMWARE_VERIFIER_COMPAT_ARCHIVE_H

/*
 * Minimal public libarchive declarations used by the verifier. This file is
 * selected only when the platform does not install libarchive development
 * headers; the implementation still comes from the system libarchive runtime.
 */

#include <stddef.h>

#ifdef __cplusplus
extern "C" {
#endif

struct archive;
struct archive_entry;

typedef long long la_int64_t;
typedef long long la_ssize_t;

#define ARCHIVE_EOF 1
#define ARCHIVE_OK 0
#define ARCHIVE_RETRY (-10)
#define ARCHIVE_WARN (-20)
#define ARCHIVE_FAILED (-25)
#define ARCHIVE_FATAL (-30)

#define AE_IFMT 0170000
#define AE_IFREG 0100000
#define AE_IFLNK 0120000
#define AE_IFDIR 0040000

struct archive* archive_read_new(void);
int archive_read_support_filter_all(struct archive*);
int archive_read_support_format_all(struct archive*);
int archive_read_open_filename(struct archive*, const char*, size_t);
int archive_read_next_header(struct archive*, struct archive_entry**);
la_ssize_t archive_read_data(struct archive*, void*, size_t);
int archive_read_free(struct archive*);
const char* archive_error_string(struct archive*);
int archive_format(struct archive*);
const char* archive_format_name(struct archive*);

const char* archive_entry_pathname(struct archive_entry*);
const char* archive_entry_pathname_utf8(struct archive_entry*);
const char* archive_entry_hardlink(struct archive_entry*);
la_int64_t archive_entry_size(struct archive_entry*);
int archive_entry_size_is_set(struct archive_entry*);
unsigned int archive_entry_filetype(struct archive_entry*);

#ifdef __cplusplus
}
#endif

#endif
