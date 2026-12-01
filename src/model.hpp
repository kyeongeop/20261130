#pragma once
// Core data model for the boot chain.
#include <map>
#include <string>
#include <vector>

namespace bootchain {

enum class NodeKind {
  InittabEntry,  // one action line from /etc/inittab
  RcCommand,     // a command executed by an rc script
  Service,       // an S##/K## service script (init.d style)
  Config,        // a key=value setting from a custom config file
};

enum class NodeStatus {
  Active,          // will run at boot
  Disabled,        // commented out in its source file
  ConditionUnmet,  // guard condition evaluates to false
  MissingTarget,   // referenced file/program absent from the image
};

struct Node {
  int order = 0;            // position in the boot sequence (active nodes)
  NodeKind kind = NodeKind::RcCommand;
  NodeStatus status = NodeStatus::Active;
  std::string label;        // short human-readable name
  std::string source;       // file where the node is defined
  int line = 0;             // 1-based line in source, 0 if n/a
  std::string command;      // raw command / value text
  std::string program;      // resolved final service program, if known
  std::string condition;    // textual guard condition, if any
  std::string note;         // extra explanation
};

struct Chain {
  std::vector<Node> active;    // boot order
  std::vector<Node> excluded;  // disabled / unmet / missing, kept separate
};

const char* to_string(NodeKind k);
const char* to_string(NodeStatus s);

// Variable table shared by the rc-script and config parsers.
using VarTable = std::map<std::string, std::string>;

} // namespace bootchain
