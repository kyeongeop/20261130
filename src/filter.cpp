#include "fwperm/filter.hpp"

#include <algorithm>

#include "fwperm/string_util.hpp"

namespace fwperm {

namespace {

bool matchesAnyName(const std::string& actual,
                    const std::vector<std::string>& expected) {
    if (expected.empty()) return true;
    for (const std::string& value : expected) {
        if (actual == value) return true;
    }
    return false;
}

bool matchesAnyId(uint32_t actual, const std::vector<uint32_t>& expected) {
    if (expected.empty()) return true;
    return std::find(expected.begin(), expected.end(), actual) !=
           expected.end();
}

}  // namespace

QueryFilter::QueryFilter(FilterSpec spec) : spec_(std::move(spec)) {}

bool QueryFilter::matches(const FileEntry& entry) const {
    if (!spec_.path_globs.empty()) {
        bool glob_hit = false;
        for (const std::string& pattern : spec_.path_globs) {
            if (globMatch(pattern, entry.path)) {
                glob_hit = true;
                break;
            }
        }
        if (!glob_hit) return false;
    }

    if (!spec_.path_substrings.empty()) {
        bool substring_hit = false;
        for (const std::string& needle : spec_.path_substrings) {
            if (containsCaseInsensitive(entry.path, needle)) {
                substring_hit = true;
                break;
            }
        }
        if (!substring_hit) return false;
    }

    if (!spec_.owners.empty() && !matchesAnyName(entry.owner, spec_.owners)) {
        return false;
    }
    if (!spec_.owner_ids.empty() &&
        !matchesAnyId(entry.uid, spec_.owner_ids)) {
        return false;
    }
    if (!spec_.groups.empty() &&
        !matchesAnyName(entry.group, spec_.groups)) {
        return false;
    }
    if (!spec_.group_ids.empty() &&
        !matchesAnyId(entry.gid, spec_.group_ids)) {
        return false;
    }
    if (!spec_.layers.empty() &&
        !matchesAnyName(entry.layer, spec_.layers)) {
        return false;
    }
    if (!spec_.types.empty() &&
        std::find(spec_.types.begin(), spec_.types.end(), entry.type) ==
            spec_.types.end()) {
        return false;
    }

    if (spec_.has_special_filter) {
        const uint16_t special =
            static_cast<uint16_t>(entry.mode & (kSetuid | kSetgid | kSticky));
        if (spec_.all_special != 0 &&
            (special & spec_.all_special) != spec_.all_special) {
            return false;
        }
        if (!spec_.any_special.empty()) {
            bool any_hit = false;
            for (uint16_t bit : spec_.any_special) {
                if ((special & bit) != 0) {
                    any_hit = true;
                    break;
                }
            }
            if (!any_hit) return false;
        }
    }

    if (spec_.mode_all != 0 &&
        (entry.mode & spec_.mode_all) != spec_.mode_all) {
        return false;
    }
    if (spec_.mode_any != 0 && (entry.mode & spec_.mode_any) == 0) {
        return false;
    }

    if (spec_.world_writable) {
        const bool is_writable = (entry.mode & 0002) != 0;
        if (spec_.world_writable_only) {
            if (!(is_writable && (entry.mode & kSticky) == 0)) return false;
        } else if (!is_writable) {
            return false;
        }
    }

    if (!spec_.include_no_raw_offset && !entry.raw_offset_valid) {
        return false;
    }
    return true;
}

std::string describeFilter(const FilterSpec& spec) {
    std::string description;
    auto append = [&](const std::string& part) {
        if (!description.empty()) description += " ";
        description += part;
    };
    if (!spec.path_globs.empty()) append("path-glob");
    if (!spec.path_substrings.empty()) append("path-contains");
    if (!spec.owners.empty() || !spec.owner_ids.empty()) append("owner");
    if (!spec.groups.empty() || !spec.group_ids.empty()) append("group");
    if (!spec.layers.empty()) append("layer");
    if (!spec.types.empty()) append("type");
    if (spec.has_special_filter) append("special-bits");
    if (spec.world_writable) append("world-writable");
    if (spec.mode_any || spec.mode_all) append("mode");
    return description.empty() ? "all entries" : description;
}

}  // namespace fwperm
