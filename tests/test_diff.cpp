#include "firmware_diff/firmware_diff.h"

#include <archive.h>
#include <archive_entry.h>

#include <algorithm>
#include <array>
#include <chrono>
#include <cstdint>
#include <filesystem>
#include <fstream>
#include <iostream>
#include <map>
#include <stdexcept>
#include <string>
#include <string_view>
#include <vector>

namespace fs = std::filesystem;
using firmware_diff::ChangeKind;
using firmware_diff::DiffResult;
using firmware_diff::EntryType;

namespace {

void check(bool condition, std::string_view message) {
    if (!condition) {
        throw std::runtime_error("check failed: " + std::string(message));
    }
}

void write_file(const fs::path& path, std::string_view bytes) {
    fs::create_directories(path.parent_path());
    std::ofstream output(path, std::ios::binary);
    output.write(bytes.data(), static_cast<std::streamsize>(bytes.size()));
    check(static_cast<bool>(output), "test fixture can be written");
}

void set_mode(const fs::path& path, fs::perms permissions) {
    std::error_code error;
    fs::permissions(path, permissions, fs::perm_options::replace, error);
    check(!error, "test fixture mode can be set");
}

const firmware_diff::Difference& find_change(const DiffResult& result,
                                             std::string_view path) {
    const auto found = std::find_if(
        result.changes.begin(), result.changes.end(),
        [&](const auto& change) { return change.path == path; });
    check(found != result.changes.end(),
          "expected changed path exists: " + std::string(path));
    return *found;
}

fs::path make_temp_root() {
    const auto stamp = std::chrono::steady_clock::now()
                           .time_since_epoch()
                           .count();
    const auto root = fs::temp_directory_path() /
                      ("firmware_diff_tests_" + std::to_string(stamp));
    fs::create_directories(root);
    return root;
}

DiffResult compare(const fs::path& old_path, const fs::path& new_path,
                   std::uint64_t block_size = 64 * 1024) {
    firmware_diff::CompareOptions options;
    options.block_size = block_size;
    return firmware_diff::compareFirmware(old_path, new_path, options);
}

void test_directory_changes(const fs::path& root) {
    const auto old_root = root / "directory/old";
    const auto new_root = root / "directory/new";
    fs::create_directories(old_root / "bin");
    fs::create_directories(new_root / "bin");

    write_file(old_root / "same.txt", "unchanged\n");
    write_file(new_root / "same.txt", "unchanged\n");
    write_file(old_root / "delete.txt", "remove me\n");
    write_file(new_root / "add.txt", "new file\n");
    write_file(old_root / "bin/app", "same executable\n");
    write_file(new_root / "bin/app", "same executable\n");
    set_mode(old_root / "bin/app", fs::perms::owner_all |
                                      fs::perms::group_read |
                                      fs::perms::group_exec |
                                      fs::perms::others_read |
                                      fs::perms::others_exec);
    set_mode(new_root / "bin/app", fs::perms::owner_all);
    write_file(old_root / "replaced.txt", "old payload\n");
    write_file(new_root / "replaced.txt", "new payload\n");
    fs::create_symlink("libfoo.so.1", old_root / "libfoo.so");
    fs::create_symlink("libfoo.so.2", new_root / "libfoo.so");
    write_file(old_root / "type-change", "now a file\n");
    fs::create_directories(new_root / "type-change");

    const auto result = compare(old_root, new_root);
    check(result.summary.added == 1, "one added path");
    check(result.summary.deleted == 1, "one deleted path");
    check(result.summary.replaced == 2, "content and type replacements");
    check(result.summary.permissions == 1, "one permission change");
    check(result.summary.symlinks == 1, "one symlink change");

    check(find_change(result, "add.txt").kind == ChangeKind::added,
          "added classification");
    check(find_change(result, "delete.txt").kind == ChangeKind::deleted,
          "deleted classification");
    check(find_change(result, "replaced.txt").kind == ChangeKind::replaced,
          "replaced classification");
    const auto& mode = find_change(result, "bin/app");
    check(mode.kind == ChangeKind::permissions && mode.permissions_changed,
          "permission-only classification");
    const auto& link = find_change(result, "libfoo.so");
    check(link.kind == ChangeKind::symlink && link.symlink_changed,
          "symlink classification");
    const auto& type = find_change(result, "type-change");
    check(type.kind == ChangeKind::replaced && type.type_changed,
          "type replacement classification");
    const auto unchanged = std::find_if(
        result.changes.begin(), result.changes.end(),
        [](const auto& change) { return change.path == "same.txt"; });
    check(unchanged == result.changes.end() && result.changes.size() == 6,
          "unchanged path omitted");
}

void test_block_diff(const fs::path& root) {
    const auto old_file = root / "blocks/old/firmware.bin";
    const auto new_file = root / "blocks/new/firmware.bin";
    std::string old_data(300 * 1024, '\0');
    auto new_data = old_data;
    new_data.replace(100000, 5, "ABCDE");
    write_file(old_file, old_data);
    write_file(new_file, new_data);

    const auto result = compare(old_file, new_file, 4096);
    check(result.changes.size() == 1, "one changed file");
    const auto& change = result.changes.front();
    check(change.content_changed, "content change detected");
    check(change.blocks.size() == 1, "single changed block");
    check(change.blocks[0].offset == 100000, "changed block offset");
    check(change.blocks[0].old_size == 5, "old changed range size");
    check(change.blocks[0].new_size == 5, "new changed range size");
    check(change.blocks[0].old_sha256.size() == 64,
          "old block digest is present");
    check(change.blocks[0].new_sha256.size() == 64,
          "new block digest is present");
}

class ArchiveWriter {
public:
    explicit ArchiveWriter(const fs::path& path) : path_(path) {
        handle_ = archive_write_new();
        check(handle_ != nullptr, "archive writer allocated");
        check(archive_write_set_format_pax_restricted(handle_) == ARCHIVE_OK,
              "pax writer configured");
        check(archive_write_add_filter_gzip(handle_) == ARCHIVE_OK,
              "gzip filter configured");
        check(archive_write_open_filename(handle_, path.c_str()) == ARCHIVE_OK,
              "archive output opened");
    }

    ~ArchiveWriter() {
        if (handle_ != nullptr) {
            archive_write_free(handle_);
        }
    }

    ArchiveWriter(const ArchiveWriter&) = delete;
    ArchiveWriter& operator=(const ArchiveWriter&) = delete;

    void add_directory(std::string_view name, std::uint32_t mode,
                       std::int64_t mtime) {
        archive_entry* entry = archive_entry_new();
        archive_entry_set_pathname(entry, std::string(name).c_str());
        archive_entry_set_filetype(entry, AE_IFDIR);
        archive_entry_set_perm(entry, mode);
        archive_entry_set_size(entry, 0);
        archive_entry_set_mtime(entry, mtime, 0);
        write_header(entry);
        archive_entry_free(entry);
    }

    void add_file(std::string_view name, std::string_view data,
                  std::uint32_t mode, std::int64_t mtime) {
        archive_entry* entry = archive_entry_new();
        archive_entry_set_pathname(entry, std::string(name).c_str());
        archive_entry_set_filetype(entry, AE_IFREG);
        archive_entry_set_perm(entry, mode);
        archive_entry_set_size(entry, static_cast<la_int64_t>(data.size()));
        archive_entry_set_mtime(entry, mtime, 0);
        write_header(entry);
        std::size_t written = 0;
        while (written < data.size()) {
            const auto count = archive_write_data(
                handle_, data.data() + written, data.size() - written);
            check(count > 0, "archive entry data written");
            written += static_cast<std::size_t>(count);
        }
        archive_entry_free(entry);
    }

    void add_symlink(std::string_view name, std::string_view target,
                     std::uint32_t mode, std::int64_t mtime) {
        archive_entry* entry = archive_entry_new();
        archive_entry_set_pathname(entry, std::string(name).c_str());
        archive_entry_set_filetype(entry, AE_IFLNK);
        archive_entry_set_perm(entry, mode);
        archive_entry_set_symlink(entry, std::string(target).c_str());
        archive_entry_set_size(entry, 0);
        archive_entry_set_mtime(entry, mtime, 0);
        write_header(entry);
        archive_entry_free(entry);
    }

    void finish() {
        check(archive_write_close(handle_) == ARCHIVE_OK,
              "archive output closed");
        check(archive_write_free(handle_) == ARCHIVE_OK,
              "archive writer freed");
        handle_ = nullptr;
    }

private:
    void write_header(archive_entry* entry) {
        check(archive_write_header(handle_, entry) == ARCHIVE_OK,
              "archive entry header written");
    }

    fs::path path_;
    archive* handle_ = nullptr;
};

void populate_archive(const fs::path& path, std::string_view payload,
                      std::string_view symlink_target, std::uint32_t app_mode,
                      std::int64_t mtime) {
    ArchiveWriter writer(path);
    writer.add_directory("bin", 0755, mtime);
    writer.add_file("bin/app", payload, app_mode, mtime);
    writer.add_symlink("bin/current", symlink_target, 0777, mtime);
    writer.add_file("etc/version", "2026.12\n", 0644, mtime);
    writer.finish();
}

void test_archive_changes(const fs::path& root) {
    const auto old_archive = root / "archive/old.tar.gz";
    const auto same_archive = root / "archive/same.tar.gz";
    const auto mode_archive = root / "archive/mode.tar.gz";
    const auto changed_archive = root / "archive/changed.tar.gz";
    fs::create_directories(old_archive.parent_path());

    populate_archive(old_archive, "same firmware payload\n", "app", 0755,
                     1'600'000'000);
    populate_archive(same_archive, "same firmware payload\n", "app", 0755,
                     1'700'000'000);
    populate_archive(mode_archive, "same firmware payload\n", "app", 0750,
                     1'700'000'000);
    populate_archive(changed_archive, "different firmware\n", "other", 0700,
                     1'700'000'000);

    const auto identical = compare(old_archive, same_archive);
    check(identical.empty(), "archive metadata timestamps are ignored");

    const auto mode_only = compare(old_archive, mode_archive);
    const auto& mode_change = find_change(mode_only, "bin/app");
    check(mode_change.kind == ChangeKind::permissions &&
              mode_change.permissions_changed &&
              !mode_change.content_changed,
          "archive permission-only change detected");

    const auto changed = compare(old_archive, changed_archive);
    const auto& app = find_change(changed, "bin/app");
    check(app.kind == ChangeKind::replaced && app.content_changed,
          "archive content comparison uses decompressed payload");
    check(app.permissions_changed, "archive permission change detected");
    const auto& link = find_change(changed, "bin/current");
    check(link.kind == ChangeKind::symlink && link.symlink_changed,
          "archive symlink change detected");
    const auto version = std::find_if(
        changed.changes.begin(), changed.changes.end(),
        [](const auto& item) { return item.path == "etc/version"; });
    check(version == changed.changes.end(),
          "unchanged archive entry omitted");
}

void test_renderers(const fs::path& root) {
    const auto old_root = root / "render/old";
    const auto new_root = root / "render/new";
    write_file(old_root / "firmware.bin", "abc");
    write_file(new_root / "firmware.bin", "abd");

    const auto result = compare(old_root, new_root, 1);
    check(result.changes.front().old_entry.sha256 ==
              "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
          "SHA-256 known vector");
    const auto json = firmware_diff::render_json(result);
    check(json.find("\"kind\":\"replaced\"") != std::string::npos,
          "JSON contains replacement kind");
    check(json.find("\"blocks\":[") != std::string::npos,
          "JSON contains block array");
    const auto text = firmware_diff::render_text(result);
    check(text.find("REPLACED firmware.bin") != std::string::npos,
          "text report contains path");
    check(firmware_diff::format_permissions(0755) == "0755",
          "permission formatting");
    check(firmware_diff::to_string(EntryType::symlink) == "symlink",
          "entry type formatting");
}

} // namespace

int main() {
    const auto root = make_temp_root();
    try {
        test_directory_changes(root);
        test_block_diff(root);
        test_archive_changes(root);
        test_renderers(root);
        fs::remove_all(root);
        std::cout << "all firmware_diff tests passed\n";
        return 0;
    } catch (const std::exception& error) {
        std::cerr << "firmware_diff tests failed: " << error.what() << '\n';
        return 1;
    }
}
