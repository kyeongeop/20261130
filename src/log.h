#pragma once

#include <sstream>
#include <string>

namespace fwctl {

enum class LogLevel { Debug, Info, Warn, Error };

class Logger {
 public:
  static Logger& instance();

  void set_level(LogLevel level) { level_ = level; }
  LogLevel level() const { return level_; }

  void write(LogLevel level, const std::string& message);

 private:
  Logger() = default;
  LogLevel level_ = LogLevel::Info;
};

void log_message(LogLevel level, const std::string& message);

// Stream-style helper: FWLOG(Warn) << "..." ;
class LogLine {
 public:
  explicit LogLine(LogLevel level) : level_(level) {}
  ~LogLine() { log_message(level_, stream_.str()); }

  template <typename T>
  LogLine& operator<<(const T& value) {
    stream_ << value;
    return *this;
  }

 private:
  LogLevel level_;
  std::ostringstream stream_;
};

}  // namespace fwctl

#define FWLOG(level) LogLine(LogLevel::level)
