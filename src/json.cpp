#include "fuzzlab/json.h"

#include <charconv>
#include <cmath>
#include <cstdio>
#include <limits>
#include <sstream>
#include <utility>

namespace fuzzlab::json {
namespace {

[[noreturn]] void throw_type(std::string_view expected) {
    throw TypeError("expected JSON " + std::string(expected));
}

class Parser {
public:
    explicit Parser(std::string_view input) : input_(input) {}

    Value parse_document() {
        skip_space();
        Value result = parse_value(0);
        skip_space();
        if (position_ != input_.size()) {
            fail("trailing characters after JSON value");
        }
        return result;
    }

private:
    static constexpr unsigned max_depth = 512;

    std::string_view input_;
    std::size_t position_{0};

    [[noreturn]] void fail(std::string message) const {
        if (position_ >= input_.size()) {
            message += " at end of input";
        } else {
            message += " at byte " + std::to_string(position_);
        }
        throw ParseError(std::move(message), position_);
    }

    void skip_space() {
        while (position_ < input_.size()) {
            const char ch = input_[position_];
            if (ch != ' ' && ch != '\t' && ch != '\n' && ch != '\r') {
                break;
            }
            ++position_;
        }
    }

    char peek() const {
        return position_ < input_.size() ? input_[position_] : '\0';
    }

    char take() {
        if (position_ >= input_.size()) {
            fail("unexpected end of input");
        }
        return input_[position_++];
    }

    bool consume(char expected) {
        if (peek() == expected) {
            ++position_;
            return true;
        }
        return false;
    }

    void expect(std::string_view literal) {
        if (input_.substr(position_, literal.size()) != literal) {
            fail("expected '" + std::string(literal) + "'");
        }
        position_ += literal.size();
    }

    Value parse_value(unsigned depth) {
        if (depth > max_depth) {
            fail("maximum JSON nesting depth exceeded");
        }
        switch (peek()) {
            case '{':
                return parse_object(depth + 1);
            case '[':
                return parse_array(depth + 1);
            case '"':
                return Value(parse_string());
            case 't':
                expect("true");
                return Value(true);
            case 'f':
                expect("false");
                return Value(false);
            case 'n':
                expect("null");
                return Value();
            default:
                if (peek() == '-' || (peek() >= '0' && peek() <= '9')) {
                    return parse_number();
                }
                fail("expected a JSON value");
        }
    }

    Value parse_object(unsigned depth) {
        consume('{');
        skip_space();
        Value::Object object;
        if (consume('}')) {
            return Value(std::move(object));
        }
        while (true) {
            skip_space();
            if (peek() != '"') {
                fail("expected an object key");
            }
            std::string key = parse_string();
            skip_space();
            if (!consume(':')) {
                fail("expected ':' after object key");
            }
            skip_space();
            Value value = parse_value(depth);
            if (!object.emplace(std::move(key), std::move(value)).second) {
                fail("duplicate object key");
            }
            skip_space();
            if (consume('}')) {
                return Value(std::move(object));
            }
            if (!consume(',')) {
                fail("expected ',' or '}' in object");
            }
        }
    }

    Value parse_array(unsigned depth) {
        consume('[');
        skip_space();
        Value::Array array;
        if (consume(']')) {
            return Value(std::move(array));
        }
        while (true) {
            skip_space();
            array.push_back(parse_value(depth));
            skip_space();
            if (consume(']')) {
                return Value(std::move(array));
            }
            if (!consume(',')) {
                fail("expected ',' or ']' in array");
            }
        }
    }

    std::string parse_string();
    Value parse_number();
    void append_utf8(std::string& output, std::uint32_t codepoint);
};

std::string Parser::parse_string() {
    if (!consume('"')) {
        fail("expected a string");
    }
    std::string result;
    while (true) {
        if (position_ >= input_.size()) {
            fail("unterminated string");
        }
        const auto byte = static_cast<unsigned char>(take());
        if (byte == '"') {
            return result;
        }
        if (byte < 0x20U) {
            fail("unescaped control character in string");
        }
        if (byte != '\\') {
            result.push_back(static_cast<char>(byte));
            continue;
        }

        const char escape = take();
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
                auto read_hex = [this]() {
                    std::uint32_t value = 0;
                    for (int index = 0; index < 4; ++index) {
                        const char digit = take();
                        value <<= 4U;
                        if (digit >= '0' && digit <= '9') {
                            value |= static_cast<std::uint32_t>(digit - '0');
                        } else if (digit >= 'a' && digit <= 'f') {
                            value |= static_cast<std::uint32_t>(digit - 'a' + 10);
                        } else if (digit >= 'A' && digit <= 'F') {
                            value |= static_cast<std::uint32_t>(digit - 'A' + 10);
                        } else {
                            fail("invalid hexadecimal digit in Unicode escape");
                        }
                    }
                    return value;
                };

                std::uint32_t codepoint = read_hex();
                if (codepoint >= 0xD800U && codepoint <= 0xDBFFU) {
                    if (!consume('\\') || !consume('u')) {
                        fail("high surrogate must be followed by a low surrogate");
                    }
                    const std::uint32_t low = read_hex();
                    if (low < 0xDC00U || low > 0xDFFFU) {
                        fail("invalid low surrogate");
                    }
                    codepoint = 0x10000U + ((codepoint - 0xD800U) << 10U) +
                                (low - 0xDC00U);
                } else if (codepoint >= 0xDC00U && codepoint <= 0xDFFFU) {
                    fail("unexpected low surrogate");
                }
                append_utf8(result, codepoint);
                break;
            }
            default:
                fail("invalid string escape");
        }
    }
}

void Parser::append_utf8(std::string& output, std::uint32_t codepoint) {
    if (codepoint <= 0x7FU) {
        output.push_back(static_cast<char>(codepoint));
    } else if (codepoint <= 0x7FFU) {
        output.push_back(static_cast<char>(0xC0U | (codepoint >> 6U)));
        output.push_back(static_cast<char>(0x80U | (codepoint & 0x3FU)));
    } else if (codepoint <= 0xFFFFU) {
        output.push_back(static_cast<char>(0xE0U | (codepoint >> 12U)));
        output.push_back(static_cast<char>(0x80U | ((codepoint >> 6U) & 0x3FU)));
        output.push_back(static_cast<char>(0x80U | (codepoint & 0x3FU)));
    } else if (codepoint <= 0x10FFFFU) {
        output.push_back(static_cast<char>(0xF0U | (codepoint >> 18U)));
        output.push_back(static_cast<char>(0x80U | ((codepoint >> 12U) & 0x3FU)));
        output.push_back(static_cast<char>(0x80U | ((codepoint >> 6U) & 0x3FU)));
        output.push_back(static_cast<char>(0x80U | (codepoint & 0x3FU)));
    } else {
        fail("Unicode code point is out of range");
    }
}

Value Parser::parse_number() {
    const std::size_t start = position_;
    consume('-');
    if (consume('0')) {
        if (peek() >= '0' && peek() <= '9') {
            fail("leading zero in number");
        }
    } else {
        if (peek() < '1' || peek() > '9') {
            fail("expected a digit");
        }
        while (peek() >= '0' && peek() <= '9') {
            ++position_;
        }
    }

    bool integral = true;
    if (consume('.')) {
        integral = false;
        if (peek() < '0' || peek() > '9') {
            fail("expected a digit after decimal point");
        }
        while (peek() >= '0' && peek() <= '9') {
            ++position_;
        }
    }
    if (peek() == 'e' || peek() == 'E') {
        integral = false;
        ++position_;
        if (peek() == '+' || peek() == '-') {
            ++position_;
        }
        if (peek() < '0' || peek() > '9') {
            fail("expected a digit in exponent");
        }
        while (peek() >= '0' && peek() <= '9') {
            ++position_;
        }
    }

    const std::string_view token = input_.substr(start, position_ - start);
    if (integral) {
        std::int64_t value = 0;
        const auto result =
            std::from_chars(token.data(), token.data() + token.size(), value);
        if (result.ec == std::errc{} && result.ptr == token.data() + token.size()) {
            return Value(value);
        }
    }

    double value = 0.0;
    const auto result =
        std::from_chars(token.data(), token.data() + token.size(), value);
    if (result.ec != std::errc{} || result.ptr != token.data() + token.size() ||
        !std::isfinite(value)) {
        fail("number is out of range");
    }
    return Value(value);
}

}  // namespace

ParseError::ParseError(std::string message, std::size_t offset)
    : std::runtime_error(std::move(message)), offset_(offset) {}

bool Value::is_null() const noexcept {
    return std::holds_alternative<std::nullptr_t>(storage_);
}

bool Value::is_bool() const noexcept {
    return std::holds_alternative<bool>(storage_);
}

bool Value::is_integer() const noexcept {
    return std::holds_alternative<std::int64_t>(storage_);
}

bool Value::is_number() const noexcept {
    return is_integer() || std::holds_alternative<double>(storage_);
}

bool Value::is_string() const noexcept {
    return std::holds_alternative<std::string>(storage_);
}

bool Value::is_array() const noexcept {
    return std::holds_alternative<Array>(storage_);
}

bool Value::is_object() const noexcept {
    return std::holds_alternative<Object>(storage_);
}

bool Value::as_bool() const {
    if (!is_bool()) {
        throw_type("boolean");
    }
    return std::get<bool>(storage_);
}

std::int64_t Value::as_integer() const {
    if (!is_integer()) {
        throw_type("integer");
    }
    return std::get<std::int64_t>(storage_);
}

double Value::as_number() const {
    if (is_integer()) {
        return static_cast<double>(std::get<std::int64_t>(storage_));
    }
    if (!std::holds_alternative<double>(storage_)) {
        throw_type("number");
    }
    return std::get<double>(storage_);
}

const std::string& Value::as_string() const {
    if (!is_string()) {
        throw_type("string");
    }
    return std::get<std::string>(storage_);
}

const Value::Array& Value::as_array() const {
    if (!is_array()) {
        throw_type("array");
    }
    return std::get<Array>(storage_);
}

const Value::Object& Value::as_object() const {
    if (!is_object()) {
        throw_type("object");
    }
    return std::get<Object>(storage_);
}

const Value* Value::find(std::string_view key) const noexcept {
    if (!is_object()) {
        return nullptr;
    }
    const auto& object = std::get<Object>(storage_);
    const auto it = object.find(key);
    return it == object.end() ? nullptr : &it->second;
}

const Value& Value::at(std::string_view key) const {
    const Value* value = find(key);
    if (value == nullptr) {
        throw TypeError("missing JSON key '" + std::string(key) + "'");
    }
    return *value;
}

Value parse(std::string_view input) {
    return Parser(input).parse_document();
}

namespace {

void append_indent(std::string& output, int indent, int level) {
    if (indent > 0) {
        output.append(static_cast<std::size_t>(indent * level), ' ');
    }
}

void write_string(std::string& output, std::string_view value) {
    static constexpr char hex[] = "0123456789abcdef";
    output.push_back('"');
    for (const unsigned char byte : value) {
        switch (byte) {
            case '"':
                output.append("\\\"");
                break;
            case '\\':
                output.append("\\\\");
                break;
            case '\b':
                output.append("\\b");
                break;
            case '\f':
                output.append("\\f");
                break;
            case '\n':
                output.append("\\n");
                break;
            case '\r':
                output.append("\\r");
                break;
            case '\t':
                output.append("\\t");
                break;
            default:
                if (byte < 0x20U) {
                    output.append("\\u00");
                    output.push_back(hex[byte >> 4U]);
                    output.push_back(hex[byte & 0x0FU]);
                } else {
                    output.push_back(static_cast<char>(byte));
                }
        }
    }
    output.push_back('"');
}

void write_number(std::string& output, double value) {
    char buffer[64];
    const auto result =
        std::to_chars(buffer, buffer + sizeof(buffer), value, std::chars_format::general,
                      std::numeric_limits<double>::max_digits10);
    if (result.ec != std::errc{}) {
        throw TypeError("could not serialize JSON number");
    }
    output.append(buffer, result.ptr);
}

void write_value(std::string& output, const Value& value, int indent, int level) {
    if (value.is_null()) {
        output.append("null");
    } else if (value.is_bool()) {
        output.append(value.as_bool() ? "true" : "false");
    } else if (value.is_integer()) {
        output.append(std::to_string(value.as_integer()));
    } else if (value.is_number()) {
        write_number(output, value.as_number());
    } else if (value.is_string()) {
        write_string(output, value.as_string());
    } else if (value.is_array()) {
        const auto& array = value.as_array();
        if (array.empty()) {
            output.append("[]");
            return;
        }
        output.push_back('[');
        for (std::size_t index = 0; index < array.size(); ++index) {
            if (index != 0) {
                output.push_back(',');
            }
            if (indent > 0) {
                output.push_back('\n');
                append_indent(output, indent, level + 1);
            }
            write_value(output, array[index], indent, level + 1);
        }
        if (indent > 0) {
            output.push_back('\n');
            append_indent(output, indent, level);
        }
        output.push_back(']');
    } else {
        const auto& object = value.as_object();
        if (object.empty()) {
            output.append("{}");
            return;
        }
        output.push_back('{');
        bool first = true;
        for (const auto& [key, child] : object) {
            if (!first) {
                output.push_back(',');
            }
            first = false;
            if (indent > 0) {
                output.push_back('\n');
                append_indent(output, indent, level + 1);
            }
            write_string(output, key);
            output.push_back(':');
            if (indent > 0) {
                output.push_back(' ');
            }
            write_value(output, child, indent, level + 1);
        }
        if (indent > 0) {
            output.push_back('\n');
            append_indent(output, indent, level);
        }
        output.push_back('}');
    }
}

}  // namespace

std::string serialize(const Value& value, int indent) {
    std::string output;
    write_value(output, value, indent, 0);
    if (indent > 0) {
        output.push_back('\n');
    }
    return output;
}

}  // namespace fuzzlab::json
