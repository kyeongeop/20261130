#pragma once

#include "fuzzlab/snapshot.hpp"

#include <filesystem>
#include <map>
#include <string>
#include <vector>

namespace fuzzlab {

struct PreparedReplay {
  std::filesystem::path executable;
  std::vector<std::string> argv;
  std::map<std::string, std::string> environment;
  std::filesystem::path cwd;
};

std::uint64_t effective_seed(const RunSnapshot& snapshot,
                             const ReplayOptions& options);

PreparedReplay prepare_replay(const RunSnapshot& snapshot,
                              const std::filesystem::path& snapshot_dir,
                              const ReplayOptions& options);

}  // namespace fuzzlab

