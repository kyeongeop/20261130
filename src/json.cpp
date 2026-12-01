#include "json.hpp"

#include <cctype>
#include <cstdio>
#include <stdexcept>

namespace fw {

Json Json::boolean(bool v) { Json j; j.type_ = Type::Bool; j.bool_ = v; return j; }
Json Json::number(double v) { Json j; j.type_ = Type::Number; j.number_ = v; return j; }
Json Json::string(std::string v) { Json j; j.type_ = Type::String; j.string_ = std::move(v); return j; }
Json Json::array(Array v) { Json j; j.type_ = Type::Array; j.array_ = std::make_shared<Array>(std::move(v)); return j; }
Json Json::object(Object v) { Json j; j.type_ = Type::Object; j.object_ = std::make_shared<Object>(std::move(v)); return j; }

const Json* Json::find(const std::string& key) const {
  if (type_ != Type::Object) return nullptr;
  auto it = object_->find(key);
  return it == object_->end() ? nullptr : &it->second;
}

namespace {

void append_escaped(std::string& out, const std::string& s) {
  out += '"';
  for (char c : s) {
    switch (c) {
      case '"': out += "\\\""; break;
      case '\\': out += "\\\\"; break;
      case '\n': out += "\\n"; break;
      case '\r': out += "\\r"; break;
      case '\t': out += "\\t"; break;
      default:
        if (static_cast<unsigned char>(c) < 0x20) {
          char buf[8];
          std::snprintf(buf, sizeof buf, "\\u%04x", c);
          out += buf;
        } else {
          out += c;
        }
    }
  }
  out += '"';
}

void append_indent(std::string& out, int indent, int level) {
  out += '\n';
  out.append(static_cast<size_t>(indent * level), ' ');
}

} // namespace

void Json::dump_to(std::string& out, int indent, int level) const {
  switch (type_) {
    case Type::Null: out += "null"; break;
    case Type::Bool: out += bool_ ? "true" : "false"; break;
    case Type::Number: {
      char buf[32];
      if (number_ == static_cast<long long>(number_))
        std::snprintf(buf, sizeof buf, "%lld", static_cast<long long>(number_));
      else
        std::snprintf(buf, sizeof buf, "%g", number_);
      out += buf;
      break;
    }
    case Type::String: append_escaped(out, string_); break;
    case Type::Array: {
      if (array_->empty()) { out += "[]"; break; }
      out += '[';
      for (size_t i = 0; i < array_->size(); ++i) {
        if (i) out += ',';
        append_indent(out, indent, level + 1);
        (*array_)[i].dump_to(out, indent, level + 1);
      }
      append_indent(out, indent, level);
      out += ']';
      break;
    }
    case Type::Object: {
      if (object_->empty()) { out += "{}"; break; }
      out += '{';
      bool first = true;
      for (const auto& [k, v] : *object_) {
        if (!first) out += ',';
        first = false;
        append_indent(out, indent, level + 1);
        append_escaped(out, k);
        out += ": ";
        v.dump_to(out, indent, level + 1);
      }
      append_indent(out, indent, level);
      out += '}';
      break;
    }
  }
}

std::string Json::dump(int indent) const {
  std::string out;
  dump_to(out, indent, 0);
  out += '\n';
  return out;
}

namespace {

class Parser {
public:
  explicit Parser(const std::string& text) : text_(text) {}

  Json run() {
    skip_ws();
    Json v = parse_value();
    skip_ws();
    if (pos_ != text_.size()) fail("trailing characters after JSON value");
    return v;
  }

private:
  const std::string& text_;
  size_t pos_ = 0;

  [[noreturn]] void fail(const std::string& msg) const {
    throw std::runtime_error("JSON parse error at offset " +
                             std::to_string(pos_) + ": " + msg);
  }

  char peek() const { return pos_ < text_.size() ? text_[pos_] : '\0'; }

  void skip_ws() {
    while (pos_ < text_.size() &&
           std::isspace(static_cast<unsigned char>(text_[pos_])))
      ++pos_;
  }

  void expect(char c) {
    if (peek() != c) fail(std::string("expected '") + c + "'");
    ++pos_;
  }

  void expect_literal(const char* lit) {
    for (const char* p = lit; *p; ++p) {
      if (peek() != *p) fail("invalid literal");
      ++pos_;
    }
  }

  Json parse_value() {
    switch (peek()) {
      case '{': return parse_object();
      case '[': return parse_array();
      case '"': return Json::string(parse_string());
      case 't': expect_literal("true"); return Json::boolean(true);
      case 'f': expect_literal("false"); return Json::boolean(false);
      case 'n': expect_literal("null"); return Json();
      default:
        if (peek() == '-' || std::isdigit(static_cast<unsigned char>(peek())))
          return parse_number();
        fail("unexpected character");
    }
  }

  Json parse_object() {
    expect('{');
    Json::Object obj;
    skip_ws();
    if (peek() == '}') { ++pos_; return Json::object(std::move(obj)); }
    while (true) {
      skip_ws();
      std::string key = parse_string();
      skip_ws();
      expect(':');
      skip_ws();
      obj[std::move(key)] = parse_value();
      skip_ws();
      if (peek() == ',') { ++pos_; continue; }
      expect('}');
      return Json::object(std::move(obj));
    }
  }

  Json parse_array() {
    expect('[');
    Json::Array arr;
    skip_ws();
    if (peek() == ']') { ++pos_; return Json::array(std::move(arr)); }
    while (true) {
      skip_ws();
      arr.push_back(parse_value());
      skip_ws();
      if (peek() == ',') { ++pos_; continue; }
      expect(']');
      return Json::array(std::move(arr));
    }
  }

  std::string parse_string() {
    expect('"');
    std::string out;
    while (true) {
      char c = peek();
      if (c == '\0') fail("unterminated string");
      ++pos_;
      if (c == '"') return out;
      if (c != '\\') { out += c; continue; }
      char esc = peek();
      if (esc == '\0') fail("unterminated escape");
      ++pos_;
      switch (esc) {
        case '"': out += '"'; break;
        case '\\': out += '\\'; break;
        case '/': out += '/'; break;
        case 'b': out += '\b'; break;
        case 'f': out += '\f'; break;
        case 'n': out += '\n'; break;
        case 'r': out += '\r'; break;
        case 't': out += '\t'; break;
        case 'u': {
          unsigned code = 0;
          for (int i = 0; i < 4; ++i) {
            char h = peek();
            if (!std::isxdigit(static_cast<unsigned char>(h)))
              fail("invalid \\u escape");
            ++pos_;
            code = code * 16 + static_cast<unsigned>(
                h <= '9' ? h - '0' : (std::tolower(h) - 'a' + 10));
          }
          if (code < 0x80) {
            out += static_cast<char>(code);
          } else if (code < 0x800) {
            out += static_cast<char>(0xC0 | (code >> 6));
            out += static_cast<char>(0x80 | (code & 0x3F));
          } else if (code >= 0xD800 && code <= 0xDFFF) {
            out += '?';
          } else {
            out += static_cast<char>(0xE0 | (code >> 12));
            out += static_cast<char>(0x80 | ((code >> 6) & 0x3F));
            out += static_cast<char>(0x80 | (code & 0x3F));
          }
          break;
        }
        default: fail("invalid escape");
      }
    }
  }

  Json parse_number() {
    size_t start = pos_;
    if (peek() == '-') ++pos_;
    while (std::isdigit(static_cast<unsigned char>(peek()))) ++pos_;
    if (peek() == '.') {
      ++pos_;
      while (std::isdigit(static_cast<unsigned char>(peek()))) ++pos_;
    }
    if (peek() == 'e' || peek() == 'E') {
      ++pos_;
      if (peek() == '+' || peek() == '-') ++pos_;
      while (std::isdigit(static_cast<unsigned char>(peek()))) ++pos_;
    }
    if (pos_ == start) fail("invalid number");
    return Json::number(std::stod(text_.substr(start, pos_ - start)));
  }
};

} // namespace

Json Json::parse(const std::string& text) { return Parser(text).run(); }

} // namespace fw
