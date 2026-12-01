#include "analyze.hpp"
#include "shell.hpp"

#include <algorithm>
#include <cctype>
#include <sstream>

namespace bootchain {
namespace {

std::string trim(const std::string& s) {
  size_t b = s.find_first_not_of(" \t\r");
  if (b == std::string::npos) return {};
  return s.substr(b, s.find_last_not_of(" \t\r") - b + 1);
}

// S##name / K##name link-name decomposition.
bool split_link_name(const std::string& name, char& mode, int& num,
                     std::string& service) {
  if (name.size() < 4 || (name[0] != 'S' && name[0] != 'K')) return false;
  if (!std::isdigit((unsigned char)name[1]) ||
      !std::isdigit((unsigned char)name[2]))
    return false;
  mode = name[0];
  num = (name[1] - '0') * 10 + (name[2] - '0');
  service = name.substr(3);
  return !service.empty();
}

// ENABLE_<SERVICE> style knob name for a service.
std::string service_enable_key(const std::string& service) {
  std::string key = "ENABLE_";
  for (char c : service)
    key += std::isalnum((unsigned char)c) ? (char)std::toupper((unsigned char)c)
                                          : '_';
  return key;
}

// Value of the ENABLE_<SERVICE> knob from the config files, if present.
std::optional<bool> service_enabled(const VarTable& vars,
                                    const std::string& service) {
  auto it = vars.find(service_enable_key(service));
  if (it == vars.end()) return std::nullopt;
  std::string v = it->second;
  std::transform(v.begin(), v.end(), v.begin(),
                 [](unsigned char c) { return (char)std::tolower(c); });
  if (v == "no" || v == "0" || v == "false" || v == "disabled") return false;
  if (v == "yes" || v == "1" || v == "true" || v == "enabled") return true;
  return std::nullopt;
}

// Resolve the final daemon program launched by a service script.
std::string find_final_program(const Rootfs& fs, const std::string& script,
                               VarTable& vars) {
  auto content = fs.read_file(script);
  if (!content) return {};
  std::istringstream in(*content);
  std::string line, code;
  std::string candidate;
  bool in_start_block = false;
  while (std::getline(in, line)) {
    if (!sh::strip_comment(line, code)) continue;
    std::string t = trim(code);
    if (t.rfind("start)", 0) == 0) { in_start_block = true; continue; }
    if (t == "stop)" || t == "restart)" || t == "*)") {
      in_start_block = false;
      continue;
    }
    std::string prog = sh::first_program(t, vars);
    if (prog.empty() || prog.front() != '/') continue;
    if (prog == script) continue;
    if (!fs.executable_exists(prog)) continue;
    if (t.rfind("exec ", 0) == 0 || t.find("start-stop-daemon") != std::string::npos)
      return prog; // strong signal
    if (in_start_block) return prog;
    if (candidate.empty()) candidate = prog;
  }
  return candidate;
}

void add_service_node(ScanContext& ctx, const std::string& script_path,
                      const std::string& service, const std::string& source,
                      int line, int num) {
  Node n;
  n.kind = NodeKind::Service;
  n.source = source;
  n.line = line;
  n.label = service;
  n.command = script_path + " start";
  n.order = num;

  if (!ctx.fs.executable_exists(script_path)) {
    n.status = NodeStatus::MissingTarget;
    n.note = "script not present in image: " + script_path;
    ctx.chain.excluded.push_back(std::move(n));
    return;
  }
  if (auto en = service_enabled(ctx.vars, service); en && !*en) {
    n.status = NodeStatus::ConditionUnmet;
    n.condition = service_enable_key(service) + " = yes";
    n.note = "disabled by configuration (" + service_enable_key(service) + ")";
    ctx.chain.excluded.push_back(std::move(n));
    return;
  }
  n.status = NodeStatus::Active;
  n.program = find_final_program(ctx.fs, script_path, ctx.vars);
  if (n.program.empty()) {
    n.program = script_path;
    n.note = "no daemon exec found; script itself is the program";
  }
  ctx.chain.active.push_back(std::move(n));
}

// Expand a directory of S##/K## links in numeric order.
void scan_link_dir(ScanContext& ctx, const std::string& dir) {
  if (!ctx.scanned_dirs.insert(dir).second) return;
  if (!ctx.fs.is_dir(dir)) return;
  struct Link {
    int num;
    char mode;
    std::string name, service;
  };
  std::vector<Link> links;
  for (const auto& name : ctx.fs.list_dir(dir)) {
    Link l;
    l.name = name;
    if (split_link_name(name, l.mode, l.num, l.service)) links.push_back(l);
  }
  std::sort(links.begin(), links.end(), [](const Link& a, const Link& b) {
    return a.num != b.num ? a.num < b.num : a.name < b.name;
  });
  for (const auto& l : links) {
    if (l.mode != 'S') continue; // K## links run at shutdown, not boot
    std::string link_path = dir + "/" + l.name;
    std::string target = link_path;
    if (ctx.fs.type(link_path) == EntryType::Symlink) {
      auto t = ctx.fs.read_link(link_path);
      if (t) {
        if (!t->empty() && t->front() == '/')
          target = *t;
        else
          target = dir + "/" + *t;
      }
    }
    // Normalize ".." components.
    {
      std::vector<std::string> parts;
      std::istringstream ss(target);
      std::string seg;
      while (std::getline(ss, seg, '/')) {
        if (seg.empty() || seg == ".") continue;
        if (seg == "..") { if (!parts.empty()) parts.pop_back(); }
        else parts.push_back(seg);
      }
      target.clear();
      for (auto& p : parts) target += '/' + p;
    }
    add_service_node(ctx, target, l.service, link_path, 0, l.num);
  }
}

} // namespace

void scan_runlevel_dirs(ScanContext& ctx, int runlevel) {
  std::string n = std::to_string(runlevel);
  for (const std::string& dir :
       {"/etc/rc" + n + ".d", "/etc/rc.d/rc" + n + ".d",
        "/etc/init.d/rc" + n + ".d"})
    scan_link_dir(ctx, dir);
}

namespace {

// Does a commented-out line look like a disabled command (vs. prose)?
bool looks_like_command(const std::string& body) {
  if (body.empty()) return false;
  if (sh::parse_assignment(body)) return true;
  return body.front() == '/' || body.rfind("./", 0) == 0 ||
         body.find("/etc/init.d/") != std::string::npos ||
         body.find("/etc/rc") != std::string::npos;
}

// Detect "for i in /etc/rcS.d/S??* ..." style loops and return the link dir.
std::optional<std::string> detect_link_dir_loop(const std::string& code,
                                                const Rootfs& fs) {
  VarTable empty;
  auto toks = sh::tokenize(code, empty);
  for (const auto& tok : toks) {
    if (tok.find("S?") == std::string::npos && tok.find("S*") == std::string::npos)
      continue;
    auto slash = tok.find_last_of('/');
    if (slash == std::string::npos) continue;
    std::string dir = tok.substr(0, slash);
    if (!dir.empty() && dir.front() == '/' && fs.is_dir(dir)) return dir;
  }
  return std::nullopt;
}

} // namespace

void scan_rc_script(ScanContext& ctx, const std::string& path) {
  if (!ctx.scanned_scripts.insert(path).second) return;
  auto content = ctx.fs.read_file(path);
  if (!content) {
    Node n;
    n.kind = NodeKind::RcCommand;
    n.status = NodeStatus::MissingTarget;
    n.source = path;
    n.label = path;
    n.note = "referenced script not present in image";
    ctx.chain.excluded.push_back(std::move(n));
    return;
  }

  struct Guard {
    std::string text;
    std::optional<bool> ok;
    bool negated = false;
  };
  std::vector<Guard> guards;

  std::istringstream in(*content);
  std::string line, code;
  int line_no = 0;
  int loop_depth = 0; // body of a for/while loop: handled, not literal commands
  while (std::getline(in, line)) {
    ++line_no;
    std::string raw = trim(line);
    if (raw.empty()) continue;

    // Commented-out lines that look like disabled commands or assignments.
    if (raw.front() == '#') {
      std::string body = trim(raw.substr(1));
      if (looks_like_command(body)) {
        Node n;
        n.kind = NodeKind::RcCommand;
        n.status = NodeStatus::Disabled;
        n.source = path;
        n.line = line_no;
        n.command = body;
        VarTable empty;
        n.program = sh::first_program(body, empty);
        n.label = n.program.empty() ? body : n.program;
        n.note = "commented out in " + path;
        ctx.chain.excluded.push_back(std::move(n));
      }
      continue;
    }
    if (!sh::strip_comment(raw, code)) continue;
    std::string t = trim(code);
    std::optional<std::string> oneshot_guard; // guard of a 1-line if..fi

    // Skip loop bodies; loop headers are handled below (link-dir expansion).
    if (loop_depth > 0) {
      if (t.rfind("for ", 0) == 0 || t.rfind("while ", 0) == 0) ++loop_depth;
      if (t == "done" || t == "done;" || t.rfind("done ", 0) == 0) --loop_depth;
      continue;
    }
    if (t == "do" || t == "do;" || t == "done" || t == "done;") continue;

    // Block-structured condition tracking.
    if (t.rfind("if ", 0) == 0) {
      auto g = sh::extract_guard(t);
      if (t.find("; then") != std::string::npos &&
          t.find("; fi") != std::string::npos) {
        // Single-line "if cond; then cmd; fi": evaluate the guard now and
        // fall through with the inner command only.
        if (g) oneshot_guard = g;
        size_t b = t.find("; then") + 6;
        size_t e = t.rfind("; fi");
        t = trim(t.substr(b, e - b));
        if (t.empty()) continue;
      } else {
        Guard grd;
        grd.text = g.value_or(t);
        if (g) grd.ok = sh::evaluate_test(*g, ctx.vars, ctx.fs);
        guards.push_back(std::move(grd));
        continue;
      }
    } else if (t == "fi" || t.rfind("fi ", 0) == 0 || t == "fi;") {
      if (!guards.empty()) guards.pop_back();
      continue;
    } else if (t == "else" || t == "else;") {
      if (!guards.empty()) {
        auto& g = guards.back();
        if (g.ok) g.ok = !*g.ok;
        g.text = "not (" + g.text + ")";
      }
      continue;
    } else if (t.rfind("elif ", 0) == 0) {
      if (!guards.empty()) guards.pop_back();
      auto g = sh::extract_guard("if " + t.substr(5));
      Guard grd;
      grd.text = g.value_or(t);
      if (g) grd.ok = sh::evaluate_test(*g, ctx.vars, ctx.fs);
      guards.push_back(std::move(grd));
      continue;
    }

    // Variable assignments feed later conditions.
    if (auto kv = sh::parse_assignment(t)) {
      ctx.vars[kv->first] = kv->second;
      continue;
    }

    // ". /etc/default/foo" / "source ..." pulls in config variables.
    {
      VarTable empty;
      auto toks = sh::tokenize(t, ctx.vars);
      if (!toks.empty() && (toks[0] == "." || toks[0] == "source") &&
          toks.size() > 1 && !toks[1].empty() && toks[1].front() == '/') {
        if (auto cfg = ctx.fs.read_file(toks[1])) {
          std::istringstream cs(*cfg);
          std::string cl;
          while (std::getline(cs, cl)) {
            std::string ct = trim(cl);
            if (ct.empty() || ct.front() == '#') continue;
            if (auto kv = sh::parse_assignment(ct)) ctx.vars[kv->first] = kv->second;
          }
        }
        continue;
      }
    }

    // "for i in /etc/rcS.d/S??*; do $i start; done" expands the link dir.
    if (t.rfind("for ", 0) == 0 || t.rfind("while ", 0) == 0) {
      if (auto dir = detect_link_dir_loop(t, ctx.fs)) scan_link_dir(ctx, *dir);
      // Multi-line loop: skip the body up to the matching "done".
      if (t.find("done") == std::string::npos) ++loop_depth;
      continue;
    }

    // Inline "[ cond ] && cmd": split guard from command.
    std::optional<std::string> inline_guard;
    std::string cmd = t;
    if (oneshot_guard) inline_guard = oneshot_guard;
    if (auto g = sh::extract_guard(t)) {
      inline_guard = g;
      size_t amp = t.find("&&");
      if (amp != std::string::npos) cmd = trim(t.substr(amp + 2));
    }

    // Aggregate condition state.
    std::string cond_text;
    bool unmet = false, unknown = false;
    auto absorb = [&](const std::string& text, std::optional<bool> ok) {
      if (!cond_text.empty()) cond_text += " && ";
      cond_text += text;
      if (ok) {
        if (!*ok) unmet = true;
      } else {
        unknown = true;
      }
    };
    for (const auto& g : guards) absorb(g.text, g.ok);
    if (inline_guard)
      absorb(*inline_guard, sh::evaluate_test(*inline_guard, ctx.vars, ctx.fs));

    Node n;
    n.kind = NodeKind::RcCommand;
    n.source = path;
    n.line = line_no;
    n.command = cmd;
    n.condition = cond_text;
    n.program = sh::first_program(cmd, ctx.vars);
    n.label = n.program.empty() ? cmd : n.program;
    n.order = ctx.order++;

    // A direct invocation of an init.d service script becomes a Service node.
    if (!n.program.empty() && n.program.front() == '/') {
      std::string invoked = n.program;
      std::string base = n.program.substr(n.program.find_last_of('/') + 1);
      char mode;
      int num;
      std::string service;
      if (split_link_name(base, mode, num, service) &&
          n.program.find("/etc/") == 0) {
        n.kind = NodeKind::Service;
        n.label = service;
        if (unmet) {
          n.status = NodeStatus::ConditionUnmet;
          n.note = "guard condition not satisfied";
          ctx.chain.excluded.push_back(std::move(n));
          continue;
        }
        n.status = NodeStatus::Active;
        n.program = find_final_program(ctx.fs, invoked, ctx.vars);
        if (n.program.empty()) n.program = invoked;
        ctx.chain.active.push_back(std::move(n));
        continue;
      }
    }

    if (unmet) {
      n.status = NodeStatus::ConditionUnmet;
      n.note = "guard condition not satisfied";
      ctx.chain.excluded.push_back(std::move(n));
      continue;
    }
    if (!n.program.empty() && n.program.front() == '/' &&
        !ctx.fs.executable_exists(n.program)) {
      n.status = NodeStatus::MissingTarget;
      n.note = "program not present in image: " + n.program;
      ctx.chain.excluded.push_back(std::move(n));
      continue;
    }
    n.status = NodeStatus::Active;
    if (unknown && !cond_text.empty())
      n.note = "condition not statically evaluable: " + cond_text;
    ctx.chain.active.push_back(std::move(n));
  }
}

} // namespace bootchain
