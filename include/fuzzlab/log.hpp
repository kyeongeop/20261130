#pragma once

#include <string>
#include <string_view>

namespace fuzzlab::log {

enum class Level { Debug, Info, Warn, Error };

void setLevel(Level level);
void setFile(const std::string& path);
void write(Level level, std::string_view message);

void debug(std::string_view message);
void info(std::string_view message);
void warn(std::string_view message);
void error(std::string_view message);

}  // namespace fuzzlab::log
