#pragma once

#include <string>
#include <vector>

namespace fw {

// A dotted/dashed version string split into numeric and text tokens,
// comparable with dpkg-like ordering rules (numeric tokens compare
// numerically, text tokens lexically, numbers sort before letters).
class Version {
public:
  // Returns false when the string carries no usable version information
  // (empty, or contains no digit at all).
  static bool parseable(const std::string& s);

  explicit Version(std::string s);

  const std::string& str() const { return raw_; }

  // Three-way comparison: <0, 0, >0.
  int compare(const Version& other) const;

  bool operator==(const Version& o) const { return compare(o) == 0; }
  bool operator<(const Version& o) const { return compare(o) < 0; }
  bool operator>(const Version& o) const { return compare(o) > 0; }

private:
  struct Token {
    bool numeric;
    std::string text;
  };
  std::string raw_;
  std::vector<Token> tokens_;
};

} // namespace fw
