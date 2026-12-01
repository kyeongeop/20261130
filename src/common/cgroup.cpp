#include "fuzzlab/cgroup.hpp"
#include "fuzzlab/util.hpp"

#include <cerrno>
#include <filesystem>
#include <fstream>
#include <system_error>
#include <unistd.h>

namespace fuzzlab::cgroup {
namespace fs = std::filesystem;
namespace {

std::string hierarchyRoot() { return "/sys/fs/cgroup"; }

std::string ownCgroupRelative() {
  std::ifstream mounts("/proc/self/cgroup");
  std::string line;
  while (std::getline(mounts, line)) {
    const std::size_t third = line.find("::");
    if (third != std::string::npos) {
      std::string rel = line.substr(third + 2);
      if (rel == "/") rel.clear();
      return rel;
    }
  }
  return "";
}

bool writeLine(const std::string& path, const std::string& value) {
  return util::writeFile(path, value + "\n");
}

}  // namespace

std::string taskGroupRoot() {
  return hierarchyRoot() + ownCgroupRelative() + "/fuzzlab";
}

bool available() {
  const std::string root = taskGroupRoot();
  if (!util::pathExists(hierarchyRoot() + "/cgroup.controllers")) return false;
  std::error_code ec;
  fs::create_directories(root, ec);
  if (ec) return false;
  const bool writable = ::access((root + "/cgroup.procs").c_str(), W_OK) == 0;
  if (!writable) {
    fs::remove(root, ec);
    return false;
  }
  return true;
}

std::string createTaskGroup(const std::string& taskId,
                            std::uint64_t memoryLimitBytes,
                            std::string& error) {
  const std::string leaf = taskGroupRoot() + "/" + taskId;
  std::error_code ec;
  fs::create_directories(leaf, ec);
  if (ec) {
    error = "mkdir cgroup: " + ec.message();
    return "";
  }
  if (memoryLimitBytes > 0 &&
      !writeLine(leaf + "/memory.max", std::to_string(memoryLimitBytes))) {
    error = "write memory.max (memory controller unavailable?)";
    fs::remove_all(leaf, ec);
    return "";
  }
  return leaf;
}

bool join(const std::string& cgroupPath, std::string& error) {
  if (cgroupPath.empty()) return true;
  if (!writeLine(cgroupPath + "/cgroup.procs", std::to_string(::getpid()))) {
    error = "join cgroup: " + util::errnoText(errno);
    return false;
  }
  return true;
}

void removeTaskGroup(const std::string& cgroupPath) {
  if (cgroupPath.empty() || !util::pathExists(cgroupPath)) return;
  std::error_code ec;
  fs::remove_all(cgroupPath, ec);
}

}  // namespace fuzzlab::cgroup
