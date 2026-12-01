#include "json.hpp"

#include <cctype>
#include <cmath>
#include <cstdio>
#include <sstream>
#include <stdexcept>

namespace covbudget {

namespace {

class Parser {
public:
    explicit Parser(const std::string& text) : text_(text) {}

    JsonValue parse() {
        skip_ws();
        JsonValue value = parse_value();
        skip_ws();
        if (pos_ != text_.size()) {
            fail("trailing characters after JSON value");
        }
        return value;
    }

private:
    const std::string& text_;
    std::size_t pos_ = 0;

    [[noreturn]] void fail(const std::string& message) {
        throw JsonParseError(message + " at offset " +
                                 std::to_string(pos_),
                             pos_);
    }

    char peek() const {
        if (pos_ >= text_.size()) {
            throw JsonParseError("unexpected end of input", pos_);
        }
        return text_[pos_];
    }

    void skip_ws() {
        while (pos_ < text_.size()) {
            char ch = text_[pos_];
            if (ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r') {
                ++pos_;
            } else {
                break;
            }
        }
    }

    JsonValue parse_value() {
        skip_ws();
        if (pos_ >= text_.size()) fail("expected value");
        switch (text_[pos_]) {
            case '{': return parse_object();
            case '[': return parse_array();
            case '"': return JsonValue(parse_string());
            case 't':
            case 'f': return parse_bool();
            case 'n': return parse_null();
            default: return parse_number();
        }
    }

    bool consume_literal(const char* literal) {
        std::size_t len = std::char_traits<char>::length(literal);
        if (text_.compare(pos_, len, literal) == 0) {
            pos_ += len;
            return true;
        }
        return false;
    }

    JsonValue parse_bool() {
        if (consume_literal("true")) return JsonValue(true);
        if (consume_literal("false")) return JsonValue(false);
        fail("invalid literal");
    }

    JsonValue parse_null() {
        if (consume_literal("null")) return JsonValue(nullptr);
        fail("invalid literal");
    }

    JsonValue parse_object() {
        JsonValue::Object object;
        ++pos_;  // '{'
        skip_ws();
        if (peek() == '}') {
            ++pos_;
            return JsonValue(std::move(object));
        }
        while (true) {
            skip_ws();
            if (peek() != '"') fail("expected string key");
            std::string key = parse_string();
            skip_ws();
            if (peek() != ':') fail("expected ':'");
            ++pos_;
            object.emplace(std::move(key), parse_value());
            skip_ws();
            char separator = peek();
            if (separator == ',') {
                ++pos_;
                continue;
            }
            if (separator == '}') {
                ++pos_;
                return JsonValue(std::move(object));
            }
            fail("expected ',' or '}'");
        }
    }

    JsonValue parse_array() {
        JsonValue::Array array;
        ++pos_;  // '['
        skip_ws();
        if (peek() == ']') {
            ++pos_;
            return JsonValue(std::move(array));
        }
        while (true) {
            array.push_back(parse_value());
            skip_ws();
            char separator = peek();
            if (separator == ',') {
                ++pos_;
                continue;
            }
            if (separator == ']') {
                ++pos_;
                return JsonValue(std::move(array));
            }
            fail("expected ',' or ']'");
        }
    }

    std::string parse_string() {
        ++pos_;  // opening quote
        std::string result;
        while (true) {
            if (pos_ >= text_.size()) fail("unterminated string");
            char ch = text_[pos_++];
            if (ch == '"') return result;
            if (ch == '\\') {
                if (pos_ >= text_.size()) fail("bad escape");
                char escaped = text_[pos_++];
                switch (escaped) {
                    case '"': result.push_back('"'); break;
                    case '\\': result.push_back('\\'); break;
                    case '/': result.push_back('/'); break;
                    case 'b': result.push_back('\b'); break;
                    case 'f': result.push_back('\f'); break;
                    case 'n': result.push_back('\n'); break;
                    case 'r': result.push_back('\r'); break;
                    case 't': result.push_back('\t'); break;
                    case 'u': result.append(parse_unicode_escape()); break;
                    default: fail("unknown escape sequence");
                }
            } else if (static_cast<unsigned char>(ch) < 0x20) {
                fail("unescaped control character");
            } else {
                result.push_back(ch);
            }
        }
    }

    std::string parse_unicode_escape() {
        unsigned code = 0;
        for (int i = 0; i < 4; ++i) {
            if (pos_ >= text_.size()) fail("bad unicode escape");
            char hex = text_[pos_++];
            code <<= 4;
            if (hex >= '0' && hex <= '9') code |= static_cast<unsigned>(hex - '0');
            else if (hex >= 'a' && hex <= 'f') code |= static_cast<unsigned>(hex - 'a' + 10);
            else if (hex >= 'A' && hex <= 'F') code |= static_cast<unsigned>(hex - 'A' + 10);
            else fail("bad hex digit");
        }
        std::string utf8;
        auto append_codepoint = [&](unsigned cp) {
            if (cp < 0x80) {
                utf8.push_back(static_cast<char>(cp));
            } else if (cp < 0x800) {
                utf8.push_back(static_cast<char>(0xC0 | (cp >> 6)));
                utf8.push_back(static_cast<char>(0x80 | (cp & 0x3F)));
            } else {
                utf8.push_back(static_cast<char>(0xE0 | (cp >> 12)));
                utf8.push_back(static_cast<char>(0x80 | ((cp >> 6) & 0x3F)));
                utf8.push_back(static_cast<char>(0x80 | (cp & 0x3F)));
            }
        };
        if (code >= 0xD800 && code <= 0xDBFF) {
            if (text_.compare(pos_, 2, "\\u") != 0) fail("expected surrogate pair");
            pos_ += 2;
            unsigned low = 0;
            for (int i = 0; i < 4; ++i) {
                char hex = text_[pos_++];
                low <<= 4;
                if (hex >= '0' && hex <= '9') low |= static_cast<unsigned>(hex - '0');
                else if (hex >= 'a' && hex <= 'f') low |= static_cast<unsigned>(hex - 'a' + 10);
                else if (hex >= 'A' && hex <= 'F') low |= static_cast<unsigned>(hex - 'A' + 10);
                else fail("bad hex digit");
            }
            if (low < 0xDC00 || low > 0xDFFF) fail("bad low surrogate");
            code = 0x10000 + ((code - 0xD800) << 10) + (low - 0xDC00);
        }
        append_codepoint(code);
        return utf8;
    }

    JsonValue parse_number() {
        std::size_t start = pos_;
        bool is_real = false;
        if (peek() == '-') ++pos_;
        while (pos_ < text_.size()) {
            char ch = text_[pos_];
            if (std::isdigit(static_cast<unsigned char>(ch))) {
                ++pos_;
            } else if (ch == '.' || ch == 'e' || ch == 'E' || ch == '+' ||
                       ch == '-') {
                is_real = true;
                ++pos_;
            } else {
                break;
            }
        }
        std::string token = text_.substr(start, pos_ - start);
        if (token.empty() || token == "-") fail("invalid number");
        try {
            if (is_real) return JsonValue(std::stod(token));
            return JsonValue(static_cast<std::int64_t>(std::stoll(token)));
        } catch (const std::exception&) {
            fail("number out of range");
        }
    }
};

}  // namespace

JsonValue json_parse(const std::string& text) {
    Parser parser(text);
    return parser.parse();
}

namespace {

void dump_string(std::string& out, const std::string& value) {
    out.push_back('"');
    for (char raw : value) {
        unsigned char ch = static_cast<unsigned char>(raw);
        switch (ch) {
            case '"': out += "\\\""; break;
            case '\\': out += "\\\\"; break;
            case '\b': out += "\\b"; break;
            case '\f': out += "\\f"; break;
            case '\n': out += "\\n"; break;
            case '\r': out += "\\r"; break;
            case '\t': out += "\\t"; break;
            default:
                if (ch < 0x20) {
                    char buffer[8];
                    std::snprintf(buffer, sizeof(buffer), "\\u%04x", ch);
                    out += buffer;
                } else {
                    out.push_back(static_cast<char>(ch));
                }
        }
    }
    out.push_back('"');
}

void dump_value(std::string& out, const JsonValue& value, int indent,
                int indent_step) {
    if (value.is_null()) {
        out += "null";
    } else if (value.is_bool()) {
        out += value.as_bool() ? "true" : "false";
    } else if (value.is_integer()) {
        out += std::to_string(value.as_integer());
    } else if (value.is_number()) {
        char buffer[40];
        std::snprintf(buffer, sizeof(buffer), "%.17g", value.as_double());
        out += buffer;
    } else if (value.is_string()) {
        dump_string(out, value.as_string());
    } else if (value.is_array()) {
        const auto& array = value.as_array();
        if (array.empty()) {
            out += "[]";
            return;
        }
        out.push_back('[');
        int child_indent = indent + indent_step;
        for (std::size_t i = 0; i < array.size(); ++i) {
            if (indent_step > 0) {
                out.push_back('\n');
                out.append(child_indent, ' ');
            }
            dump_value(out, array[i], child_indent, indent_step);
            if (i + 1 < array.size()) out.push_back(',');
        }
        if (indent_step > 0) {
            out.push_back('\n');
            out.append(indent, ' ');
        }
        out.push_back(']');
    } else {
        const auto& object = value.as_object();
        if (object.empty()) {
            out += "{}";
            return;
        }
        out.push_back('{');
        int child_indent = indent + indent_step;
        std::size_t index = 0;
        for (const auto& [key, child] : object) {
            if (indent_step > 0) {
                out.push_back('\n');
                out.append(child_indent, ' ');
            }
            dump_string(out, key);
            out += indent_step > 0 ? ": " : ":";
            dump_value(out, child, child_indent, indent_step);
            if (++index < object.size()) out.push_back(',');
        }
        if (indent_step > 0) {
            out.push_back('\n');
            out.append(indent, ' ');
        }
        out.push_back('}');
    }
}

}  // namespace

bool JsonValue::is_null() const noexcept {
    return std::holds_alternative<std::nullptr_t>(data_);
}
bool JsonValue::is_object() const noexcept {
    return std::holds_alternative<Object>(data_);
}
bool JsonValue::is_array() const noexcept {
    return std::holds_alternative<Array>(data_);
}
bool JsonValue::is_string() const noexcept {
    return std::holds_alternative<std::string>(data_);
}
bool JsonValue::is_integer() const noexcept {
    return std::holds_alternative<std::int64_t>(data_);
}
bool JsonValue::is_number() const noexcept {
    return is_integer() || std::holds_alternative<double>(data_);
}
bool JsonValue::is_bool() const noexcept {
    return std::holds_alternative<bool>(data_);
}

const JsonValue::Object& JsonValue::as_object() const {
    if (!is_object()) throw std::runtime_error("JSON value is not an object");
    return std::get<Object>(data_);
}
const JsonValue::Array& JsonValue::as_array() const {
    if (!is_array()) throw std::runtime_error("JSON value is not an array");
    return std::get<Array>(data_);
}
const std::string& JsonValue::as_string() const {
    if (!is_string()) throw std::runtime_error("JSON value is not a string");
    return std::get<std::string>(data_);
}
std::int64_t JsonValue::as_integer() const {
    if (is_integer()) return std::get<std::int64_t>(data_);
    if (is_number()) return static_cast<std::int64_t>(as_double());
    throw std::runtime_error("JSON value is not a number");
}
double JsonValue::as_double() const {
    if (std::holds_alternative<double>(data_)) return std::get<double>(data_);
    if (is_integer())
        return static_cast<double>(std::get<std::int64_t>(data_));
    throw std::runtime_error("JSON value is not a number");
}
bool JsonValue::as_bool() const {
    if (!is_bool()) throw std::runtime_error("JSON value is not a bool");
    return std::get<bool>(data_);
}

JsonValue::Object& JsonValue::as_object() {
    if (!is_object()) throw std::runtime_error("JSON value is not an object");
    return std::get<Object>(data_);
}

const JsonValue* JsonValue::find(const std::string& key) const {
    if (!is_object()) return nullptr;
    auto it = std::get<Object>(data_).find(key);
    return it == std::get<Object>(data_).end() ? nullptr : &it->second;
}

bool JsonValue::contains(const std::string& key) const {
    const JsonValue* value = find(key);
    return value != nullptr && !value->is_null();
}

std::string JsonValue::dump(int indent_step) const {
    std::string output;
    dump_value(output, *this, 0, indent_step > 0 ? indent_step : 0);
    output.push_back('\n');
    return output;
}

}  // namespace covbudget
