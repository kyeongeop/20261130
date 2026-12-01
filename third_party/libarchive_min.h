#pragma once
// Minimal declarations for the subset of the libarchive C API used by
// bootchain. The libarchive runtime (libarchive.so.13) is part of the base
// system, but its development headers may not be installed. The C API/ABI
// declared here is stable across libarchive 3.x releases.
//
// src/archive_api.hpp prefers the real <archive.h> and <archive_entry.h>
// whenever they are available and only falls back to this file.
#include <cstdint>
#include <sys/stat.h>

extern "C" {

struct archive;
struct archive_entry;

struct archive* archive_read_new();
int archive_read_support_filter_all(struct archive*);
int archive_read_support_format_all(struct archive*);
int archive_read_open_filename(struct archive*, const char* filename,
                               unsigned long block_size);
int archive_read_next_header(struct archive*, struct archive_entry**);
int64_t archive_read_data(struct archive*, void* buff, unsigned long size);
int archive_read_free(struct archive*);
const char* archive_error_string(struct archive*);

const char* archive_entry_pathname(struct archive_entry*);
const char* archive_entry_symlink(struct archive_entry*);
int64_t archive_entry_size(struct archive_entry*);
unsigned int archive_entry_filetype(struct archive_entry*);

#ifndef AE_IFREG
#define AE_IFREG S_IFREG
#define AE_IFLNK S_IFLNK
#define AE_IFDIR S_IFDIR
#endif

#ifndef ARCHIVE_OK
#define ARCHIVE_OK 0
#define ARCHIVE_EOF 1
#endif

} // extern "C"
