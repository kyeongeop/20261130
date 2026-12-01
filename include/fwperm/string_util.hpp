#pragma once

#include <string>
#include <vector>

namespace fwperm {

std::string toLower(std::string value);
std::vector<std::string> split(const std::string& value, char delimiter);
std::string trim(const std::string& value);
bool endsWith(const std::string& value, const std::string& suffix);
bool startsWith(const std::string& value, const std::string& prefix);

bool globMatch(const std::string& pattern, const std::string& text);
bool containsCaseInsensitive(const std::string& haystack, const std::string& needle);

}  // namespace fwperm
