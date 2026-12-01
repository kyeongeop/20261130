#pragma once
// Thin wrapper that selects the real libarchive headers when present and
// the in-repo minimal declarations otherwise.
#if defined(__has_include)
#if __has_include(<archive.h>) && __has_include(<archive_entry.h>)
#include <archive.h>
#include <archive_entry.h>
#define BOOTCHAIN_HAVE_LIBARCHIVE_HEADERS 1
#endif
#endif
#ifndef BOOTCHAIN_HAVE_LIBARCHIVE_HEADERS
#include "libarchive_min.h"
#endif
