#include "firmware.hpp"

#include "archive_reader.hpp"

#include <algorithm>
#include <filesystem>
#include <fstream>
#include <stdexcept>

namespace fs = std::filesystem;

namespace fw {

const VirtualFile* FirmwareImage::find(const std::string& path) const {
  for (const auto& f : files_)
    if (f.path == path) return &f;
  return nullptr;
}

std::vector<const VirtualFile*>
FirmwareImage::with_suffix(const std::string& suffix) const {
  std::vector<const VirtualFile*> out;
  for (const auto& f : files_)
    if (f.path.size() >= suffix.size() &&
        f.path.compare(f.path.size() - suffix.size(), suffix.size(), suffix) == 0)
      out.push_back(&f);
  return out;
}

namespace {

std::string normalize(std::string p) {
  std::replace(p.begin(), p.end(), '\\', '/');
  while (p.starts_with("./")) p.erase(0, 2);
  while (!p.empty() && p.front() == '/') p.erase(p.begin());
  while (!p.empty() && p.back() == '/') p.pop_back();
  return p;
}

void load_directory(const fs::path& root, std::uintmax_t max_file_bytes,
                    FirmwareImage& image) {
  std::error_code ec;
  for (fs::recursive_directory_iterator it(root, ec), end; it != end; it.increment(ec)) {
    if (ec) { ec.clear(); continue; }
    if (!it->is_regular_file(ec)) continue;
    const auto size = it->file_size(ec);
    if (ec) { ec.clear(); continue; }
    if (max_file_bytes && size > max_file_bytes) continue;
    std::ifstream in(it->path(), std::ios::binary);
    if (!in) continue;
    VirtualFile vf;
    vf.path = normalize(fs::relative(it->path(), root, ec).generic_string());
    if (ec) { ec.clear(); continue; }
    vf.data.assign(std::istreambuf_iterator<char>(in),
                   std::istreambuf_iterator<char>());
    image.add(std::move(vf));
  }
}

} // namespace

FirmwareImage load_firmware(const std::string& path,
                            std::uintmax_t max_file_bytes) {
  FirmwareImage image;
  std::error_code ec;
  if (fs::is_directory(path, ec)) {
    load_directory(path, max_file_bytes, image);
  } else if (fs::is_regular_file(path, ec)) {
    read_archive_file(path, max_file_bytes,
                      [&](const std::string& name, std::vector<std::uint8_t> data) {
                        image.add(VirtualFile{normalize(name), std::move(data)});
                      });
  } else {
    throw std::runtime_error("firmware path does not exist: " + path);
  }
  if (image.files().empty())
    throw std::runtime_error("no regular files found in firmware: " + path);
  return image;
}

} // namespace fw
