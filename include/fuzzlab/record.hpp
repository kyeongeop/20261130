#pragma once

#include "fuzzlab/snapshot.hpp"

#include <cstdint>
#include <filesystem>
#include <map>
#include <string>
#include <vector>

namespace fuzzlab {

struct RecordOptions {
  std::filesystem::path snapshot_dir;
  std::vector<std::filesystem::path> inputs;
  std::map<std::string, std::string> env_overrides;
  std::vector<std::string> command;
  std::uint64_t seed = 0;
};

RunSnapshot record_snapshot(const RecordOptions& options);

}  // namespace fuzzlab

