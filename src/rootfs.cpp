#include "rootfs.hpp"
#include "archive_api.hpp"

#include <cstring>
#include <system_error>

namespace bootchain {
namespace {

// Normalize an image-internal path: ensure a single leading '/', collapse
// "." and ".." lexically without ever escaping the root.
std::string normalize(const std::string& path) {
  std::vector<std::string> parts;
  std::string cur;
  for (char c : path) {
    if (c == '/') {
      if (cur == "..") {
        if (!parts.empty()) parts.pop_back();
      } else if (!cur.empty() && cur != ".") {
        parts.push_back(cur);
      }
      cur.clear();
    } else {
      cur += c;
    }
  }
  if (cur == "..") {
    if (!parts.empty()) parts.pop_back();
  } else if (!cur.empty() && cur != ".") {
    parts.push_back(cur);
  }
  std::string out;
  for (const auto& p : parts) out += '/' + p;
  return out.empty() ? std::string("/") : out;
}

class DirRootfs final : public Rootfs {
public:
  explicit DirRootfs(std::filesystem::path root) : root_(std::move(root)) {}

  std::optional<EntryType> type(const std::string& path) const override {
    std::error_code ec;
    auto st = std::filesystem::symlink_status(real(path), ec);
    if (ec) return std::nullopt;
    if (std::filesystem::is_regular_file(st)) return EntryType::File;
    if (std::filesystem::is_directory(st)) return EntryType::Directory;
    if (std::filesystem::is_symlink(st)) return EntryType::Symlink;
    return EntryType::Other;
  }

  std::optional<std::string> read_file(const std::string& path) const override {
    std::error_code ec;
    if (!std::filesystem::is_regular_file(real(path), ec)) return std::nullopt;
    FILE* f = std::fopen(real(path).c_str(), "rb");
    if (!f) return std::nullopt;
    std::string data;
    char buf[8192];
    size_t n;
    while ((n = std::fread(buf, 1, sizeof buf, f)) > 0) data.append(buf, n);
    std::fclose(f);
    return data;
  }

  std::optional<std::string> read_link(const std::string& path) const override {
    std::error_code ec;
    auto t = std::filesystem::read_symlink(real(path), ec);
    if (ec) return std::nullopt;
    return t.generic_string();
  }

  std::vector<std::string> list_dir(const std::string& path) const override {
    std::vector<std::string> out;
    std::error_code ec;
    for (const auto& e : std::filesystem::directory_iterator(real(path), ec))
      out.push_back(e.path().filename().string());
    return out;
  }

private:
  std::filesystem::path real(const std::string& path) const {
    return root_ / normalize(path).substr(1);
  }
  std::filesystem::path root_;
};

class ArchiveRootfs final : public Rootfs {
public:
  struct Entry {
    EntryType type = EntryType::Other;
    std::string data;   // file content
    std::string target; // symlink target
  };

  bool load(const std::filesystem::path& image, std::string& err) {
    archive* a = archive_read_new();
    archive_read_support_filter_all(a);
    archive_read_support_format_all(a);
    if (archive_read_open_filename(a, image.c_str(), 16384) != ARCHIVE_OK) {
      err = archive_error_string(a);
      archive_read_free(a);
      return false;
    }
    archive_entry* ent;
    while (archive_read_next_header(a, &ent) == ARCHIVE_OK) {
      std::string name = normalize(archive_entry_pathname(ent));
      Entry e;
      switch (archive_entry_filetype(ent)) {
      case AE_IFREG: {
        e.type = EntryType::File;
        char buf[16384];
        int64_t n;
        while ((n = archive_read_data(a, buf, sizeof buf)) > 0)
          e.data.append(buf, static_cast<size_t>(n));
        break;
      }
      case AE_IFLNK:
        e.type = EntryType::Symlink;
        if (const char* t = archive_entry_symlink(ent)) e.target = t;
        break;
      case AE_IFDIR:
        e.type = EntryType::Directory;
        break;
      default:
        e.type = EntryType::Other;
        break;
      }
      entries_[name] = std::move(e);
    }
    archive_read_free(a);
    if (entries_.empty()) {
      err = "archive contains no entries: " + image.string();
      return false;
    }
    return true;
  }

  std::optional<EntryType> type(const std::string& path) const override {
    auto it = entries_.find(normalize(path));
    if (it != entries_.end()) return it->second.type;
    // Archives often omit explicit directory entries; infer from prefixes.
    std::string prefix = normalize(path);
    if (prefix != "/") prefix += '/';
    for (const auto& kv : entries_)
      if (kv.first.size() > prefix.size() &&
          kv.first.compare(0, prefix.size(), prefix) == 0)
        return EntryType::Directory;
    return std::nullopt;
  }

  std::optional<std::string> read_file(const std::string& path) const override {
    auto it = entries_.find(normalize(path));
    if (it == entries_.end() || it->second.type != EntryType::File)
      return std::nullopt;
    return it->second.data;
  }

  std::optional<std::string> read_link(const std::string& path) const override {
    auto it = entries_.find(normalize(path));
    if (it == entries_.end() || it->second.type != EntryType::Symlink)
      return std::nullopt;
    return it->second.target;
  }

  std::vector<std::string> list_dir(const std::string& path) const override {
    std::vector<std::string> out;
    std::string prefix = normalize(path);
    if (prefix != "/") prefix += '/';
    for (const auto& [k, v] : entries_) {
      if (k.size() <= prefix.size() ||
          k.compare(0, prefix.size(), prefix) != 0)
        continue;
      std::string rest = k.substr(prefix.size());
      if (rest.find('/') == std::string::npos) out.push_back(rest);
    }
    return out;
  }

private:
  std::map<std::string, Entry> entries_;
};

} // namespace

bool Rootfs::executable_exists(const std::string& path) const {
  auto t = type(path);
  if (!t) return false;
  if (*t == EntryType::File) return true;
  if (*t != EntryType::Symlink) return false;
  auto target = read_link(path);
  if (!target) return false;
  std::string resolved;
  if (!target->empty() && target->front() == '/') {
    resolved = *target;
  } else {
    auto slash = path.find_last_of('/');
    std::string dir = slash == std::string::npos ? "/" : path.substr(0, slash);
    resolved = dir + "/" + *target;
  }
  // One level of indirection is enough for init.d style links; recurse with
  // a small depth cap for chains.
  for (int depth = 0; depth < 8; ++depth) {
    auto rt = type(resolved);
    if (!rt) return false;
    if (*rt == EntryType::File) return true;
    if (*rt != EntryType::Symlink) return false;
    auto nt = read_link(resolved);
    if (!nt) return false;
    if (!nt->empty() && nt->front() == '/') {
      resolved = *nt;
    } else {
      auto slash = resolved.find_last_of('/');
      resolved = resolved.substr(0, slash) + "/" + *nt;
    }
  }
  return false;
}

std::unique_ptr<Rootfs> Rootfs::open(const std::filesystem::path& source,
                                     std::string& err) {
  std::error_code ec;
  if (std::filesystem::is_directory(source, ec))
    return std::make_unique<DirRootfs>(source);
  if (std::filesystem::is_regular_file(source, ec)) {
    auto r = std::make_unique<ArchiveRootfs>();
    if (!r->load(source, err)) return nullptr;
    return r;
  }
  err = "not a directory or readable image: " + source.string();
  return nullptr;
}

} // namespace bootchain
