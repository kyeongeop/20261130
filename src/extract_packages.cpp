#include "extract_packages.hpp"

#include "archive_reader.hpp"
#include "version.hpp"

#include <sstream>

namespace fw {

namespace {

std::string field_value(const std::string& line, std::size_t prefix_len) {
  auto b = line.find_first_not_of(" \t", prefix_len);
  return b == std::string::npos ? "" : line.substr(b);
}

// Parses deb822-style stanzas (opkg status, dpkg status, ipk control).
void parse_deb822(const std::string& text, const std::string& evidence,
                  Source source, Inventory& out) {
  std::istringstream in(text);
  std::string line, name, version;
  auto flush = [&]() {
    if (!name.empty()) {
      Component c;
      c.name = name;
      c.source = source;
      c.evidence = evidence;
      if (Version::parseable(version)) c.version = version;
      out.add(std::move(c));
    }
    name.clear();
    version.clear();
  };
  while (std::getline(in, line)) {
    if (!line.empty() && line.back() == '\r') line.pop_back();
    if (line.empty()) { flush(); continue; }
    if (line.starts_with("Package:"))
      name = field_value(line, 8);
    else if (line.starts_with("Version:"))
      version = field_value(line, 8);
  }
  flush();
}

// Parses Alpine's lib/apk/db/installed format.
void parse_apk_db(const std::string& text, const std::string& evidence,
                  Inventory& out) {
  std::istringstream in(text);
  std::string line, name, version;
  auto flush = [&]() {
    if (!name.empty()) {
      Component c;
      c.name = name;
      c.source = Source::PackageDb;
      c.evidence = evidence;
      if (Version::parseable(version)) c.version = version;
      out.add(std::move(c));
    }
    name.clear();
    version.clear();
  };
  while (std::getline(in, line)) {
    if (!line.empty() && line.back() == '\r') line.pop_back();
    if (line.empty()) { flush(); continue; }
    if (line.starts_with("P:")) name = line.substr(2);
    else if (line.starts_with("V:")) version = line.substr(2);
  }
  flush();
}

bool is_status_db(const std::string& path) {
  return path == "var/lib/opkg/status" || path == "usr/lib/opkg/status" ||
         path == "var/lib/dpkg/status";
}

bool ends_with(const std::string& s, const std::string& suffix) {
  return s.size() >= suffix.size() &&
         s.compare(s.size() - suffix.size(), suffix.size(), suffix) == 0;
}

// Reads the control file out of an .ipk/.deb stored inside the image.
void parse_package_file(const VirtualFile& vf, Inventory& out) {
  auto handle_control = [&](const std::string& inner_path,
                            const std::vector<std::uint8_t>& data) {
    auto base = inner_path.substr(inner_path.find_last_of('/') + 1);
    if (base != "control") return;
    parse_deb822(std::string(data.begin(), data.end()),
                 vf.path + "!" + inner_path, Source::PackageFile, out);
  };
  try {
    if (ends_with(vf.path, ".ipk") || ends_with(vf.path, ".opk")) {
      // ipk is a tar (optionally gzipped) containing control.tar*.
      read_archive_memory(vf.data.data(), vf.data.size(), 0,
          [&](const std::string& p, std::vector<std::uint8_t> d) {
            auto base = p.substr(p.find_last_of('/') + 1);
            if (base.starts_with("control.tar"))
              read_archive_memory(d.data(), d.size(), 0,
                  [&](const std::string& ip, std::vector<std::uint8_t> id) {
                    handle_control(ip, id);
                  });
          });
    } else if (ends_with(vf.path, ".deb")) {
      // deb is an ar archive containing control.tar*.
      read_archive_memory(vf.data.data(), vf.data.size(), 0,
          [&](const std::string& p, std::vector<std::uint8_t> d) {
            if (p.starts_with("control.tar"))
              read_archive_memory(d.data(), d.size(), 0,
                  [&](const std::string& ip, std::vector<std::uint8_t> id) {
                    handle_control(ip, id);
                  });
          });
    }
  } catch (const std::exception&) {
    // A package file that cannot be decoded yields no evidence.
  }
}

} // namespace

void extract_packages(const FirmwareImage& image, Inventory& out) {
  for (const auto& vf : image.files()) {
    std::string text;
    if (is_status_db(vf.path)) {
      text.assign(vf.data.begin(), vf.data.end());
      parse_deb822(text, vf.path, Source::PackageDb, out);
    } else if (vf.path == "lib/apk/db/installed") {
      text.assign(vf.data.begin(), vf.data.end());
      parse_apk_db(text, vf.path, out);
    } else if (ends_with(vf.path, ".ipk") || ends_with(vf.path, ".opk") ||
               ends_with(vf.path, ".deb")) {
      parse_package_file(vf, out);
    }
  }
}

} // namespace fw
