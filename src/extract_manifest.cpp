#include "extract_manifest.hpp"

#include "json.hpp"
#include "version.hpp"

#include <sstream>

namespace fw {

namespace {

bool is_json_manifest(const std::string& path) {
  auto base = path.substr(path.find_last_of('/') + 1);
  return base == "manifest.json" || base == "fw-manifest.json" ||
         base.ends_with(".manifest.json");
}

bool is_line_manifest(const std::string& path) {
  auto base = path.substr(path.find_last_of('/') + 1);
  return base == "MANIFEST" || base.ends_with(".manifest");
}

void parse_json_manifest(const VirtualFile& vf, Inventory& out) {
  Json root;
  try {
    root = Json::parse(std::string(vf.data.begin(), vf.data.end()));
  } catch (const std::exception&) {
    return; // malformed manifest: not usable as evidence
  }
  const Json* list = root.find("components");
  if (!list || !list->is_array()) return;
  for (const auto& item : list->as_array()) {
    const Json* name = item.find("name");
    if (!name || !name->is_string() || name->as_string().empty()) continue;
    Component c;
    c.name = name->as_string();
    c.source = Source::Manifest;
    c.evidence = vf.path;
    if (const Json* v = item.find("version")) {
      if (v->is_string() && Version::parseable(v->as_string()))
        c.version = v->as_string();
      else if (v->is_number())
        c.version = std::to_string(v->as_number());
    }
    out.add(std::move(c));
  }
}

void parse_line_manifest(const VirtualFile& vf, Inventory& out) {
  std::istringstream in(std::string(vf.data.begin(), vf.data.end()));
  std::string line;
  while (std::getline(in, line)) {
    auto hash = line.find('#');
    if (hash != std::string::npos) line.erase(hash);
    std::string name, version;
    auto eq = line.find('=');
    if (eq != std::string::npos) {
      name = line.substr(0, eq);
      version = line.substr(eq + 1);
    } else {
      std::istringstream ls(line);
      ls >> name >> version;
    }
    auto trim = [](std::string& s) {
      auto b = s.find_first_not_of(" \t\r");
      auto e = s.find_last_not_of(" \t\r");
      s = b == std::string::npos ? "" : s.substr(b, e - b + 1);
    };
    trim(name);
    trim(version);
    if (name.empty()) continue;
    Component c;
    c.name = name;
    c.source = Source::Manifest;
    c.evidence = vf.path;
    if (Version::parseable(version)) c.version = version;
    out.add(std::move(c));
  }
}

} // namespace

void extract_manifests(const FirmwareImage& image, Inventory& out) {
  for (const auto& vf : image.files()) {
    if (is_json_manifest(vf.path)) parse_json_manifest(vf, out);
    else if (is_line_manifest(vf.path)) parse_line_manifest(vf, out);
  }
}

} // namespace fw
