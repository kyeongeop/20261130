#pragma once

#include <cstdint>
#include <filesystem>
#include <string>
#include <vector>

#include "fwperm/types.hpp"

namespace fwperm {

struct ScanOptions {
    int max_depth = 4;
    bool follow_symlinks = false;
    std::vector<std::string> archive_suffixes = {
        ".tar", ".tar.gz", ".tgz", ".tar.bz2", ".tbz2", ".tar.xz", ".txz",
        ".tar.zst", ".tzst", ".cpio", ".zip", ".a", ".ar", ".deb", ".ipk",
        ".apk"};
};

struct ScanStats {
    uint64_t archives_opened = 0;
    uint64_t archives_skipped = 0;
    uint64_t warnings = 0;
};

struct ScanResult {
    bool ok = false;
    std::string error;
    std::vector<FileEntry> entries;
    std::vector<std::string> layers;
    ScanStats stats;
};

class Scanner {
public:
    explicit Scanner(ScanOptions options = {});
    void setCacheDirectory(std::filesystem::path cache_dir);

    ScanResult scan(const std::vector<std::filesystem::path>& roots);

    const std::vector<std::string>& warnings() const { return warnings_; }

private:
    ScanOptions options_;
    std::vector<std::string> warnings_;
    uint64_t next_id_ = 1;
    std::filesystem::path cache_dir_;
    bool keep_nested_archives_ = false;

    void scanFilesystem(const std::filesystem::path& root,
                        const std::string& layer,
                        std::vector<FileEntry>& entries, ScanStats& stats);

    void scanArchive(const std::filesystem::path& archive_path,
                     const std::string& parent_layer, int depth,
                     std::vector<FileEntry>& entries, ScanStats& stats,
                     const std::string& logical_name = "");

    bool looksLikeArchive(const std::string& path) const;
    void addWarning(const std::string& message);
};

}  // namespace fwperm
