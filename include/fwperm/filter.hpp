#pragma once

#include <cstdint>
#include <string>
#include <vector>

#include "fwperm/types.hpp"

namespace fwperm {

struct FilterSpec {
    std::vector<std::string> path_globs;
    std::vector<std::string> path_substrings;
    std::vector<std::string> owners;
    std::vector<uint32_t> owner_ids;
    std::vector<std::string> groups;
    std::vector<uint32_t> group_ids;
    std::vector<std::string> layers;
    std::vector<FileType> types;
    std::vector<uint16_t> any_special;
    uint16_t all_special = 0;
    uint16_t mode_any = 0;
    uint16_t mode_all = 0;
    bool world_writable = false;
    bool world_writable_only = false;
    bool include_no_raw_offset = true;
    bool has_special_filter = false;
};

class QueryFilter {
public:
    explicit QueryFilter(FilterSpec spec);

    bool matches(const FileEntry& entry) const;
    const FilterSpec& spec() const { return spec_; }

private:
    FilterSpec spec_;
};

std::string describeFilter(const FilterSpec& spec);

}  // namespace fwperm
