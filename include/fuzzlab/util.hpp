#pragma once

#include <cstdint>
#include <string>
#include <string_view>
#include <vector>

namespace fuzzlab::util {

std::uint64_t nowMillis() noexcept;
std::string formatTime(std::uint64_t millis);
std::string newTaskId(std::uint64_t seq);

bool makeDirs(const std::string& path);
bool removeAll(const std::string& path);
bool pathExists(const std::string& path);
bool writeFile(const std::string& path, const std::string& contents);
std::string joinPath(const std::string& a, const std::string& b);

std::string shellQuote(const std::string& value);
std::vector<std::string> splitArgs(const std::string& line);

std::uint64_t parseSize(const std::string& text, bool& ok);
std::string formatSize(std::uint64_t bytes);

std::string errnoText(int errorNumber);
std::string trim(std::string_view text);

}  // namespace fuzzlab::util
