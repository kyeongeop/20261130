#include "crashlab/json.hpp"

#include <charconv>
#include <cmath>
#include <iomanip>
#include <limits>
#include <sstream>
#include <utility>

namespace crashlab {
namespace {

bool isHex(char c) {
  return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') ||
         (c >= 'A' && c <= 'F');
}

unsigned hexValue(char c) {
  if (c >= '0' && c <= '9') return static_cast<unsigned>(c - '0');
  if (c >= 'a' && c <= 'f') return static_cast<unsigned>(c - 'a' + 10);
  return static_cast<unsigned>(c - 'A' + 10);
}

void appendUtf8(std::string& out, unsigned codepoint) {
  if (codepoint <= 0x7f) {
    out.push_back(static_cast<char>(codepoint));
  } else if (codepoint <= 0x7ff) {
    out.push_back(static_cast<char>(0xc0 | (codepoint >> 6)));
    out.push_back(static_cast<char>(0x80 | (codepoint & 0x3f)));
  } else if (codepoint <= 0xffff) {
    out.push_back(static_cast<char>(0xe0 | (codepoint >> 12)));
    out.push_back(static_cast<char>(0x80 | ((codepoint >> 6) & 0x3f)));
    out.push_back(static_cast<char>(0x80 | (codepoint & 0x3f)));
  } else {
    out.push_back(static_cast<char>(0xf0 | (codepoint >> 18)));
    out.push_back(static_cast<char>(0x80 | ((codepoint >> 12) & 0x3f)));
    out.push_back(static_cast<char>(0x80 | ((codepoint >> 6) & 0x3f)));
    out.push_back(static_cast<char>(0x80 | (codepoint & 0x3f)));
  }
}

class Parser {
public:
  explicit Parser(std::string_view input) : input_(input) {}

  Json parse() {
    skipWhitespace();
    Json value = parseValue();
    skipWhitespace();
    if (position_ != input_.size()) fail("unexpected trailing data");
    return value;
  }

private:
  [[noreturn]] void fail(const std::string& message) const {
    throw JsonError(message + " at byte " + std::to_string(position_));
  }

  char peek() const {
    return position_ < input_.size() ? input_[position_] : '\0';
  }

  char take() {
    if (position_ >= input_.size()) fail("unexpected end of input");
    return input_[position_++];
  }

  void expect(char expected) {
    if (take() != expected) {
      fail(std::string("expected '") + expected + "'");
    }
  }

  void skipWhitespace() {
    while (position_ < input_.size()) {
      const char c = input_[position_];
      if (c != ' ' && c != '\n' && c != '\r' && c != '\t') break;
      ++position_;
    }
  }

  Json parseValue() {
    switch (peek()) {
      case 'n': return parseLiteral("null", Json(nullptr));
      case 't': return parseLiteral("true", Json(true));
      case 'f': return parseLiteral("false", Json(false));
      case '"': return Json(parseString());
      case '[': return parseArray();
      case '{': return parseObject();
      default:
        if (peek() == '-' || (peek() >= '0' && peek() <= '9')) {
          return Json(parseNumber());
        }
        fail("expected a JSON value");
    }
  }

  Json parseLiteral(std::string_view literal, Json value) {
    if (input_.substr(position_, literal.size()) != literal) {
      fail("invalid literal");
    }
    position_ += literal.size();
    return value;
  }

  double parseNumber() {
    const std::size_t start = position_;
    if (peek() == '-') ++position_;
    if (peek() == '0') {
      ++position_;
    } else {
      if (peek() < '1' || peek() > '9') fail("invalid number");
      while (peek() >= '0' && peek() <= '9') ++position_;
    }
    if (peek() == '.') {
      ++position_;
      if (peek() < '0' || peek() > '9') fail("invalid fraction");
      while (peek() >= '0' && peek() <= '9') ++position_;
    }
    if (peek() == 'e' || peek() == 'E') {
      ++position_;
      if (peek() == '+' || peek() == '-') ++position_;
      if (peek() < '0' || peek() > '9') fail("invalid exponent");
      while (peek() >= '0' && peek() <= '9') ++position_;
    }
    double result = 0.0;
    const char* begin = input_.data() + start;
    const char* end = input_.data() + position_;
    const auto converted = std::from_chars(begin, end, result);
    if (converted.ec != std::errc{} || converted.ptr != end) {
      fail("number out of range");
    }
    return result;
  }

  std::string parseString() {
    expect('"');
    std::string out;
    while (true) {
      const char c = take();
      if (c == '"') return out;
      if (static_cast<unsigned char>(c) < 0x20) fail("control character in string");
      if (c != '\\') {
        out.push_back(c);
        continue;
      }
      const char escaped = take();
      switch (escaped) {
        case '"': out.push_back('"'); break;
        case '\\': out.push_back('\\'); break;
        case '/': out.push_back('/'); break;
        case 'b': out.push_back('\b'); break;
        case 'f': out.push_back('\f'); break;
        case 'n': out.push_back('\n'); break;
        case 'r': out.push_back('\r'); break;
        case 't': out.push_back('\t'); break;
        case 'u': out += parseUnicodeEscape(); break;
        default: fail("invalid escape sequence");
      }
    }
  }

  std::string parseUnicodeEscape() {
    unsigned first = 0;
    for (int i = 0; i < 4; ++i) {
      const char c = take();
      if (!isHex(c)) fail("invalid unicode escape");
      first = (first << 4) | hexValue(c);
    }
    if (first >= 0xd800 && first <= 0xdbff) {
      if (take() != '\\' || take() != 'u') fail("missing low surrogate");
      unsigned second = 0;
      for (int i = 0; i < 4; ++i) {
        const char c = take();
        if (!isHex(c)) fail("invalid low surrogate");
        second = (second << 4) | hexValue(c);
      }
      if (second < 0xdc00 || second > 0xdfff) fail("invalid low surrogate");
      first = 0x10000 + ((first - 0xd800) << 10) + (second - 0xdc00);
    } else if (first >= 0xdc00 && first <= 0xdfff) {
      fail("unexpected low surrogate");
    }
    std::string out;
    appendUtf8(out, first);
    return out;
  }

  Json parseArray() {
    expect('[');
    skipWhitespace();
    Json::Array array;
    if (peek() == ']') {
      ++position_;
      return Json(std::move(array));
    }
    while (true) {
      skipWhitespace();
      array.push_back(parseValue());
      skipWhitespace();
      const char delimiter = take();
      if (delimiter == ']') break;
      if (delimiter != ',') fail("expected ',' or ']'");
    }
    return Json(std::move(array));
  }

  Json parseObject() {
    expect('{');
    skipWhitespace();
    Json::Object object;
    if (peek() == '}') {
      ++position_;
      return Json(std::move(object));
    }
    while (true) {
      skipWhitespace();
      if (peek() != '"') fail("expected object key");
      std::string key = parseString();
      skipWhitespace();
      expect(':');
      skipWhitespace();
      object.insert_or_assign(std::move(key), parseValue());
      skipWhitespace();
      const char delimiter = take();
      if (delimiter == '}') break;
      if (delimiter != ',') fail("expected ',' or '}'");
    }
    return Json(std::move(object));
  }

  std::string_view input_;
  std::size_t position_ = 0;
};

void dumpString(std::ostringstream& out, std::string_view value) {
  out << '"' << jsonEscape(value) << '"';
}

void dumpValue(const Json& value, std::ostringstream& out, int indent, int depth) {
  const auto newline = [&](int level) {
    if (indent < 0) return;
    out << '\n' << std::string(static_cast<std::size_t>(indent * level), ' ');
  };
  switch (value.type()) {
    case Json::Type::Null: out << "null"; return;
    case Json::Type::Bool: out << (value.asBool() ? "true" : "false"); return;
    case Json::Type::Number:
      if (std::floor(value.asNumber()) == value.asNumber() &&
          std::abs(value.asNumber()) < 9.0e15) {
        out << static_cast<std::int64_t>(value.asNumber());
      } else {
        out << std::setprecision(15) << value.asNumber();
      }
      return;
    case Json::Type::String: dumpString(out, value.asString()); return;
    case Json::Type::Array: {
      const auto& array = value.asArray();
      out << '[';
      for (std::size_t i = 0; i < array.size(); ++i) {
        if (i) out << (indent < 0 ? "," : ",");
        newline(depth + 1);
        dumpValue(array[i], out, indent, depth + 1);
      }
      if (!array.empty()) newline(depth);
      out << ']';
      return;
    }
    case Json::Type::Object: {
      const auto& object = value.asObject();
      out << '{';
      std::size_t index = 0;
      for (const auto& [key, child] : object) {
        if (index++) out << ',';
        newline(depth + 1);
        dumpString(out, key);
        out << (indent < 0 ? ":" : ": ");
        dumpValue(child, out, indent, depth + 1);
      }
      if (!object.empty()) newline(depth);
      out << '}';
      return;
    }
  }
}

}  // namespace

Json Json::parse(std::string_view text) {
  return Parser(text).parse();
}

std::string Json::dump(int indent) const {
  std::ostringstream out;
  dumpValue(*this, out, indent, 0);
  return out.str();
}

Json::Type Json::type() const {
  return static_cast<Type>(value_.index());
}

bool Json::isNull() const { return std::holds_alternative<std::monostate>(value_); }
bool Json::isBool() const { return std::holds_alternative<bool>(value_); }
bool Json::isNumber() const { return std::holds_alternative<double>(value_); }
bool Json::isString() const { return std::holds_alternative<std::string>(value_); }
bool Json::isArray() const { return std::holds_alternative<Array>(value_); }
bool Json::isObject() const { return std::holds_alternative<Object>(value_); }

bool Json::asBool(bool fallback) const {
  if (!isBool()) return fallback;
  return std::get<bool>(value_);
}

double Json::asNumber(double fallback) const {
  if (!isNumber()) return fallback;
  return std::get<double>(value_);
}

std::int64_t Json::asInt(std::int64_t fallback) const {
  if (!isNumber()) return fallback;
  return static_cast<std::int64_t>(std::get<double>(value_));
}

const std::string& Json::asString() const {
  if (!isString()) throw JsonError("value is not a string");
  return std::get<std::string>(value_);
}

std::string Json::stringOr(std::string fallback) const {
  return isString() ? std::get<std::string>(value_) : std::move(fallback);
}

const Json::Array& Json::asArray() const {
  if (!isArray()) throw JsonError("value is not an array");
  return std::get<Array>(value_);
}

const Json::Object& Json::asObject() const {
  if (!isObject()) throw JsonError("value is not an object");
  return std::get<Object>(value_);
}

Json::Array& Json::asArray() {
  if (!isArray()) throw JsonError("value is not an array");
  return std::get<Array>(value_);
}

Json::Object& Json::asObject() {
  if (!isObject()) throw JsonError("value is not an object");
  return std::get<Object>(value_);
}

const Json* Json::get(std::string_view key) const {
  if (!isObject()) return nullptr;
  const auto& object = std::get<Object>(value_);
  const auto found = object.find(std::string(key));
  return found == object.end() ? nullptr : &found->second;
}

Json* Json::get(std::string_view key) {
  if (!isObject()) return nullptr;
  auto& object = std::get<Object>(value_);
  const auto found = object.find(std::string(key));
  return found == object.end() ? nullptr : &found->second;
}

bool Json::contains(std::string_view key) const {
  return get(key) != nullptr;
}

Json& Json::operator[](std::string key) {
  if (!isObject()) {
    value_ = Object{};
  }
  return std::get<Object>(value_)[std::move(key)];
}

const Json& Json::operator[](std::string_view key) const {
  static const Json nullValue;
  const Json* found = get(key);
  return found ? *found : nullValue;
}

std::string jsonEscape(std::string_view value) {
  std::ostringstream out;
  out << std::hex << std::setfill('0');
  for (const unsigned char c : value) {
    switch (c) {
      case '"': out << "\\\""; break;
      case '\\': out << "\\\\"; break;
      case '\b': out << "\\b"; break;
      case '\f': out << "\\f"; break;
      case '\n': out << "\\n"; break;
      case '\r': out << "\\r"; break;
      case '\t': out << "\\t"; break;
      default:
        if (c < 0x20) {
          out << "\\u" << std::setw(4) << static_cast<unsigned>(c);
        } else {
          out << static_cast<char>(c);
        }
    }
  }
  return out.str();
}

}  // namespace crashlab
