#include "analyze.hpp"
#include "shell.hpp"

#include <algorithm>
#include <sstream>

namespace bootchain {
namespace {

std::string trim(const std::string& s) {
  size_t b = s.find_first_not_of(" \t\r");
  if (b == std::string::npos) return {};
  return s.substr(b, s.find_last_not_of(" \t\r") - b + 1);
}

void parse_one(const Rootfs& fs, const std::string& path, Chain& chain,
               VarTable& vars) {
  auto content = fs.read_file(path);
  if (!content) return;
  std::istringstream in(*content);
  std::string line;
  int line_no = 0;
  while (std::getline(in, line)) {
    ++line_no;
    std::string t = trim(line);
    if (t.empty()) continue;
    bool commented = t.front() == '#';
    std::string body = commented ? trim(t.substr(1)) : t;
    auto kv = sh::parse_assignment(body);
    if (!kv) continue;
    Node n;
    n.kind = NodeKind::Config;
    n.source = path;
    n.line = line_no;
    n.label = kv->first;
    n.command = kv->first + "=" + kv->second;
    if (commented) {
      n.status = NodeStatus::Disabled;
      n.note = "commented out; setting not applied";
      chain.excluded.push_back(std::move(n));
    } else {
      n.status = NodeStatus::Active;
      vars[kv->first] = kv->second;
      chain.active.push_back(std::move(n));
    }
  }
}

} // namespace

void parse_config_files(ScanContext& ctx) {
  const Rootfs& fs = ctx.fs;
  if (fs.is_file("/etc/bootchain.conf"))
    parse_one(fs, "/etc/bootchain.conf", ctx.chain, ctx.vars);
  for (const char* dir : {"/etc/bootchain.d", "/etc/default", "/etc/sysconfig"}) {
    if (!fs.is_dir(dir)) continue;
    auto names = fs.list_dir(dir);
    std::sort(names.begin(), names.end());
    for (const auto& name : names) {
      std::string path = std::string(dir) + "/" + name;
      if (fs.is_file(path)) parse_one(fs, path, ctx.chain, ctx.vars);
    }
  }
}

} // namespace bootchain
