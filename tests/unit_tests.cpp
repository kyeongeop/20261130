#include <cassert>
#include <filesystem>
#include <iostream>
#include <sys/stat.h>

#include "fwperm/filter.hpp"
#include "fwperm/json.hpp"
#include "fwperm/store.hpp"
#include "fwperm/string_util.hpp"
#include "fwperm/types.hpp"

using namespace fwperm;

static void testModeString() {
    assert(modeString(04755, FileType::Regular) == "-rwsr-xr-x");
    assert(modeString(02755, FileType::Regular) == "-rwxr-sr-x");
    assert(modeString(01777, FileType::Directory) == "drwxrwxrwt");
    assert(modeString(0755, FileType::Directory) == "drwxr-xr-x");
    assert(modeString(04644, FileType::Regular) == "-rwSr--r--");
    assert(modeString(01666, FileType::Fifo) == "prw-rw-rwT");
    assert(specialBitsString(04755) == "setuid");
    assert(specialBitsString(06755) == "setuid,setgid");
    assert(specialBitsString(01777) == "sticky");
    assert(specialBitsString(0644) == "-");
}

static void testGlob() {
    assert(globMatch("*.txt", "a/b/c.txt"));
    assert(!globMatch("*.txt", "a/b/c.bin"));
    assert(globMatch("test.tar/*", "test.tar/bin/busybox"));
    assert(globMatch("???", "abc"));
    assert(!globMatch("???", "abcd"));
    assert(globMatch("*shadow*", "etc/shadow-"));
}

static FileEntry makeEntry(std::string path, uint16_t mode,
                           std::string owner = "root",
                           std::string group = "root", uint32_t uid = 0,
                           uint32_t gid = 0,
                           std::string layer = "rootfs.tar") {
    FileEntry entry;
    entry.path = std::move(path);
    entry.mode = mode;
    entry.type = fileTypeFromMode(S_IFREG | mode);
    entry.owner = std::move(owner);
    entry.group = std::move(group);
    entry.uid = uid;
    entry.gid = gid;
    entry.layer = std::move(layer);
    entry.raw_offset_valid = true;
    return entry;
}

static void testFilter() {
    const FileEntry suid = makeEntry("rootfs.tar/bin/ping", 04755);
    const FileEntry world_write =
        makeEntry("rootfs.tar/tmp/run.log", 01666, "daemon", "daemon", 1, 1);
    const FileEntry normal = makeEntry("rootfs.tar/etc/config", 0644);

    FilterSpec spec;
    spec.has_special_filter = true;
    spec.any_special.push_back(kSetuid);
    QueryFilter suid_filter(spec);
    assert(suid_filter.matches(suid));
    assert(!suid_filter.matches(world_write));
    assert(!suid_filter.matches(normal));

    FilterSpec ww_spec;
    ww_spec.world_writable = true;
    ww_spec.world_writable_only = true;
    QueryFilter ww_filter(ww_spec);
    assert(!ww_filter.matches(suid));
    assert(!ww_filter.matches(world_write));
    assert(ww_filter.matches(makeEntry("x", 0666)));

    FilterSpec owner_spec;
    owner_spec.owners.push_back("daemon");
    assert(QueryFilter(owner_spec).matches(world_write));
    assert(!QueryFilter(owner_spec).matches(normal));

    FilterSpec id_spec;
    id_spec.owner_ids.push_back(1);
    assert(QueryFilter(id_spec).matches(world_write));
    assert(!QueryFilter(id_spec).matches(normal));

    FilterSpec mode_spec;
    mode_spec.mode_all = 0002;
    assert(QueryFilter(mode_spec).matches(world_write));
    assert(!QueryFilter(mode_spec).matches(normal));

    FilterSpec layer_spec;
    layer_spec.layers.push_back("other.tar");
    assert(!QueryFilter(layer_spec).matches(suid));
}

static void testJsonRoundTrip() {
    json::Object object;
    object.emplace("path", json::Value("a/b \"quoted\""));
    object.emplace("mode", json::Value(04755));
    object.emplace("ok", json::Value(true));
    object.emplace("nothing", json::Value(nullptr));
    const std::string text = json::serialize(json::Value(std::move(object)));
    json::ParseResult parsed = json::parse(text);
    assert(parsed.ok);
    assert(parsed.value.find("path")->asString() == "a/b \"quoted\"");
    assert(parsed.value.find("mode")->asInt() == 04755);
    assert(parsed.value.find("ok")->asBool());
    assert(parsed.value.find("nothing")->isNull());
    assert(!json::parse("{not json").ok);
}

static void testStoreRoundTrip() {
    IndexMeta meta;
    meta.created_at = "2026-12-01T00:00:00+0800";
    meta.roots.push_back("rootfs.tar");
    meta.entry_count = 1;
    meta.nested_cache = "idx.cache";

    FileEntry entry;
    entry.id = 7;
    entry.path = "rootfs.tar/bin/ping";
    entry.type = FileType::Regular;
    entry.mode = 04755;
    entry.uid = entry.gid = 0;
    entry.owner = entry.group = "root";
    entry.layer = entry.source = "rootfs.tar";
    entry.header_offset = 512;
    entry.data_offset = 1024;
    entry.raw_offset_valid = true;
    entry.archive_format = "tar-gnu/none";

    const auto index_path =
        std::filesystem::temp_directory_path() / "fwperm-unit-index.jsonl";
    assert(IndexStore::write(index_path, meta, {entry}));
    IndexStore::LoadResult loaded = IndexStore::load(index_path);
    assert(loaded.ok);
    assert(loaded.meta.roots.size() == 1);
    assert(loaded.meta.nested_cache == "idx.cache");
    assert(loaded.entries.size() == 1);
    const FileEntry& restored = loaded.entries.front();
    assert(restored.id == 7);
    assert(restored.mode == 04755);
    assert(restored.header_offset == 512);
    assert(restored.data_offset == 1024);
    assert(restored.raw_offset_valid);
    assert(restored.path == "rootfs.tar/bin/ping");
    assert(restored.owner == "root");
    std::filesystem::remove(index_path);
}

int main() {
    testModeString();
    testGlob();
    testFilter();
    testJsonRoundTrip();
    testStoreRoundTrip();
    std::cout << "all unit tests passed\n";
    return 0;
}
