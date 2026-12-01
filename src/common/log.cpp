#include "fuzzlab/log.hpp"

#include <cstdio>
#include <mutex>

#include <unistd.h>

#include "fuzzlab/util.hpp"

namespace fuzzlab::log {
namespace {

std::mutex g_mutex;
Level g_level = Level::Info;
FILE* g_file = nullptr;

const char* levelName(Level level) {
  switch (level) {
    case Level::Debug: return "DEBUG";
    case Level::Info: return "INFO";
    case Level::Warn: return "WARN";
    case Level::Error: return "ERROR";
  }
  return "?";
}

}  // namespace

void setLevel(Level level) {
  std::lock_guard lock(g_mutex);
  g_level = level;
}

void setFile(const std::string& path) {
  std::lock_guard lock(g_mutex);
  if (g_file != nullptr && g_file != stderr) std::fclose(g_file);
  g_file = std::fopen(path.c_str(), "ab");
  if (g_file == nullptr) g_file = stderr;
}

void write(Level level, std::string_view message) {
  std::lock_guard lock(g_mutex);
  if (static_cast<int>(level) < static_cast<int>(g_level)) return;
  FILE* sink = g_file != nullptr ? g_file : stderr;
  std::fprintf(sink, "%s [%s] [pid=%d] %.*s\n",
               util::formatTime(util::nowMillis()).c_str(), levelName(level),
               static_cast<int>(::getpid()),
               static_cast<int>(message.size()), message.data());
  std::fflush(sink);
}

void debug(std::string_view message) { write(Level::Debug, message); }
void info(std::string_view message) { write(Level::Info, message); }
void warn(std::string_view message) { write(Level::Warn, message); }
void error(std::string_view message) { write(Level::Error, message); }

}  // namespace fuzzlab::log
