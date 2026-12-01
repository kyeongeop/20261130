#include "json.h"

#include <cctype>
#include <sstream>

namespace fwctl {

namespace {

void append_indent(std::string& out, int depth) {
  out.append(static_cast<std::size_t>(depth) * 2, ' ');
}

void serialize_value(const JsonValue& value, std::string& out, int depth);

void serialize_object(const JsonValue::Object& object, std::string& out,
                      int depth) {
  if (object.empty()) {
    out += "{}";
    return;
  }
  out += "{\n";
  bool first = true;
  for (const auto& [key, value] : object) {
    if (!first) {
      out += ",\n";
    }
    first = false;
    append_indent(out, depth + 1);
    out += '"';
    out += json_escape(key);
    out += "\": ";
    serialize_value(value, out, depth + 1);
  }
  out += '\n';
  append_indent(out, depth);
  out += '}';
}

void serialize_array(const JsonValue::Array& array, std::string& out,
                     int depth) {
  if (array.empty()) {
    out += "[]";
    return;
  }
  out += "[\n";
  bool first = true;
  for (const auto& value : array) {
    if (!first) {
      out += ",\n";
    }
    first = false;
    append_indent(out, depth + 1);
    serialize_value(value, out, depth + 1);
  }
  out += '\n';
  append_indent(out, depth);
  out += ']';
}

void serialize_value(const JsonValue& value, std::string& out, int depth) {
  switch (value.type()) {
    case JsonValue::Type::Null:
      out += "null";
      break;
    case JsonValue::Type::Boolean:
      out += value.as_boolean() ? "true" : "false";
      break;
    case JsonValue::Type::Integer:
      out += std::to_string(value.as_integer());
      break;
    case JsonValue::Type::String:
      out += '"';
      out += json_escape(value.as_string());
      out += '"';
      break;
    case JsonValue::Type::Array:
      serialize_array(value.as_array(), out, depth);
      break;
    case JsonValue::Type::Object:
      serialize_object(value.as_object(), out, depth);
      break;
  }
}

class Parser {
 public:
  explicit Parser(const std::string& text) : text_(text) {}

  std::optional<JsonValue> parse() {
    skip_ws();
    auto value = parse_value();
    if (!value) {
      return std::nullopt;
    }
    skip_ws();
    if (pos_ != text_.size()) {
      return std::nullopt;
    }
    return value;
  }

 private:
  void skip_ws() {
    while (pos_ < text_.size() &&
           std::isspace(static_cast<unsigned char>(text_[pos_]))) {
      ++pos_;
    }
  }

  bool consume(char expected) {
    skip_ws();
    if (pos_ < text_.size() && text_[pos_] == expected) {
      ++pos_;
      return true;
    }
    return false;
  }

  std::optional<JsonValue> parse_value() {
    skip_ws();
    if (pos_ >= text_.size()) {
      return std::nullopt;
    }
    switch (text_[pos_]) {
      case '{':
        return parse_object();
      case '[':
        return parse_array();
      case '"':
        return parse_string();
      case 't':
      case 'f':
        return parse_boolean();
      case 'n':
        return parse_null();
      default:
        return parse_number();
    }
  }

  std::optional<JsonValue> parse_object() {
    JsonValue object = JsonValue::make_object();
    ++pos_;  // '{'
    skip_ws();
    if (consume('}')) {
      return object;
    }
    while (true) {
      skip_ws();
      auto key = parse_string();
      if (!key || !consume(':')) {
        return std::nullopt;
      }
      auto value = parse_value();
      if (!value) {
        return std::nullopt;
      }
      object[key->as_string()] = std::move(*value);
      skip_ws();
      if (consume(',')) {
        continue;
      }
      if (consume('}')) {
        return object;
      }
      return std::nullopt;
    }
  }

  std::optional<JsonValue> parse_array() {
    JsonValue array = JsonValue::make_array();
    ++pos_;  // '['
    skip_ws();
    if (consume(']')) {
      return array;
    }
    while (true) {
      auto value = parse_value();
      if (!value) {
        return std::nullopt;
      }
      array.push(std::move(*value));
      skip_ws();
      if (consume(',')) {
        continue;
      }
      if (consume(']')) {
        return array;
      }
      return std::nullopt;
    }
  }

  std::optional<JsonValue> parse_string() {
    skip_ws();
    if (pos_ >= text_.size() || text_[pos_] != '"') {
      return std::nullopt;
    }
    ++pos_;
    std::string result;
    while (pos_ < text_.size() && text_[pos_] != '"') {
      char ch = text_[pos_++];
      if (ch == '\\') {
        if (pos_ >= text_.size()) {
          return std::nullopt;
        }
        const char escape = text_[pos_++];
        switch (escape) {
          case '"':
          case '\\':
          case '/':
            result.push_back(escape);
            break;
          case 'b':
            result.push_back('\b');
            break;
          case 'f':
            result.push_back('\f');
            break;
          case 'n':
            result.push_back('\n');
            break;
          case 'r':
            result.push_back('\r');
            break;
          case 't':
            result.push_back('\t');
            break;
          case 'u': {
            if (pos_ + 4 > text_.size()) {
              return std::nullopt;
            }
            const std::string hex = text_.substr(pos_, 4);
            pos_ += 4;
            const unsigned code =
                static_cast<unsigned>(std::stoul(hex, nullptr, 16));
            if (code < 0x80) {
              result.push_back(static_cast<char>(code));
            } else if (code < 0x800) {
              result.push_back(static_cast<char>(0xC0 | (code >> 6)));
              result.push_back(static_cast<char>(0x80 | (code & 0x3F)));
            } else {
              result.push_back(static_cast<char>(0xE0 | (code >> 12)));
              result.push_back(
                  static_cast<char>(0x80 | ((code >> 6) & 0x3F)));
              result.push_back(static_cast<char>(0x80 | (code & 0x3F)));
            }
            break;
          }
          default:
            return std::nullopt;
        }
      } else {
        result.push_back(ch);
      }
    }
    if (pos_ >= text_.size()) {
      return std::nullopt;
    }
    ++pos_;  // closing quote
    return JsonValue(std::move(result));
  }

  std::optional<JsonValue> parse_boolean() {
    if (text_.compare(pos_, 4, "true") == 0) {
      pos_ += 4;
      return JsonValue(true);
    }
    if (text_.compare(pos_, 5, "false") == 0) {
      pos_ += 5;
      return JsonValue(false);
    }
    return std::nullopt;
  }

  std::optional<JsonValue> parse_null() {
    if (text_.compare(pos_, 4, "null") == 0) {
      pos_ += 4;
      return JsonValue();
    }
    return std::nullopt;
  }

  std::optional<JsonValue> parse_number() {
    const std::size_t start = pos_;
    if (text_[pos_] == '-') {
      ++pos_;
    }
    while (pos_ < text_.size() &&
           std::isdigit(static_cast<unsigned char>(text_[pos_]))) {
      ++pos_;
    }
    // Fraction/exponent parts are not emitted by the serializer; skip them
    // gracefully if another tool rewrote the manifest.
    if (pos_ < text_.size() && (text_[pos_] == '.' || text_[pos_] == 'e' ||
                                 text_[pos_] == 'E')) {
      ++pos_;
      if (pos_ < text_.size() &&
          (text_[pos_] == '+' || text_[pos_] == '-')) {
        ++pos_;
      }
      while (pos_ < text_.size() &&
             std::isdigit(static_cast<unsigned char>(text_[pos_]))) {
        ++pos_;
      }
    }
    if (pos_ == start) {
      return std::nullopt;
    }
    try {
      return JsonValue(static_cast<long long>(
          std::stoll(text_.substr(start, pos_ - start))));
    } catch (...) {
      return JsonValue(0LL);
    }
  }

  const std::string& text_;
  std::size_t pos_ = 0;
};

}  // namespace

std::string json_escape(const std::string& text) {
  std::string out;
  out.reserve(text.size() + 2);
  for (char ch : text) {
    switch (ch) {
      case '"':
        out += "\\\"";
        break;
      case '\\':
        out += "\\\\";
        break;
      case '\b':
        out += "\\b";
        break;
      case '\f':
        out += "\\f";
        break;
      case '\n':
        out += "\\n";
        break;
      case '\r':
        out += "\\r";
        break;
      case '\t':
        out += "\\t";
        break;
      default:
        if (static_cast<unsigned char>(ch) < 0x20) {
          static constexpr char kHex[] = "0123456789abcdef";
          out += "\\u00";
          out.push_back(kHex[(static_cast<unsigned char>(ch) >> 4) & 0x0F]);
          out.push_back(kHex[static_cast<unsigned char>(ch) & 0x0F]);
        } else {
          out.push_back(ch);
        }
    }
  }
  return out;
}

std::string json_serialize(const JsonValue& value) {
  std::string out;
  serialize_value(value, out, 0);
  out.push_back('\n');
  return out;
}

std::optional<JsonValue> json_parse(const std::string& text) {
  Parser parser(text);
  return parser.parse();
}

}  // namespace fwctl
