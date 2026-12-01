#pragma once

#include <filesystem>
#include <string>
#include <vector>

namespace firmware_verifier {

struct ProcessResult {
  bool started = false;
  int exit_code = -1;
  int signal = 0;
  std::string output;
};

ProcessResult run_process(const std::vector<std::string>& arguments);

class TemporaryDirectory {
 public:
  explicit TemporaryDirectory(const std::string& prefix);
  ~TemporaryDirectory();

  TemporaryDirectory(const TemporaryDirectory&) = delete;
  TemporaryDirectory& operator=(const TemporaryDirectory&) = delete;

  const std::filesystem::path& path() const { return path_; }

 private:
  std::filesystem::path path_;
};

void write_binary_file(const std::filesystem::path& path,
                       const std::vector<unsigned char>& data);

}  // namespace firmware_verifier
