#include "analyze.hpp"
#include "shell.hpp"

#include <algorithm>
#include <sstream>

namespace bootchain {
namespace {

// BusyBox/sysvinit execution order of inittab actions.
int action_rank(const std::string& action) {
  if (action == "sysinit") return 0;
  if (action == "boot" || action == "bootwait") return 1;
  if (action == "wait") return 2;
  if (action == "once") return 3;
  if (action == "respawn") return 4;
  if (action == "askfirst") return 5;
  return 6; // ctrlaltdel, shutdown, restart, ...
}

std::vector<std::string> split_colons(const std::string& line) {
  std::vector<std::string> f;
  std::string cur;
  for (char c : line) {
    if (c == ':') { f.push_back(cur); cur.clear(); }
    else cur += c;
  }
  f.push_back(cur);
  return f;
}

std::string trim(const std::string& s) {
  size_t b = s.find_first_not_of(" \t\r");
  if (b == std::string::npos) return {};
  return s.substr(b, s.find_last_not_of(" \t\r") - b + 1);
}

Node make_entry(const std::vector<std::string>& f, int line_no,
                NodeStatus status) {
  Node n;
  n.kind = NodeKind::InittabEntry;
  n.status = status;
  n.source = "/etc/inittab";
  n.line = line_no;
  const std::string& id = f[0];
  const std::string& action = f.size() > 2 ? f[2] : "";
  n.command = f.size() > 3 ? trim(f[3]) : "";
  n.label = action + (id.empty() ? "" : " (" + id + ")");
  VarTable no_vars;
  n.program = sh::first_program(n.command, no_vars);
  return n;
}

} // namespace

void parse_inittab(const Rootfs& fs, Chain& chain,
                   std::vector<std::string>& rc_scripts) {
  auto content = fs.read_file("/etc/inittab");
  if (!content) return;

  struct Pending {
    Node node;
    int rank;
    int seq;
  };
  std::vector<Pending> pending;
  std::istringstream in(*content);
  std::string line;
  int line_no = 0, seq = 0;
  while (std::getline(in, line)) {
    ++line_no;
    std::string t = trim(line);
    if (t.empty()) continue;
    if (t.front() == '#') {
      // A commented line that still looks like an inittab entry.
      std::string body = trim(t.substr(1));
      auto f = split_colons(body);
      if (f.size() >= 4 && !f[2].empty()) {
        Node n = make_entry(f, line_no, NodeStatus::Disabled);
        n.note = "commented out in /etc/inittab";
        chain.excluded.push_back(std::move(n));
      }
      continue;
    }
    auto f = split_colons(t);
    if (f.size() < 4) continue;
    Node n = make_entry(f, line_no, NodeStatus::Active);
    pending.push_back({std::move(n), action_rank(f[2]), seq++});
  }

  std::stable_sort(pending.begin(), pending.end(),
                   [](const Pending& a, const Pending& b) {
                     return a.rank < b.rank;
                   });
  for (auto& p : pending) {
    if (!p.node.program.empty() && p.node.program.front() == '/') {
      if (fs.executable_exists(p.node.program)) {
        // Only follow shell scripts under /etc; binaries are leaf programs.
        auto head = fs.read_file(p.node.program);
        if (head && head->rfind("#!", 0) == 0 &&
            p.node.program.rfind("/etc/", 0) == 0)
          rc_scripts.push_back(p.node.program);
      } else {
        p.node.status = NodeStatus::MissingTarget;
        p.node.note = "program not present in image: " + p.node.program;
        chain.excluded.push_back(std::move(p.node));
        continue;
      }
    }
    chain.active.push_back(std::move(p.node));
  }
}

} // namespace bootchain
