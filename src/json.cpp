#include "firmware_diff/firmware_diff.h"

#include <cstdint>
#include <iomanip>
#include <sstream>
#include <string>
#include <string_view>

namespace firmware_diff {
namespace {

std::string quote(std::string_view value) {
    static constexpr char kHex[] = "0123456789abcdef";
    std::string result;
    result.reserve(value.size() + 2);
    result.push_back('"');
    for (const unsigned char byte : value) {
        switch (byte) {
        case '"':
            result += "\\\"";
            break;
        case '\\':
            result += "\\\\";
            break;
        case '\b':
            result += "\\b";
            break;
        case '\f':
            result += "\\f";
            break;
        case '\n':
            result += "\\n";
            break;
        case '\r':
            result += "\\r";
            break;
        case '\t':
            result += "\\t";
            break;
        default:
            if (byte < 0x20U) {
                result += "\\u00";
                result.push_back(kHex[byte >> 4U]);
                result.push_back(kHex[byte & 0x0fU]);
            } else {
                result.push_back(static_cast<char>(byte));
            }
            break;
        }
    }
    result.push_back('"');
    return result;
}

void write_metadata(std::ostringstream& out, const EntryMetadata& entry) {
    out << "{\"type\":" << quote(to_string(entry.type))
        << ",\"permissions\":" << entry.permissions
        << ",\"mode\":" << quote(format_permissions(entry.permissions))
        << ",\"size\":" << entry.size
        << ",\"sha256\":" << quote(entry.sha256)
        << ",\"link_target\":" << quote(entry.link_target) << '}';
}

std::string upper(std::string_view value) {
    std::string result(value);
    for (auto& character : result) {
        if (character >= 'a' && character <= 'z') {
            character = static_cast<char>(character - 'a' + 'A');
        }
    }
    return result;
}

void write_text_metadata(std::ostringstream& out,
                         const EntryMetadata& entry) {
    out << "  type=" << to_string(entry.type)
        << " mode=" << format_permissions(entry.permissions)
        << " size=" << entry.size;
    if (!entry.sha256.empty()) {
        out << " sha256=" << entry.sha256;
    }
    if (!entry.link_target.empty()) {
        out << " target=" << entry.link_target;
    }
    out << '\n';
}

} // namespace

std::string render_json(const DiffResult& result) {
    std::ostringstream out;
    out << "{\"old_source\":" << quote(result.old_source)
        << ",\"new_source\":" << quote(result.new_source)
        << ",\"summary\":{\"added\":" << result.summary.added
        << ",\"deleted\":" << result.summary.deleted
        << ",\"replaced\":" << result.summary.replaced
        << ",\"permissions\":" << result.summary.permissions
        << ",\"symlinks\":" << result.summary.symlinks
        << "},\"changes\":[";
    bool first = true;
    for (const auto& change : result.changes) {
        if (!first) {
            out << ',';
        }
        first = false;
        const bool has_old = change.kind != ChangeKind::added;
        const bool has_new = change.kind != ChangeKind::deleted;
        out << "{\"path\":" << quote(change.path)
            << ",\"kind\":" << quote(to_string(change.kind))
            << ",\"content_changed\":"
            << (change.content_changed ? "true" : "false")
            << ",\"permissions_changed\":"
            << (change.permissions_changed ? "true" : "false")
            << ",\"symlink_changed\":"
            << (change.symlink_changed ? "true" : "false")
            << ",\"type_changed\":"
            << (change.type_changed ? "true" : "false") << ",\"old\":";
        if (has_old) {
            write_metadata(out, change.old_entry);
        } else {
            out << "null";
        }
        out << ",\"new\":";
        if (has_new) {
            write_metadata(out, change.new_entry);
        } else {
            out << "null";
        }
        out << ",\"blocks\":[";
        bool first_block = true;
        for (const auto& block : change.blocks) {
            if (!first_block) {
                out << ',';
            }
            first_block = false;
            out << "{\"offset\":" << block.offset
                << ",\"old_size\":" << block.old_size
                << ",\"new_size\":" << block.new_size
                << ",\"old_sha256\":" << quote(block.old_sha256)
                << ",\"new_sha256\":" << quote(block.new_sha256) << '}';
        }
        out << "]}";
    }
    out << "]}\n";
    return out.str();
}

std::string render_text(const DiffResult& result) {
    std::ostringstream out;
    out << "firmware diff\n"
        << "old: " << result.old_source << '\n'
        << "new: " << result.new_source << '\n'
        << "summary: added=" << result.summary.added
        << " deleted=" << result.summary.deleted
        << " replaced=" << result.summary.replaced
        << " permissions=" << result.summary.permissions
        << " symlinks=" << result.summary.symlinks << '\n';

    for (const auto& change : result.changes) {
        out << upper(to_string(change.kind)) << ' ' << change.path << '\n';
        if (change.kind == ChangeKind::added) {
            write_text_metadata(out, change.new_entry);
        } else if (change.kind == ChangeKind::deleted) {
            write_text_metadata(out, change.old_entry);
        } else {
            if (change.type_changed) {
                out << "  type: " << to_string(change.old_entry.type)
                    << " -> " << to_string(change.new_entry.type) << '\n';
            }
            if (change.content_changed) {
                out << "  sha256: " << change.old_entry.sha256 << " -> "
                    << change.new_entry.sha256 << '\n';
            }
            if (change.permissions_changed) {
                out << "  permissions: "
                    << format_permissions(change.old_entry.permissions)
                    << " -> "
                    << format_permissions(change.new_entry.permissions)
                    << '\n';
            }
            if (change.symlink_changed) {
                out << "  target: " << change.old_entry.link_target << " -> "
                    << change.new_entry.link_target << '\n';
            }
            if (!change.blocks.empty()) {
                out << "  changed_blocks: " << change.blocks.size() << '\n';
            }
            for (const auto& block : change.blocks) {
                out << "  BLOCK offset=" << block.offset
                    << " old=" << block.old_size
                    << " new=" << block.new_size
                    << " old_sha256="
                    << (block.old_sha256.empty() ? "-" : block.old_sha256)
                    << " new_sha256="
                    << (block.new_sha256.empty() ? "-" : block.new_sha256)
                    << '\n';
            }
        }
    }
    if (result.changes.empty()) {
        out << "no differences\n";
    }
    return out.str();
}

} // namespace firmware_diff
