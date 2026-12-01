#include "render.hpp"

#include <algorithm>
#include <ostream>

namespace bootchain {

const char* to_string(NodeKind k) {
  switch (k) {
  case NodeKind::InittabEntry: return "inittab";
  case NodeKind::RcCommand: return "rc-command";
  case NodeKind::Service: return "service";
  case NodeKind::Config: return "config";
  }
  return "?";
}

const char* to_string(NodeStatus s) {
  switch (s) {
  case NodeStatus::Active: return "active";
  case NodeStatus::Disabled: return "disabled(commented)";
  case NodeStatus::ConditionUnmet: return "condition-unmet";
  case NodeStatus::MissingTarget: return "missing-target";
  }
  return "?";
}

namespace {

std::string where(const Node& n) {
  if (n.source.empty()) return {};
  return n.line > 0 ? n.source + ":" + std::to_string(n.line) : n.source;
}

void render_text(const Chain& chain, std::ostream& out) {
  out << "== Boot chain (active, in execution order) ==\n";
  int i = 0;
  for (const auto& n : chain.active) {
    out << "[" << ++i << "] " << to_string(n.kind) << "  " << n.label << "\n";
    out << "    source : " << where(n) << "\n";
    if (!n.command.empty() && n.command != n.label)
      out << "    command: " << n.command << "\n";
    if (!n.program.empty() && n.program != n.command)
      out << "    program: " << n.program << "\n";
    if (!n.condition.empty())
      out << "    cond   : " << n.condition << "\n";
    if (!n.note.empty()) out << "    note   : " << n.note << "\n";
  }
  out << "\n== Excluded nodes (not executed at boot) ==\n";
  if (chain.excluded.empty()) {
    out << "(none)\n";
    return;
  }
  for (const auto& n : chain.excluded) {
    out << "- [" << to_string(n.status) << "] " << to_string(n.kind) << "  "
        << n.label << "\n";
    out << "    source : " << where(n) << "\n";
    if (!n.command.empty() && n.command != n.label)
      out << "    command: " << n.command << "\n";
    if (!n.condition.empty())
      out << "    cond   : " << n.condition << "\n";
    if (!n.note.empty()) out << "    note   : " << n.note << "\n";
  }
}

std::string dot_escape(const std::string& s) {
  std::string o;
  for (char c : s) {
    if (c == '"' || c == '\\') o += '\\';
    o += c;
  }
  return o;
}

const char* status_color(NodeStatus s) {
  switch (s) {
  case NodeStatus::Active: return "palegreen";
  case NodeStatus::Disabled: return "lightgray";
  case NodeStatus::ConditionUnmet: return "gold";
  case NodeStatus::MissingTarget: return "salmon";
  }
  return "white";
}

void render_dot(const Chain& chain, std::ostream& out) {
  out << "digraph bootchain {\n  rankdir=TB;\n"
         "  node [shape=box, style=filled, fontname=monospace];\n";
  int idx = 0;
  int prev = -1;
  for (const auto& n : chain.active) {
    out << "  n" << idx << " [label=\"" << dot_escape(n.label)
        << "\\n" << to_string(n.kind);
    if (!n.program.empty()) out << "\\n-> " << dot_escape(n.program);
    if (!n.condition.empty())
      out << "\\nif: " << dot_escape(n.condition);
    out << "\", fillcolor=" << status_color(n.status) << "];\n";
    if (prev >= 0) out << "  n" << prev << " -> n" << idx << ";\n";
    prev = idx++;
  }
  int base = idx;
  for (const auto& n : chain.excluded) {
    out << "  x" << (idx - base) << " [label=\"" << dot_escape(n.label)
        << "\\n" << to_string(n.kind) << "\\n" << to_string(n.status)
        << "\", fillcolor=" << status_color(n.status)
        << ", style=\"filled,dashed\"];\n";
    ++idx;
  }
  out << "}\n";
}

std::string json_escape(const std::string& s) {
  std::string o;
  for (char c : s) {
    switch (c) {
    case '"': o += "\\\""; break;
    case '\\': o += "\\\\"; break;
    case '\n': o += "\\n"; break;
    case '\t': o += "\\t"; break;
    default: o += c;
    }
  }
  return o;
}

void json_node(const Node& n, std::ostream& out, const char* indent) {
  out << indent << "{\n"
      << indent << "  \"kind\": \"" << to_string(n.kind) << "\",\n"
      << indent << "  \"status\": \"" << to_string(n.status) << "\",\n"
      << indent << "  \"label\": \"" << json_escape(n.label) << "\",\n"
      << indent << "  \"source\": \"" << json_escape(where(n)) << "\",\n"
      << indent << "  \"command\": \"" << json_escape(n.command) << "\",\n"
      << indent << "  \"program\": \"" << json_escape(n.program) << "\",\n"
      << indent << "  \"condition\": \"" << json_escape(n.condition) << "\",\n"
      << indent << "  \"note\": \"" << json_escape(n.note) << "\"\n"
      << indent << "}";
}

void render_json(const Chain& chain, std::ostream& out) {
  out << "{\n  \"active\": [\n";
  for (size_t i = 0; i < chain.active.size(); ++i) {
    json_node(chain.active[i], out, "    ");
    out << (i + 1 < chain.active.size() ? ",\n" : "\n");
  }
  out << "  ],\n  \"excluded\": [\n";
  for (size_t i = 0; i < chain.excluded.size(); ++i) {
    json_node(chain.excluded[i], out, "    ");
    out << (i + 1 < chain.excluded.size() ? ",\n" : "\n");
  }
  out << "  ]\n}\n";
}

} // namespace

void render(const Chain& chain, Format fmt, std::ostream& out) {
  switch (fmt) {
  case Format::Text: render_text(chain, out); break;
  case Format::Dot: render_dot(chain, out); break;
  case Format::Json: render_json(chain, out); break;
  }
}

} // namespace bootchain
