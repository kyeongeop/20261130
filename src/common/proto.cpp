#include "fuzzlab/proto.hpp"

#include "fuzzlab/base64.hpp"
#include "fuzzlab/util.hpp"

namespace fuzzlab::proto {

void Message::set(std::string key, std::string value) {
  fields_[std::move(key)] = std::move(value);
}

std::string Message::get(const std::string& key,
                         const std::string& fallback) const {
  auto it = fields_.find(key);
  return it == fields_.end() ? fallback : it->second;
}

bool Message::has(const std::string& key) const {
  return fields_.find(key) != fields_.end();
}

std::string Message::encode() const {
  std::string wire;
  for (const auto& [key, value] : fields_) {
    wire += key;
    wire += '=';
    wire += base64::encode(value);
    wire += '\n';
  }
  wire += ".\n";
  return wire;
}

bool Message::decode(std::string_view wire, Message& out) {
  out.fields_.clear();
  std::size_t pos = 0;
  while (pos < wire.size()) {
    std::size_t end = wire.find('\n', pos);
    if (end == std::string_view::npos) return false;
    std::string_view line = wire.substr(pos, end - pos);
    pos = end + 1;
    if (line == ".") return true;
    const std::size_t eq = line.find('=');
    if (eq == std::string_view::npos) return false;
    std::string key(line.substr(0, eq));
    std::string decoded;
    if (!base64::decode(line.substr(eq + 1), decoded)) return false;
    out.fields_[std::move(key)] = std::move(decoded);
  }
  return false;
}

}  // namespace fuzzlab::proto
