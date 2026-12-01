#pragma once

#include <map>
#include <string>
#include <string_view>

namespace fuzzlab::proto {

class Message {
 public:
  void set(std::string key, std::string value);
  std::string get(const std::string& key, const std::string& fallback = "") const;
  bool has(const std::string& key) const;
  const std::map<std::string, std::string>& fields() const { return fields_; }

  std::string encode() const;
  static bool decode(std::string_view wire, Message& out);

 private:
  std::map<std::string, std::string> fields_;
};

}  // namespace fuzzlab::proto
