#include "log.h"

#include <iostream>

namespace fwctl {

namespace {

const char* level_tag(LogLevel level) {
  switch (level) {
    case LogLevel::Debug:
      return "DEBUG";
    case LogLevel::Info:
      return "INFO ";
    case LogLevel::Warn:
      return "WARN ";
    case LogLevel::Error:
      return "ERROR";
  }
  return "?    ";
}

}  // namespace

Logger& Logger::instance() {
  static Logger logger;
  return logger;
}

void Logger::write(LogLevel level, const std::string& message) {
  if (static_cast<int>(level) < static_cast<int>(level_)) {
    return;
  }
  auto& out = level >= LogLevel::Warn ? std::cerr : std::cout;
  out << '[' << level_tag(level) << "] " << message << '\n';
}

void log_message(LogLevel level, const std::string& message) {
  Logger::instance().write(level, message);
}

}  // namespace fwctl
