#include "compare.hpp"

#include "version.hpp"

#include <algorithm>
#include <fstream>
#include <map>
#include <sstream>
#include <stdexcept>

namespace fw {

namespace {

std::string lower(std::string s) {
  std::transform(s.begin(), s.end(), s.begin(),
                 [](unsigned char c) { return std::tolower(c); });
  return s;
}

const char* status_label(Status s) {
  switch (s) {
    case Status::Upgraded: return "UPGRADED";
    case Status::Downgraded: return "DOWNGRADED";
    case Status::Missing: return "MISSING";
    case Status::Unknown: return "UNKNOWN";
    case Status::Added: return "ADDED";
    case Status::Unchanged: return "UNCHANGED";
  }
  return "?";
}

int status_rank(Status s) {
  switch (s) {
    case Status::Downgraded: return 0;
    case Status::Upgraded: return 1;
    case Status::Missing: return 2;
    case Status::Unknown: return 3;
    case Status::Added: return 4;
    case Status::Unchanged: return 5;
  }
  return 6;
}

} // namespace

std::vector<Component> load_baseline(const std::string& path) {
  std::ifstream in(path);
  if (!in) throw std::runtime_error("cannot open baseline: " + path);
  std::string text((std::istreambuf_iterator<char>(in)),
                   std::istreambuf_iterator<char>());
  Json root = Json::parse(text);
  const Json* list = root.find("components");
  if (!list || !list->is_array())
    throw std::runtime_error("baseline must contain a \"components\" array");
  std::vector<Component> out;
  for (const auto& item : list->as_array()) {
    const Json* name = item.find("name");
    const Json* version = item.find("version");
    if (!name || !name->is_string() || name->as_string().empty())
      throw std::runtime_error("baseline component without a name");
    if (!version || !version->is_string() ||
        !Version::parseable(version->as_string()))
      throw std::runtime_error("baseline component '" + name->as_string() +
                               "' has no usable version");
    Component c;
    c.name = name->as_string();
    c.version = version->as_string();
    c.source = Source::Manifest;
    out.push_back(std::move(c));
  }
  return out;
}

Report compare(const Inventory& inventory,
               const std::vector<Component>& baseline) {
  std::map<std::string, const Component*> base_by_name;
  for (const auto& b : baseline) base_by_name[lower(b.name)] = &b;

  Report report;
  std::map<std::string, bool> seen;
  for (const auto& c : inventory.components()) {
    const std::string key = lower(c.name);
    seen[key] = true;
    auto it = base_by_name.find(key);
    Finding f;
    f.name = c.name;
    f.firmware_version = c.version;
    f.source = c.source;
    f.evidence = c.evidence;
    if (c.version.empty()) {
      // Present, but no reliable version evidence: never guess.
      f.status = Status::Unknown;
      if (it != base_by_name.end()) f.baseline_version = it->second->version;
    } else if (it == base_by_name.end()) {
      f.status = Status::Added;
    } else {
      f.baseline_version = it->second->version;
      int cmp = Version(c.version).compare(Version(it->second->version));
      f.status = cmp > 0   ? Status::Upgraded
                 : cmp < 0 ? Status::Downgraded
                           : Status::Unchanged;
    }
    report.findings.push_back(std::move(f));
  }
  for (const auto& b : baseline) {
    if (seen[lower(b.name)]) continue;
    Finding f;
    f.status = Status::Missing;
    f.name = b.name;
    f.baseline_version = b.version;
    report.findings.push_back(std::move(f));
  }
  std::sort(report.findings.begin(), report.findings.end(),
            [](const Finding& a, const Finding& b) {
              if (status_rank(a.status) != status_rank(b.status))
                return status_rank(a.status) < status_rank(b.status);
              return lower(a.name) < lower(b.name);
            });
  return report;
}

std::vector<const Finding*> Report::with_status(Status s) const {
  std::vector<const Finding*> out;
  for (const auto& f : findings)
    if (f.status == s) out.push_back(&f);
  return out;
}

namespace {

std::string finding_line(const Finding& f) {
  std::ostringstream os;
  os << "  " << f.name;
  if (!f.firmware_version.empty()) os << " " << f.firmware_version;
  if (!f.baseline_version.empty())
    os << " (baseline " << f.baseline_version << ")";
  if (!f.evidence.empty())
    os << "  [" << source_name(f.source) << ": " << f.evidence << "]";
  return os.str();
}

} // namespace

std::string Report::to_text() const {
  std::ostringstream os;
  os << "Firmware component comparison report\n";
  os << "====================================\n";
  const Status order[] = {Status::Downgraded, Status::Upgraded,
                          Status::Missing,   Status::Unknown,
                          Status::Added,     Status::Unchanged};
  for (Status s : order) {
    auto items = with_status(s);
    os << "\n" << status_label(s) << " (" << items.size() << ")\n";
    for (const Finding* f : items) os << finding_line(*f) << "\n";
  }
  return os.str();
}

Json Report::to_json() const {
  Json::Object root;
  const Status order[] = {Status::Downgraded, Status::Upgraded,
                          Status::Missing,   Status::Unknown,
                          Status::Added,     Status::Unchanged};
  for (Status s : order) {
    Json::Array arr;
    for (const Finding* f : with_status(s)) {
      Json::Object o;
      o["name"] = Json::string(f->name);
      if (!f->firmware_version.empty())
        o["firmware_version"] = Json::string(f->firmware_version);
      if (!f->baseline_version.empty())
        o["baseline_version"] = Json::string(f->baseline_version);
      o["source"] = Json::string(source_name(f->source));
      if (!f->evidence.empty()) o["evidence"] = Json::string(f->evidence);
      arr.push_back(Json::object(std::move(o)));
    }
    std::string key = status_label(s);
    std::transform(key.begin(), key.end(), key.begin(),
                   [](unsigned char c) { return std::tolower(c); });
    root[key] = Json::array(std::move(arr));
  }
  return Json::object(std::move(root));
}

} // namespace fw
