#include "component.hpp"

#include <algorithm>

namespace fw {

const char* source_name(Source s) {
  switch (s) {
    case Source::Manifest: return "manifest";
    case Source::PackageDb: return "package-db";
    case Source::PackageFile: return "package-file";
    case Source::BinarySignature: return "binary-signature";
    case Source::FileName: return "file-name";
  }
  return "unknown";
}

namespace {

std::string lower(std::string s) {
  std::transform(s.begin(), s.end(), s.begin(),
                 [](unsigned char c) { return std::tolower(c); });
  return s;
}

} // namespace

void Inventory::add(Component c) {
  const std::string key = lower(c.name);
  for (auto& existing : items_) {
    if (lower(existing.name) != key) continue;
    // Same component: keep the identification from the more trusted
    // source; on a tie prefer an entry that actually has a version.
    bool replace =
        static_cast<int>(c.source) < static_cast<int>(existing.source) ||
        (c.source == existing.source && existing.version.empty() &&
         !c.version.empty());
    if (replace) existing = std::move(c);
    return;
  }
  items_.push_back(std::move(c));
}

} // namespace fw
