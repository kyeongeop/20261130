#pragma once

#include "component.hpp"
#include "json.hpp"

#include <string>
#include <vector>

namespace fw {

enum class Status { Upgraded, Downgraded, Missing, Unknown, Added, Unchanged };

struct Finding {
  Status status;
  std::string name;
  std::string firmware_version; // empty when absent or unreliable
  std::string baseline_version; // empty when not tracked by baseline
  Source source = Source::FileName;
  std::string evidence;
};

struct Report {
  std::vector<Finding> findings; // sorted by status, then name

  std::vector<const Finding*> with_status(Status s) const;
  std::string to_text() const;
  Json to_json() const;
};

// Loads a baseline JSON file: {"components":[{"name","version"}, ...]}.
// Throws std::runtime_error on malformed input.
std::vector<Component> load_baseline(const std::string& path);

// Compares the extracted inventory against the baseline.
Report compare(const Inventory& inventory,
               const std::vector<Component>& baseline);

} // namespace fw
