#include "json.hpp"

#include <charconv>
#include <cstddef>
#include <limits>
#include <stdexcept>
#include <utility>

namespace firmware_verifier::json {

Value::Value() : data_(nullptr) {}
Value::Value(std::nullptr_t) : data_(nullptr) {}
Value::Value(bool value) : data_(value) {}
Value::Value(std::int64_t value) : data_(value) {}
Value::Value(std::string value) : data_(std::move(value)) {}
Value::Value(Array value) : data_(std::move(value)) {}
Value::Value(Object value) : data_(std::move(value)) {}

bool Value::is_null() const { return std::holds_alternative<std::nullptr_t>(data_); }
bool Value::is_bool() const { return std::holds_alternative<bool>(data_); }
bool Value::is_integer() const {
  return std::holds_alternative<std::int64_t>(data_);
}
bool Value::is_string() const { return std::holds_alternative<std::string>(data_); }
bool Value::is_array() const { return std::holds_alternative<Array>(data_); }
bool Value::is_object() const { return std::holds_alternative<Object>(data_); }

bool Value::as_bool() const { return std::get<bool>(data_); }
std::int64_t Value::as_integer() const { return std::get<std::int64_t>(data_); }
const std::string& Value::as_string() const {
  return std::get<std::string>(data_);
}
const Value::Array& Value::as_array() const { return std::get<Array>(data_); }
const Value::Object& Value::as_object() const { return std::get<Object>(data_); }

const Value* Value::find(std::string_view key) const {
  if (!is_object()) {
    return nullptr;
  }
  const auto& object = as_object();
  const auto iterator = object.find(key);
  return iterator == object.end() ? nullptr : &iterator->second;
}

namespace {

class Parser {
 public:
  explicit Parser(std::string_view text) : text_(text) {}

  Value run() {
    skip_space();
    auto value = parse_value(0);
    skip_space();
    if (position_ != text_.size()) {
      fail("unexpected trailing content");
    }
    return value;
  }

 private:
  [[noreturn]] void fail(const std::string& message) const {
    throw std::runtime_error("invalid JSON at byte " +
                             std::to_string(position_) + ": " + message);
  }

  void skip_space() {
    while (position_ < text_.size()) {
      const char ch = text_[position_];
      if (ch != ' ' && ch != '\t' && ch != '\r' && ch != '\n') {
        break;
      }
      ++position_;
    }
  }

  bool consume(char expected) {
    if (position_ < text_.size() && text_[position_] == expected) {
      ++position_;
      return true;
    }
    return false;
  }

  char peek() const {
    return position_ < text_.size() ? text_[position_] : '\0';
  }

  Value parse_value(unsigned depth) {
    if (depth > 64) {
      fail("nesting is too deep");
    }
    if (position_ >= text_.size()) {
      fail("unexpected end of input");
    }
    switch (peek()) {
      case '{':
        return parse_object(depth + 1);
      case '[':
        return parse_array(depth + 1);
      case '"':
        return Value(parse_string());
      case 't':
        parse_literal("true");
        return Value(true);
      case 'f':
        parse_literal("false");
        return Value(false);
      case 'n':
        parse_literal("null");
        return Value(nullptr);
      default:
        if (peek() == '-' || (peek() >= '0' && peek() <= '9')) {
          return Value(parse_integer());
        }
        fail("unexpected token");
    }
  }

  void parse_literal(std::string_view literal) {
    if (text_.substr(position_, literal.size()) != literal) {
      fail("invalid literal");
    }
    position_ += literal.size();
  }

  Value parse_object(unsigned depth) {
    consume('{');
    Value::Object object;
    skip_space();
    if (consume('}')) {
      return Value(std::move(object));
    }
    while (true) {
      skip_space();
      if (peek() != '"') {
        fail("expected object key");
      }
      auto key = parse_string();
      skip_space();
      if (!consume(':')) {
        fail("expected ':' after object key");
      }
      skip_space();
      auto value = parse_value(depth);
      if (!object.emplace(std::move(key), std::move(value)).second) {
        fail("duplicate object key");
      }
      skip_space();
      if (consume('}')) {
        break;
      }
      if (!consume(',')) {
        fail("expected ',' or '}'");
      }
    }
    return Value(std::move(object));
  }

  Value parse_array(unsigned depth) {
    consume('[');
    Value::Array array;
    skip_space();
    if (consume(']')) {
      return Value(std::move(array));
    }
    while (true) {
      skip_space();
      array.push_back(parse_value(depth));
      skip_space();
      if (consume(']')) {
        break;
      }
      if (!consume(',')) {
        fail("expected ',' or ']'");
      }
    }
    return Value(std::move(array));
  }

  std::uint32_t parse_hex4() {
    if (position_ + 4 > text_.size()) {
      fail("truncated Unicode escape");
    }
    std::uint32_t value = 0;
    for (int i = 0; i < 4; ++i) {
      const char ch = text_[position_++];
      value <<= 4U;
      if (ch >= '0' && ch <= '9') {
        value |= static_cast<std::uint32_t>(ch - '0');
      } else if (ch >= 'a' && ch <= 'f') {
        value |= static_cast<std::uint32_t>(ch - 'a' + 10);
      } else if (ch >= 'A' && ch <= 'F') {
        value |= static_cast<std::uint32_t>(ch - 'A' + 10);
      } else {
        fail("invalid Unicode escape");
      }
    }
    return value;
  }

  static void append_utf8(std::string& output, std::uint32_t codepoint) {
    if (codepoint <= 0x7fU) {
      output.push_back(static_cast<char>(codepoint));
    } else if (codepoint <= 0x7ffU) {
      output.push_back(static_cast<char>(0xc0U | (codepoint >> 6U)));
      output.push_back(static_cast<char>(0x80U | (codepoint & 0x3fU)));
    } else if (codepoint <= 0xffffU) {
      output.push_back(static_cast<char>(0xe0U | (codepoint >> 12U)));
      output.push_back(
          static_cast<char>(0x80U | ((codepoint >> 6U) & 0x3fU)));
      output.push_back(static_cast<char>(0x80U | (codepoint & 0x3fU)));
    } else {
      output.push_back(static_cast<char>(0xf0U | (codepoint >> 18U)));
      output.push_back(
          static_cast<char>(0x80U | ((codepoint >> 12U) & 0x3fU)));
      output.push_back(
          static_cast<char>(0x80U | ((codepoint >> 6U) & 0x3fU)));
      output.push_back(static_cast<char>(0x80U | (codepoint & 0x3fU)));
    }
  }

  std::string parse_string() {
    consume('"');
    std::string output;
    while (position_ < text_.size()) {
      const unsigned char ch =
          static_cast<unsigned char>(text_[position_++]);
      if (ch == '"') {
        return output;
      }
      if (ch < 0x20U) {
        fail("unescaped control character");
      }
      if (ch != '\\') {
        output.push_back(static_cast<char>(ch));
        continue;
      }
      if (position_ >= text_.size()) {
        fail("truncated escape");
      }
      switch (text_[position_++]) {
        case '"': output.push_back('"'); break;
        case '\\': output.push_back('\\'); break;
        case '/': output.push_back('/'); break;
        case 'b': output.push_back('\b'); break;
        case 'f': output.push_back('\f'); break;
        case 'n': output.push_back('\n'); break;
        case 'r': output.push_back('\r'); break;
        case 't': output.push_back('\t'); break;
        case 'u': {
          auto codepoint = parse_hex4();
          if (codepoint >= 0xd800U && codepoint <= 0xdbffU) {
            if (position_ + 2 > text_.size() || text_[position_] != '\\' ||
                text_[position_ + 1] != 'u') {
              fail("missing low surrogate");
            }
            position_ += 2;
            const auto low = parse_hex4();
            if (low < 0xdc00U || low > 0xdfffU) {
              fail("invalid low surrogate");
            }
            codepoint = 0x10000U + ((codepoint - 0xd800U) << 10U) +
                        (low - 0xdc00U);
          } else if (codepoint >= 0xdc00U && codepoint <= 0xdfffU) {
            fail("unexpected low surrogate");
          }
          append_utf8(output, codepoint);
          break;
        }
        default: fail("unknown escape sequence");
      }
    }
    fail("unterminated string");
  }

  std::int64_t parse_integer() {
    const auto start = position_;
    consume('-');
    if (consume('0')) {
      if (peek() >= '0' && peek() <= '9') {
        fail("leading zero in number");
      }
    } else {
      if (peek() < '1' || peek() > '9') {
        fail("expected digit");
      }
      while (peek() >= '0' && peek() <= '9') {
        ++position_;
      }
    }
    if (peek() == '.' || peek() == 'e' || peek() == 'E') {
      fail("fractional numbers are not supported");
    }
    std::int64_t value = 0;
    const auto result =
        std::from_chars(text_.data() + start, text_.data() + position_, value);
    if (result.ec != std::errc{} || result.ptr != text_.data() + position_) {
      fail("integer is out of range");
    }
    return value;
  }

  std::string_view text_;
  std::size_t position_ = 0;
};

}  // namespace

Value parse(std::string_view text) { return Parser(text).run(); }

std::string escape(std::string_view value) {
  std::string output;
  output.reserve(value.size() + 8);
  static constexpr char kHex[] = "0123456789abcdef";
  for (const unsigned char ch : value) {
    switch (ch) {
      case '"': output += "\\\""; break;
      case '\\': output += "\\\\"; break;
      case '\b': output += "\\b"; break;
      case '\f': output += "\\f"; break;
      case '\n': output += "\\n"; break;
      case '\r': output += "\\r"; break;
      case '\t': output += "\\t"; break;
      default:
        if (ch < 0x20U) {
          output += "\\u00";
          output.push_back(kHex[ch >> 4U]);
          output.push_back(kHex[ch & 0x0fU]);
        } else {
          output.push_back(static_cast<char>(ch));
        }
    }
  }
  return output;
}

std::string quote(std::string_view value) {
  return "\"" + escape(value) + "\"";
}

}  // namespace firmware_verifier::json
