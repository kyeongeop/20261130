#pragma once

#include <filesystem>
#include <string>
#include <vector>

#include "fwperm/types.hpp"

namespace fwperm {

struct IndexMeta {
    std::string schema_version = "1";
    std::string created_at;
    std::vector<std::string> roots;
    std::string nested_cache;
    int max_depth = 0;
    uint64_t entry_count = 0;
};

class IndexStore {
public:
    static std::string toJsonLine(const FileEntry& entry);
    static bool fromJsonLine(const std::string& line, FileEntry& entry,
                             std::string& error);

    static bool write(const std::filesystem::path& index_file,
                      const IndexMeta& meta,
                      const std::vector<FileEntry>& entries);

    struct LoadResult {
        bool ok = false;
        std::string error;
        IndexMeta meta;
        std::vector<FileEntry> entries;
    };

    static LoadResult load(const std::filesystem::path& index_file);
};

}  // namespace fwperm
