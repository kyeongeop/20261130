#include "archive_reader.h"

#include <algorithm>
#include <array>
#include <cerrno>
#include <cstdio>
#include <cstring>
#include <string_view>

#include <archive.h>
#include <archive_entry.h>

#include "common.h"
#include "log.h"

namespace fwctl {

namespace {

struct StreamClient {
  std::FILE* file = nullptr;
  la_int64_t offset = 0;
};

int stream_open(struct archive*, void* client_data) {
  return client_data != nullptr ? ARCHIVE_OK : ARCHIVE_FATAL;
}

la_ssize_t stream_read(struct archive*, void* client_data, const void** buffer) {
  static std::array<std::uint8_t, 1 << 16> scratch{};
  auto* client = static_cast<StreamClient*>(client_data);
  const std::size_t got = std::fread(scratch.data(), 1, scratch.size(),
                                     client->file);
  if (got == 0) {
    return std::ferror(client->file) ? ARCHIVE_FATAL : 0;
  }
  *buffer = scratch.data();
  return static_cast<la_ssize_t>(got);
}

la_int64_t stream_seek(struct archive*, void* client_data, la_int64_t offset,
                       int whence) {
  auto* client = static_cast<StreamClient*>(client_data);
  int native_whence = SEEK_SET;
  if (whence == SEEK_CUR) {
    native_whence = SEEK_CUR;
  } else if (whence == SEEK_END) {
    native_whence = SEEK_END;
  }
  if (std::fseek(client->file, static_cast<long>(offset), native_whence) != 0) {
    return ARCHIVE_FATAL;
  }
  const long position = std::ftell(client->file);
  if (position < 0) {
    return ARCHIVE_FATAL;
  }
  return static_cast<la_int64_t>(position) - client->offset;
}

la_int64_t stream_skip(struct archive* archive, void* client_data,
                       la_int64_t request) {
  (void)archive;
  auto* client = static_cast<StreamClient*>(client_data);
  if (request <= 0) {
    return 0;
  }
  if (std::fseek(client->file, static_cast<long>(request), SEEK_CUR) != 0) {
    return ARCHIVE_FATAL;
  }
  return request;
}

int stream_close(struct archive*, void*) { return ARCHIVE_OK; }

using FormatEnabler = int (*)(struct archive*);

struct FormatAlias {
  std::string_view canonical;
  FormatEnabler enabler;
  std::string_view description;
};

// Names kept stable on purpose: they appear in retry requests and manifests.
const std::vector<FormatAlias>& format_table() {
  static const std::vector<FormatAlias> table = {
      {"tar", archive_read_support_format_tar, "POSIX/GNU tar"},
      {"cpio", archive_read_support_format_cpio, "cpio"},
      {"zip", archive_read_support_format_zip, "zip / jar / apk / OTA zip"},
      {"7zip", archive_read_support_format_7zip, "7-Zip"},
      {"ar", archive_read_support_format_ar, "ar / .deb member wrapper"},
      {"cab", archive_read_support_format_cab, "Microsoft cabinet"},
      {"iso9660", archive_read_support_format_iso9660, "ISO 9660 image"},
      {"lha", archive_read_support_format_lha, "LHA/LZH"},
      {"mtree", archive_read_support_format_mtree, "BSD mtree"},
      {"rar", archive_read_support_format_rar, "RAR v4"},
      {"rar5", archive_read_support_format_rar5, "RAR v5"},
      {"warc", archive_read_support_format_warc, "WARC"},
      {"xar", archive_read_support_format_xar, "xar / pkg"},
  };
  return table;
}

void enable_all_filters(struct archive* archive) {
  archive_read_support_filter_gzip(archive);
  archive_read_support_filter_bzip2(archive);
  archive_read_support_filter_xz(archive);
  archive_read_support_filter_lzma(archive);
  archive_read_support_filter_zstd(archive);
  archive_read_support_filter_lzip(archive);
  archive_read_support_filter_lz4(archive);
  archive_read_support_filter_compress(archive);
  archive_read_support_filter_lrzip(archive);
  archive_read_support_filter_lzop(archive);
  archive_read_support_filter_grzip(archive);
  archive_read_support_filter_none(archive);
}

void enable_all_formats(struct archive* archive) {
  for (const auto& alias : format_table()) {
    alias.enabler(archive);
  }
  archive_read_support_format_empty(archive);
}

std::string filter_chain_name(struct archive* archive) {
  std::string chain;
  for (int index = 0;; ++index) {
    const char* name = archive_filter_name(archive, index);
    if (name == nullptr || std::string_view(name) == "none") {
      break;
    }
    if (!chain.empty()) {
      chain += " -> ";
    }
    chain += name;
  }
  return chain;
}

const char* canonical_name_for_code(int format_code) {
  if (format_code == ARCHIVE_FORMAT_RAR_V5) {
    return "rar5";
  }
  switch (format_code & ARCHIVE_FORMAT_BASE_MASK) {
    case ARCHIVE_FORMAT_TAR:
      return "tar";
    case ARCHIVE_FORMAT_CPIO:
      return "cpio";
    case ARCHIVE_FORMAT_ZIP:
      return "zip";
    case ARCHIVE_FORMAT_7ZIP:
      return "7zip";
    case ARCHIVE_FORMAT_AR:
      return "ar";
    case ARCHIVE_FORMAT_CAB:
      return "cab";
    case ARCHIVE_FORMAT_ISO9660:
      return "iso9660";
    case ARCHIVE_FORMAT_LHA:
      return "lha";
    case ARCHIVE_FORMAT_MTREE:
      return "mtree";
    case ARCHIVE_FORMAT_RAR:
      return "rar";
    case ARCHIVE_FORMAT_RAW:
      return "raw";
    case ARCHIVE_FORMAT_WARC:
      return "warc";
    case ARCHIVE_FORMAT_XAR:
      return "xar";
    default:
      return nullptr;
  }
}

}  // namespace

std::vector<SupportedFormat> supported_formats() {
  std::vector<SupportedFormat> result;
  result.reserve(format_table().size());
  for (const auto& alias : format_table()) {
    result.push_back({std::string(alias.canonical),
                      std::string(alias.description)});
  }
  return result;
}

std::string resolve_container_type(const std::string& requested) {
  const std::string normalized = trim_lower(requested);
  for (const auto& alias : format_table()) {
    if (normalized == alias.canonical) {
      return normalized;
    }
  }
  return {};
}

ArchiveReadResult read_archive(const std::string& path, std::uintmax_t offset,
                               const std::string& requested_type) {
  ArchiveReadResult result;
  result.offset = offset;

  std::string manual_type;
  if (!requested_type.empty()) {
    manual_type = resolve_container_type(requested_type);
    if (manual_type.empty()) {
      result.error = "unsupported manual container type '" + requested_type +
                     "'; run 'fwctl list-formats' for valid names";
      return result;
    }
    result.container_type = manual_type;
  }

  struct archive* archive = archive_read_new();
  if (archive == nullptr) {
    result.error = "archive_read_new failed";
    return result;
  }

  enable_all_filters(archive);
  if (manual_type.empty()) {
    enable_all_formats(archive);
  } else {
    for (const auto& alias : format_table()) {
      if (alias.canonical == manual_type) {
        alias.enabler(archive);
        break;
      }
    }
  }

  StreamClient client;
  client.file = std::fopen(path.c_str(), "rb");
  if (client.file == nullptr) {
    result.error = std::string("cannot open file: ") + std::strerror(errno);
    archive_read_free(archive);
    return result;
  }
  if (offset > 0) {
    if (std::fseek(client.file, static_cast<long>(offset), SEEK_SET) != 0) {
      result.error = "cannot seek to requested offset";
      std::fclose(client.file);
      archive_read_free(archive);
      return result;
    }
  }
  client.offset = static_cast<la_int64_t>(offset);

  archive_read_set_seek_callback(archive, stream_seek);
  int status = archive_read_open2(archive, &client, stream_open, stream_read,
                                  stream_skip, stream_close);
  struct archive_entry* entry = nullptr;
  if (status == ARCHIVE_OK) {
    status = archive_read_next_header(archive, &entry);
  }

  if (status == ARCHIVE_OK || status == ARCHIVE_WARN) {
    result.recognized = true;
    result.format_name = archive_format_name(archive) != nullptr
                             ? archive_format_name(archive)
                             : "unknown";
    result.compression_name = filter_chain_name(archive);
    if (result.container_type.empty()) {
      const char* canonical =
          canonical_name_for_code(archive_format(archive));
      result.container_type = canonical != nullptr ? canonical : "unknown";
    }

    while (entry != nullptr) {
      const char* entry_path = archive_entry_pathname(entry);
      ArchiveEntry item;
      item.path = entry_path != nullptr ? entry_path : "";
      item.size = static_cast<std::uintmax_t>(
          std::max<la_int64_t>(archive_entry_size(entry), 0));
      item.is_directory = archive_entry_filetype(entry) == AE_IFDIR;
      result.entries.push_back(std::move(item));
      archive_read_data_skip(archive);

      entry = nullptr;
      const int next_status = archive_read_next_header(archive, &entry);
      if (next_status == ARCHIVE_EOF) {
        break;
      }
      if (next_status == ARCHIVE_FATAL) {
        result.error = archive_error_string(archive) != nullptr
                           ? archive_error_string(archive)
                           : "fatal archive error";
        break;
      }
      if (next_status != ARCHIVE_OK && next_status != ARCHIVE_WARN) {
        break;
      }
    }
  } else {
    result.error = archive_error_string(archive) != nullptr
                       ? archive_error_string(archive)
                       : "unrecognized container format";
  }

  archive_read_free(archive);
  std::fclose(client.file);
  return result;
}

}  // namespace fwctl
