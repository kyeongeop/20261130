#include "version.hpp"

#include <cctype>

namespace fw {

bool Version::parseable(const std::string& s) {
  for (char c : s)
    if (std::isdigit(static_cast<unsigned char>(c))) return true;
  return false;
}

Version::Version(std::string s) : raw_(std::move(s)) {
  std::string cur;
  bool cur_numeric = false;
  bool have = false;
  for (char c : raw_) {
    bool numeric = std::isdigit(static_cast<unsigned char>(c)) != 0;
    bool alpha = std::isalpha(static_cast<unsigned char>(c)) != 0;
    if (!numeric && !alpha) {
      if (have) { tokens_.push_back({cur_numeric, cur}); have = false; cur.clear(); }
      continue;
    }
    if (have && numeric != cur_numeric) {
      tokens_.push_back({cur_numeric, cur});
      cur.clear();
    }
    cur_numeric = numeric;
    cur += c;
    have = true;
  }
  if (have) tokens_.push_back({cur_numeric, cur});
}

namespace {

int compare_numeric(const std::string& a, const std::string& b) {
  size_t za = a.find_first_not_of('0');
  size_t zb = b.find_first_not_of('0');
  std::string_view sa(a), sb(b);
  sa.remove_prefix(za == std::string::npos ? a.size() : za);
  sb.remove_prefix(zb == std::string::npos ? b.size() : zb);
  if (sa.size() != sb.size()) return sa.size() < sb.size() ? -1 : 1;
  if (sa != sb) return sa < sb ? -1 : 1;
  return 0;
}

} // namespace

int Version::compare(const Version& other) const {
  size_t n = std::min(tokens_.size(), other.tokens_.size());
  for (size_t i = 0; i < n; ++i) {
    const Token& x = tokens_[i];
    const Token& y = other.tokens_[i];
    if (x.numeric && y.numeric) {
      if (int c = compare_numeric(x.text, y.text)) return c;
    } else if (x.numeric != y.numeric) {
      // Numeric tokens sort before alphabetic suffixes ("1.0" < "1.0a").
      return x.numeric ? -1 : 1;
    } else if (x.text != y.text) {
      return x.text < y.text ? -1 : 1;
    }
  }
  // A longer version wins only when its extra tokens are not all zero.
  for (size_t i = n; i < tokens_.size(); ++i) {
    const Token& t = tokens_[i];
    if (!t.numeric || compare_numeric(t.text, "0") != 0) return 1;
  }
  for (size_t i = n; i < other.tokens_.size(); ++i) {
    const Token& t = other.tokens_[i];
    if (!t.numeric || compare_numeric(t.text, "0") != 0) return -1;
  }
  return 0;
}

} // namespace fw
