#include "fuzzlab/util.hpp"

#include <cerrno>
#include <cctype>
#include <chrono>
#include <cstdio>
#include <cstring>
#include <ctime>
#include <filesystem>
#include <iomanip>
#include <sstream>

#include <sys/stat.h>
#include <unistd.h>

namespace fuzzlab::util {
namespace fs = std::filesystem;

std::uint64_t nowMillis() noexcept {
  using namespace std::chrono;
  return static_cast<std::uint64_t>(
      duration_cast<milliseconds>(system_clock::now().time_since_epoch()).count());
}

std::string formatTime(std::uint64_t millis) {
  const auto secs = static_cast<std::time_t>(millis / 1000);
  std::tm tm{};
  localtime_r(&secs, &tm);
  std::ostringstream out;
  out << std::put_time(&tm, "%Y-%m-%d %H:%M:%S");
  return out.str();
}

std::string newTaskId(std::uint64_t seq) {
  std::ostringstream out;
  out << "task-" << std::setw(6) << std::setfill('0') << seq;
  return out.str();
}

bool makeDirs(const std::string& path) {
  std::error_code ec;
  fs::create_directories(path, ec);
  return !ec;
}

bool removeAll(const std::string& path) {
  std::error_code ec;
  fs::remove_all(path, ec);
  return !ec;
}

bool pathExists(const std::string& path) {
  std::error_code ec;
  return fs::exists(path, ec);
}

bool writeFile(const std::string& path, const std::string& contents) {
  FILE* file = std::fopen(path.c_str(), "wb");
  if (file == nullptr) return false;
  const bool ok =
      std::fwrite(contents.data(), 1, contents.size(), file) == contents.size();
  return (std::fclose(file) == 0) && ok;
}

std::string joinPath(const std::string& a, const std::string& b) {
  return (fs::path(a) / b).string();
}

std::string shellQuote(const std::string& value) {
  std::string out = "'";
  for (char ch : value) {
    if (ch == '\'') out += "'\\''";
    else out.push_back(ch);
  }
  out.push_back('\'');
  return out;
}

std::vector<std::string> splitArgs(const std::string& line) {
  std::vector<std::string> result;
  std::string current;
  bool inSingle = false;
  bool inDouble = false;
  bool hasToken = false;

  for (std::size_t i = 0; i < line.size(); ++i) {
    const char ch = line[i];
    if (inSingle) {
      if (ch == '\'') inSingle = false;
      else current.push_back(ch);
    } else if (inDouble) {
      if (ch == '"') inDouble = false;
      else if (ch == '\\' && i + 1 < line.size()) current.push_back(line[++i]);
      else current.push_back(ch);
    } else if (ch == '\'') {
      inSingle = true;
      hasToken = true;
    } else if (ch == '"') {
      inDouble = true;
      hasToken = true;
    } else if (ch == '\\' && i + 1 < line.size()) {
      current.push_back(line[++i]);
      hasToken = true;
    } else if (ch == ' ' || ch == '\t') {
      if (hasToken) {
        result.push_back(current);
        current.clear();
        hasToken = false;
      }
    } else {
      current.push_back(ch);
      hasToken = true;
    }
  }
  if (hasToken) result.push_back(current);
  return result;
}

std::uint64_t parseSize(const std::string& text, bool& ok) {
  ok = false;
  std::istringstream in(text);
  std::uint64_t value = 0;
  in >> value;
  if (in.fail()) return 0;
  std::string suffix;
  in >> suffix;
  std::uint64_t multiplier = 1;
  if (!suffix.empty()) {
    char unit = static_cast<char>(std::tolower(static_cast<unsigned char>(suffix[0])));
    if (unit == 'k') multiplier = 1024ull;
    else if (unit == 'm') multiplier = 1024ull * 1024;
    else if (unit == 'g') multiplier = 1024ull * 1024 * 1024;
    else return 0;
  }
  ok = true;
  return value * multiplier;
}

std::string formatSize(std::uint64_t bytes) {
  static constexpr const char* kUnits[] = {"B", "KiB", "MiB", "GiB", "TiB"};
  double value = static_cast<double>(bytes);
  std::size_t unit = 0;
  while (value >= 1024.0 && unit + 1 < std::size(kUnits)) {
    value /= 1024.0;
    ++unit;
  }
  std::ostringstream out;
  out << std::fixed << std::setprecision(unit == 0 ? 0 : 1) << value << " "
      << kUnits[unit];
  return out.str();
}

std::string errnoText(int errorNumber) {
  char buffer[256]{};
  return std::string(strerror_r(errorNumber, buffer, sizeof(buffer)));
}

std::string trim(std::string_view text) {
  std::size_t begin = 0;
  while (begin < text.size() &&
         std::isspace(static_cast<unsigned char>(text[begin]))) {
    ++begin;
  }
  std::size_t end = text.size();
  while (end > begin &&
         std::isspace(static_cast<unsigned char>(text[end - 1]))) {
    --end;
  }
  return std::string(text.substr(begin, end - begin));
}

}  // namespace fuzzlab::util
