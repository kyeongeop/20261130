#include "fwperm/store.hpp"

#include <fstream>
#include <sstream>

#include "fwperm/json.hpp"

namespace fwperm {

using json::Value;

static Value strOrNull(const std::string& value) {
    return value.empty() ? Value(nullptr) : Value(value);
}

static std::string getString(const Value& object, const std::string& key) {
    const Value* value = object.find(key);
    return (value && value->isString()) ? value->asString() : std::string();
}

static int64_t getInt(const Value& object, const std::string& key,
                      int64_t fallback = 0) {
    const Value* value = object.find(key);
    return (value && value->isInt()) ? value->asInt() : fallback;
}

std::string IndexStore::toJsonLine(const FileEntry& entry) {
    json::Object object;
    object.emplace("id", Value(static_cast<int64_t>(entry.id)));
    object.emplace("path", Value(entry.path));
    object.emplace("link_target", strOrNull(entry.link_target));
    object.emplace("type", Value(fileTypeName(entry.type)));
    object.emplace("mode", Value(static_cast<int64_t>(entry.mode)));
    object.emplace("mode_text", Value(modeString(entry.mode, entry.type)));
    object.emplace("special", Value(specialBitsString(entry.mode)));
    object.emplace("uid", Value(static_cast<int64_t>(entry.uid)));
    object.emplace("gid", Value(static_cast<int64_t>(entry.gid)));
    object.emplace("owner", strOrNull(entry.owner));
    object.emplace("group", strOrNull(entry.group));
    object.emplace("size", Value(static_cast<int64_t>(entry.size)));
    object.emplace("mtime", Value(entry.mtime));
    object.emplace("layer", Value(entry.layer));
    object.emplace("source", Value(entry.source));
    object.emplace("depth", Value(entry.depth));
    object.emplace("header_offset", Value(entry.header_offset));
    object.emplace("data_offset", Value(entry.data_offset));
    object.emplace("raw_offset_valid", Value(entry.raw_offset_valid));
    object.emplace("archive_format", strOrNull(entry.archive_format));
    return json::serialize(Value(std::move(object)));
}

static FileType parseFileType(const std::string& name) {
    if (name == "file") return FileType::Regular;
    if (name == "dir") return FileType::Directory;
    if (name == "symlink") return FileType::Symlink;
    if (name == "block") return FileType::BlockDevice;
    if (name == "char") return FileType::CharDevice;
    if (name == "fifo") return FileType::Fifo;
    if (name == "socket") return FileType::Socket;
    return FileType::Other;
}

bool IndexStore::fromJsonLine(const std::string& line, FileEntry& entry,
                              std::string& error) {
    json::ParseResult parsed = json::parse(line);
    if (!parsed.ok) {
        error = parsed.error;
        return false;
    }
    if (!parsed.value.isObject()) {
        error = "index line is not a JSON object";
        return false;
    }
    const Value& object = parsed.value;
    entry.id = static_cast<uint64_t>(getInt(object, "id"));
    entry.path = getString(object, "path");
    entry.link_target = getString(object, "link_target");
    entry.type = parseFileType(getString(object, "type"));
    entry.mode = static_cast<uint16_t>(getInt(object, "mode"));
    entry.uid = static_cast<uint32_t>(getInt(object, "uid"));
    entry.gid = static_cast<uint32_t>(getInt(object, "gid"));
    entry.owner = getString(object, "owner");
    entry.group = getString(object, "group");
    entry.size = static_cast<uint64_t>(getInt(object, "size"));
    entry.mtime = getInt(object, "mtime");
    entry.layer = getString(object, "layer");
    entry.source = getString(object, "source");
    entry.depth = static_cast<int>(getInt(object, "depth"));
    entry.header_offset = getInt(object, "header_offset", -1);
    entry.data_offset = getInt(object, "data_offset", -1);
    entry.archive_format = getString(object, "archive_format");
    const Value* valid = object.find("raw_offset_valid");
    entry.raw_offset_valid = valid && valid->isBool() && valid->asBool();
    return true;
}

bool IndexStore::write(const std::filesystem::path& index_file,
                       const IndexMeta& meta,
                       const std::vector<FileEntry>& entries) {
    std::ofstream out(index_file, std::ios::binary | std::ios::trunc);
    if (!out) return false;

    json::Object meta_object;
    json::Array roots;
    for (const auto& root : meta.roots) roots.push_back(Value(root));
    meta_object.emplace("format", Value("fwperm-index"));
    meta_object.emplace("schema_version", Value(meta.schema_version));
    meta_object.emplace("created_at", Value(meta.created_at));
    meta_object.emplace("roots", Value(std::move(roots)));
    meta_object.emplace("max_depth", Value(meta.max_depth));
    meta_object.emplace("nested_cache", strOrNull(meta.nested_cache));
    meta_object.emplace("entry_count",
                        Value(static_cast<int64_t>(meta.entry_count)));
    out << json::serialize(Value(std::move(meta_object))) << '\n';
    for (const FileEntry& entry : entries) {
        out << toJsonLine(entry) << '\n';
    }
    return static_cast<bool>(out);
}

IndexStore::LoadResult IndexStore::load(const std::filesystem::path& index_file) {
    LoadResult result;
    std::ifstream in(index_file, std::ios::binary);
    if (!in) {
        result.error = "cannot open index file: " + index_file.string();
        return result;
    }
    std::string line;
    bool first = true;
    uint64_t line_number = 0;
    while (std::getline(in, line)) {
        ++line_number;
        if (line.empty()) continue;
        json::ParseResult parsed = json::parse(line);
        if (!parsed.ok) {
            result.error = "line " + std::to_string(line_number) + ": " +
                           parsed.error;
            return result;
        }
        if (first) {
            first = false;
            if (parsed.value.isObject() && parsed.value.find("format")) {
                const Value& meta_object = parsed.value;
                result.meta.schema_version =
                    getString(meta_object, "schema_version");
                result.meta.created_at = getString(meta_object, "created_at");
                result.meta.max_depth =
                    static_cast<int>(getInt(meta_object, "max_depth"));
                result.meta.nested_cache =
                    getString(meta_object, "nested_cache");
                result.meta.entry_count =
                    static_cast<uint64_t>(getInt(meta_object, "entry_count"));
                const Value* roots = meta_object.find("roots");
                if (roots && roots->isArray()) {
                    for (const Value& root : roots->asArray()) {
                        if (root.isString()) {
                            result.meta.roots.push_back(root.asString());
                        }
                    }
                }
                continue;
            }
        }
        FileEntry entry;
        std::string error;
        if (!fromJsonLine(line, entry, error)) {
            result.error = "line " + std::to_string(line_number) + ": " + error;
            return result;
        }
        result.entries.push_back(std::move(entry));
    }
    result.ok = true;
    return result;
}

}  // namespace fwperm
