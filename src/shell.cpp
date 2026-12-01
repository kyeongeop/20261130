#include "shell.hpp"

#include <cctype>

namespace bootchain::sh {

static std::string trim(const std::string& s) {
  size_t b = s.find_first_not_of(" \t\r");
  if (b == std::string::npos) return {};
  size_t e = s.find_last_not_of(" \t\r");
  return s.substr(b, e - b + 1);
}

bool strip_comment(const std::string& line, std::string& code) {
  bool sq = false, dq = false, esc = false;
  size_t cut = line.size();
  for (size_t i = 0; i < line.size(); ++i) {
    char c = line[i];
    if (esc) { esc = false; continue; }
    if (c == '\\' && !sq) { esc = true; continue; }
    if (c == '\'' && !dq) sq = !sq;
    else if (c == '"' && !sq) dq = !dq;
    else if (c == '#' && !sq && !dq &&
             (i == 0 || line[i - 1] == ' ' || line[i - 1] == '\t' ||
              line[i - 1] == ';')) {
      cut = i;
      break;
    }
  }
  code = trim(line.substr(0, cut));
  return !code.empty();
}

std::vector<std::string> tokenize(const std::string& code, const VarTable& vars) {
  std::vector<std::string> out;
  std::string cur;
  bool sq = false, dq = false, esc = false, any = false;
  auto expand_var = [&](const std::string& name) {
    auto it = vars.find(name);
    if (it != vars.end()) cur += it->second;
  };
  for (size_t i = 0; i < code.size(); ++i) {
    char c = code[i];
    if (esc) { cur += c; esc = false; any = true; continue; }
    if (c == '\\' && !sq) { esc = true; continue; }
    if (c == '\'' && !dq) { sq = !sq; any = true; continue; }
    if (c == '"' && !sq) { dq = !dq; any = true; continue; }
    if (c == '$' && !sq) {
      if (i + 1 < code.size() && code[i + 1] == '{') {
        size_t close = code.find('}', i + 2);
        if (close != std::string::npos) {
          std::string name = code.substr(i + 2, close - (i + 2));
          // ${VAR:-default} style: keep it simple, take part before :-
          auto dash = name.find(":-");
          if (dash != std::string::npos) {
            std::string base = name.substr(0, dash);
            auto it = vars.find(base);
            cur += it != vars.end() ? it->second : name.substr(dash + 2);
          } else {
            expand_var(name);
          }
          i = close;
          any = true;
          continue;
        }
      }
      size_t j = i + 1;
      std::string name;
      while (j < code.size() &&
             (std::isalnum((unsigned char)code[j]) || code[j] == '_'))
        name += code[j++];
      if (!name.empty()) { expand_var(name); i = j - 1; any = true; continue; }
    }
    if ((c == ' ' || c == '\t') && !sq && !dq) {
      if (any || !cur.empty()) { out.push_back(cur); cur.clear(); any = false; }
      continue;
    }
    if ((c == ';' || c == '|' || c == '&') && !sq && !dq) {
      if (any || !cur.empty()) { out.push_back(cur); cur.clear(); any = false; }
      // "&&" and "||" act as command separators too; skip the pair.
      if (i + 1 < code.size() && code[i + 1] == c) ++i;
      out.push_back(std::string(1, c));
      continue;
    }
    cur += c;
    any = true;
  }
  if (any || !cur.empty()) out.push_back(cur);
  return out;
}

std::optional<std::pair<std::string, std::string>>
parse_assignment(const std::string& code_in) {
  std::string code = trim(code_in);
  if (code.rfind("export ", 0) == 0) code = trim(code.substr(7));
  size_t eq = code.find('=');
  if (eq == std::string::npos || eq == 0) return std::nullopt;
  std::string name = code.substr(0, eq);
  for (char c : name)
    if (!std::isalnum((unsigned char)c) && c != '_') return std::nullopt;
  if (std::isdigit((unsigned char)name[0])) return std::nullopt;
  std::string val = code.substr(eq + 1);
  if (val.find(' ') != std::string::npos && val.front() != '"' &&
      val.front() != '\'')
    return std::nullopt; // "A=1 cmd" prefix form: not a plain assignment
  if (val.size() >= 2 &&
      ((val.front() == '"' && val.back() == '"') ||
       (val.front() == '\'' && val.back() == '\'')))
    val = val.substr(1, val.size() - 2);
  return std::make_pair(name, val);
}

std::optional<std::string> extract_guard(const std::string& code_in) {
  std::string code = trim(code_in);
  // if [ expr ]; then ...
  if (code.rfind("if ", 0) == 0) {
    size_t then_pos = code.find("; then");
    std::string cond = trim(code.substr(3, then_pos == std::string::npos
                                                ? std::string::npos
                                                : then_pos - 3));
    if (cond.size() >= 2 && cond.front() == '[' && cond.back() == ']')
      return trim(cond.substr(1, cond.size() - 2));
    if (!cond.empty()) return cond;
    return std::nullopt;
  }
  // [ expr ] && cmd   /   test expr && cmd
  if (code.front() == '[') {
    size_t close = code.find(']');
    if (close != std::string::npos) {
      std::string rest = trim(code.substr(close + 1));
      if (rest.rfind("&&", 0) == 0)
        return trim(code.substr(1, close - 1));
    }
    return std::nullopt;
  }
  if (code.rfind("test ", 0) == 0) {
    // find "&&" outside quotes
    bool sq = false, dq = false;
    for (size_t i = 5; i + 1 < code.size(); ++i) {
      char c = code[i];
      if (c == '\'' && !dq) sq = !sq;
      else if (c == '"' && !sq) dq = !dq;
      else if (!sq && !dq && c == '&' && code[i + 1] == '&')
        return trim(code.substr(5, i - 5));
    }
  }
  return std::nullopt;
}

std::optional<bool> evaluate_test(const std::string& expr, const VarTable& vars,
                                  const Rootfs& fs) {
  auto toks = tokenize(expr, vars);
  // Strip separators that may leak in.
  std::vector<std::string> t;
  for (auto& x : toks)
    if (x != ";" && x != "&" && x != "|") t.push_back(x);
  if (t.empty()) return std::nullopt;

  // Handle a single leading '!'.
  bool negate = false;
  size_t i = 0;
  while (i < t.size() && t[i] == "!") { negate = !negate; ++i; }
  if (i >= t.size()) return std::nullopt;

  // Split on -a / -o (only single-level supported).
  size_t sep = t.size();
  std::string sep_op;
  for (size_t j = i; j < t.size(); ++j)
    if (t[j] == "-a" || t[j] == "-o") { sep = j; sep_op = t[j]; break; }

  auto eval_atom = [&](size_t b, size_t e) -> std::optional<bool> {
    size_t n = e - b;
    if (n == 1) return !t[b].empty(); // [ x ]
    if (n == 2) {
      const std::string& op = t[b];
      const std::string& a = t[b + 1];
      if (op == "-z") return a.empty();
      if (op == "-n") return !a.empty();
      if (op == "-e" || op == "-f") return fs.is_file(a) || fs.is_dir(a);
      if (op == "-d") return fs.is_dir(a);
      if (op == "-x") return fs.executable_exists(a);
      if (op == "-s") {
        auto data = fs.read_file(a);
        return data && !data->empty();
      }
      return std::nullopt;
    }
    if (n == 3) {
      const std::string& op = t[b + 1];
      if (op == "=" || op == "==") return t[b] == t[b + 2];
      if (op == "!=") return t[b] != t[b + 2];
      return std::nullopt;
    }
    return std::nullopt;
  };

  std::optional<bool> result;
  if (sep == t.size()) {
    result = eval_atom(i, t.size());
  } else {
    auto lhs = eval_atom(i, sep);
    auto rhs = eval_atom(sep + 1, t.size());
    if (lhs && rhs)
      result = sep_op == "-a" ? (*lhs && *rhs) : (*lhs || *rhs);
  }
  if (result && negate) *result = !*result;
  return result;
}

std::string first_program(const std::string& code, const VarTable& vars) {
  auto toks = tokenize(code, vars);
  for (size_t i = 0; i < toks.size(); ++i) {
    const std::string& t = toks[i];
    if (t == ";" || t == "&" || t == "|") break;
    if (t == "exec" || t == "nice" || t == "env" || t == "nohup") continue;
    if (t == "start-stop-daemon") {
      // look for -x / --exec / --startas argument
      for (size_t j = i + 1; j < toks.size(); ++j) {
        if ((toks[j] == "-x" || toks[j] == "--exec" || toks[j] == "--startas") &&
            j + 1 < toks.size())
          return toks[j + 1];
        if (toks[j].rfind("--exec=", 0) == 0) return toks[j].substr(7);
      }
      return t;
    }
    return t;
  }
  return {};
}

} // namespace bootchain::sh
