#pragma once

#include "fuzzlab/snapshot.hpp"

#include <filesystem>
#include <map>
#include <string>
#include <vector>

namespace fuzzlab {

RunResult execute_process(const std::filesystem::path& executable,
                          const std::vector<std::string>& argv,
                          const std::map<std::string, std::string>& environment,
                          const std::filesystem::path& cwd);

}  // namespace fuzzlab

