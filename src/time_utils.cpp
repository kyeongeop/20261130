#include "time_utils.hpp"

#include <array>
#include <cstdio>
#include <string>

namespace firmware_verifier {
namespace {

bool is_leap_year(int year) {
  return (year % 4 == 0 && year % 100 != 0) || year % 400 == 0;
}

int days_in_month(int year, int month) {
  static constexpr std::array<int, 12> kDays = {
      31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31};
  if (month == 2 && is_leap_year(year)) {
    return 29;
  }
  return kDays[static_cast<std::size_t>(month - 1)];
}

std::optional<std::time_t> make_epoch(int year, int month, int day, int hour,
                                      int minute, int second) {
  if (year < 1970 || year > 9999 || month < 1 || month > 12 || day < 1 ||
      day > days_in_month(year, month) || hour < 0 || hour > 23 ||
      minute < 0 || minute > 59 || second < 0 || second > 60) {
    return std::nullopt;
  }
  std::tm value{};
  value.tm_year = year - 1900;
  value.tm_mon = month - 1;
  value.tm_mday = day;
  value.tm_hour = hour;
  value.tm_min = minute;
  value.tm_sec = second;
  const auto result = ::timegm(&value);
  if (result == static_cast<std::time_t>(-1)) {
    return std::nullopt;
  }
  return result;
}

bool parse_digit(std::string_view text, std::size_t offset,
                 std::size_t length, int& value) {
  if (offset + length > text.size()) {
    return false;
  }
  value = 0;
  for (std::size_t i = 0; i < length; ++i) {
    const char ch = text[offset + i];
    if (ch < '0' || ch > '9') {
      return false;
    }
    value = value * 10 + (ch - '0');
  }
  return true;
}

}  // namespace

std::optional<std::time_t> parse_rfc3339_utc(std::string_view value) {
  if (value.size() != 20 || value[4] != '-' || value[7] != '-' ||
      value[10] != 'T' || value[13] != ':' || value[16] != ':' ||
      value[19] != 'Z') {
    return std::nullopt;
  }
  int year = 0;
  int month = 0;
  int day = 0;
  int hour = 0;
  int minute = 0;
  int second = 0;
  if (!parse_digit(value, 0, 4, year) || !parse_digit(value, 5, 2, month) ||
      !parse_digit(value, 8, 2, day) || !parse_digit(value, 11, 2, hour) ||
      !parse_digit(value, 14, 2, minute) ||
      !parse_digit(value, 17, 2, second)) {
    return std::nullopt;
  }
  return make_epoch(year, month, day, hour, minute, second);
}

std::string format_rfc3339_utc(std::time_t value) {
  std::tm broken_down{};
  if (::gmtime_r(&value, &broken_down) == nullptr) {
    return {};
  }
  std::array<char, 32> buffer{};
  const auto count =
      std::strftime(buffer.data(), buffer.size(), "%Y-%m-%dT%H:%M:%SZ",
                    &broken_down);
  return count == 0 ? std::string{} : std::string(buffer.data(), count);
}

std::optional<std::time_t> parse_openssl_generalized_time(
    std::string_view value) {
  while (!value.empty() && value.front() == ' ') {
    value.remove_prefix(1);
  }
  while (!value.empty() && value.back() == ' ') {
    value.remove_suffix(1);
  }
  if (value.size() == 15 && value.back() == 'Z') {
    int year = 0;
    int month = 0;
    int day = 0;
    int hour = 0;
    int minute = 0;
    int second = 0;
    if (parse_digit(value, 0, 4, year) && parse_digit(value, 4, 2, month) &&
        parse_digit(value, 6, 2, day) && parse_digit(value, 8, 2, hour) &&
        parse_digit(value, 10, 2, minute) &&
        parse_digit(value, 12, 2, second)) {
      return make_epoch(year, month, day, hour, minute, second);
    }
  }
  char month_name[4] = {};
  int day = 0;
  int hour = 0;
  int minute = 0;
  int second = 0;
  int year = 0;
  const auto text = std::string(value);
  if (std::sscanf(text.c_str(), "%3s %d %d:%d:%d %d GMT", month_name, &day,
                  &hour, &minute, &second, &year) != 6) {
    return std::nullopt;
  }
  static constexpr std::array<std::string_view, 12> kMonths = {
      "Jan", "Feb", "Mar", "Apr", "May", "Jun",
      "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"};
  for (std::size_t i = 0; i < kMonths.size(); ++i) {
    if (kMonths[i] == month_name) {
      return make_epoch(year, static_cast<int>(i) + 1, day, hour, minute,
                        second);
    }
  }
  return std::nullopt;
}

}  // namespace firmware_verifier
