#pragma once

#include <cstdint>
#include <map>
#include <string>
#include <vector>

namespace crashlab {

struct StackFrame {
  std::string display;
  std::string normalized;
  std::string function;
  std::string file;
  int line = 0;
};

struct CrashReport {
  std::string id;
  std::string build;
  std::string error_type;
  std::string input_summary;
  std::string input_preview;
  std::uint64_t input_size = 0;
  std::uint64_t occurrences = 1;
  std::string timestamp;
  std::vector<StackFrame> frames;
  std::string signature;
  std::string manual_group;
  std::string manual_label;
};

struct BuildCount {
  std::string build;
  std::uint64_t occurrences = 0;
  std::uint64_t reports = 0;
};

struct Cluster {
  std::string id;
  std::string signature;
  std::string error_type;
  std::string input_summary;
  bool manual = false;
  std::string label;
  std::vector<StackFrame> frames;
  std::vector<CrashReport> reports;
  std::vector<BuildCount> builds;
  std::uint64_t occurrences = 0;
  std::string representative_report_id;
  std::string representative_input;
  std::string first_seen;
  std::string last_seen;
};

struct LabStats {
  std::size_t clusters = 0;
  std::size_t reports = 0;
  std::uint64_t crashes = 0;
  std::size_t builds = 0;
};

}  // namespace crashlab
