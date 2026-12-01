#include "fwperm/json.hpp"

#include <cmath>
#include <cstdio>
#include <sstream>

namespace fwperm::json {

std::string escape(const std::string& raw) {
    std::string out;
    out.reserve(raw.size() + 2);
    for (unsigned char c : raw) {
        switch (c) {
            case '"': out += "\\\""; break;
            case '\\': out += "\\\\"; break;
            case '\b': out += "\\b"; break;
            case '\f': out += "\\f"; break;
            case '\n': out += "\\n"; break;
            case '\r': out += "\\r"; break;
            case '\t': out += "\\t"; break;
            default:
                if (c < 0x20) {
                    char buf[8];
                    std::snprintf(buf, sizeof(buf), "\\u%04x", c);
                    out += buf;
                } else {
                    out += static_cast<char>(c);
                }
        }
    }
    return out;
}

static void write(const Value& value, std::string& out) {
    if (value.isNull()) {
        out += "null";
    } else if (value.isBool()) {
        out += value.asBool() ? "true" : "false";
    } else if (value.isInt()) {
        out += std::to_string(value.asInt());
    } else if (value.isDouble()) {
        std::ostringstream ss;
        ss << value.asDouble();
        out += ss.str();
    } else if (value.isString()) {
        out += '"';
        out += escape(value.asString());
        out += '"';
    } else if (value.isArray()) {
        out += '[';
        bool first = true;
        for (const auto& item : value.asArray()) {
            if (!first) out += ',';
            first = false;
            write(item, out);
        }
        out += ']';
    } else {
        out += '{';
        bool first = true;
        for (const auto& [key, item] : value.asObject()) {
            if (!first) out += ',';
            first = false;
            out += '"';
            out += escape(key);
            out += "\":";
            write(item, out);
        }
        out += '}';
    }
}

std::string serialize(const Value& value) {
    std::string out;
    write(value, out);
    return out;
}

class Parser {
public:
    explicit Parser(const std::string& text) : text_(text) {}

    ParseResult run() {
        ParseResult result;
        skipWhitespace();
        Value value = parseValue();
        if (!error_.empty()) {
            result.error = error_;
            return result;
        }
        skipWhitespace();
        if (pos_ != text_.size()) {
            result.error = "trailing characters at offset " + std::to_string(pos_);
            return result;
        }
        result.ok = true;
        result.value = std::move(value);
        return result;
    }

private:
    const std::string& text_;
    size_t pos_ = 0;
    std::string error_;

    char peek() const { return pos_ < text_.size() ? text_[pos_] : '\0'; }

    void skipWhitespace() {
        while (pos_ < text_.size() &&
               (text_[pos_] == ' ' || text_[pos_] == '\t' ||
                text_[pos_] == '\n' || text_[pos_] == '\r')) {
            ++pos_;
        }
    }

    bool consume(char c) {
        if (peek() == c) {
            ++pos_;
            return true;
        }
        return false;
    }

    void fail(const std::string& message) {
        if (error_.empty()) {
            error_ = message + " at offset " + std::to_string(pos_);
        }
    }

    Value parseValue() {
        if (!error_.empty()) return {};
        skipWhitespace();
        char c = peek();
        if (c == '{') return parseObject();
        if (c == '[') return parseArray();
        if (c == '"') return parseString();
        if (c == 't' || c == 'f') return parseBool();
        if (c == 'n') return parseNull();
        if (c == '-' || (c >= '0' && c <= '9')) return parseNumber();
        fail("unexpected character");
        return {};
    }

    Value parseObject() {
        Object object;
        ++pos_;
        skipWhitespace();
        if (consume('}')) return Value(std::move(object));
        while (true) {
            skipWhitespace();
            if (peek() != '"') {
                fail("expected string key");
                return {};
            }
            std::string key = parseString().asString();
            if (!error_.empty()) return {};
            skipWhitespace();
            if (!consume(':')) {
                fail("expected ':'");
                return {};
            }
            Value child = parseValue();
            if (!error_.empty()) return {};
            object.emplace(std::move(key), std::move(child));
            skipWhitespace();
            if (consume(',')) continue;
            if (consume('}')) break;
            fail("expected ',' or '}'");
            return {};
        }
        return Value(std::move(object));
    }

    Value parseArray() {
        Array array;
        ++pos_;
        skipWhitespace();
        if (consume(']')) return Value(std::move(array));
        while (true) {
            Value child = parseValue();
            if (!error_.empty()) return {};
            array.push_back(std::move(child));
            skipWhitespace();
            if (consume(',')) continue;
            if (consume(']')) break;
            fail("expected ',' or ']'");
            return {};
        }
        return Value(std::move(array));
    }

    Value parseString() {
        std::string out;
        ++pos_;
        while (pos_ < text_.size()) {
            char c = text_[pos_++];
            if (c == '"') return Value(std::move(out));
            if (c == '\\') {
                if (pos_ >= text_.size()) break;
                char esc = text_[pos_++];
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
                        if (pos_ + 4 > text_.size()) {
                            fail("bad unicode escape");
                            return {};
                        }
                        unsigned int code = 0;
                        for (int i = 0; i < 4; ++i) {
                            char hex = text_[pos_++];
                            code <<= 4;
                            if (hex >= '0' && hex <= '9') code += hex - '0';
                            else if (hex >= 'a' && hex <= 'f') code += hex - 'a' + 10;
                            else if (hex >= 'A' && hex <= 'F') code += hex - 'A' + 10;
                            else {
                                fail("bad hex digit");
                                return {};
                            }
                        }
                        if (code < 0x80) {
                            out += static_cast<char>(code);
                        } else if (code < 0x800) {
                            out += static_cast<char>(0xC0 | (code >> 6));
                            out += static_cast<char>(0x80 | (code & 0x3F));
                        } else {
                            out += static_cast<char>(0xE0 | (code >> 12));
                            out += static_cast<char>(0x80 | ((code >> 6) & 0x3F));
                            out += static_cast<char>(0x80 | (code & 0x3F));
                        }
                        break;
                    }
                    default:
                        fail("bad escape sequence");
                        return {};
                }
            } else {
                out += c;
            }
        }
        fail("unterminated string");
        return {};
    }

    Value parseBool() {
        if (text_.compare(pos_, 4, "true") == 0) {
            pos_ += 4;
            return Value(true);
        }
        if (text_.compare(pos_, 5, "false") == 0) {
            pos_ += 5;
            return Value(false);
        }
        fail("invalid literal");
        return {};
    }

    Value parseNull() {
        if (text_.compare(pos_, 4, "null") == 0) {
            pos_ += 4;
            return Value(nullptr);
        }
        fail("invalid literal");
        return {};
    }

    Value parseNumber() {
        size_t start = pos_;
        if (peek() == '-') ++pos_;
        while (peek() >= '0' && peek() <= '9') ++pos_;
        bool is_double = false;
        if (peek() == '.') {
            is_double = true;
            ++pos_;
            while (peek() >= '0' && peek() <= '9') ++pos_;
        }
        if (peek() == 'e' || peek() == 'E') {
            is_double = true;
            ++pos_;
            if (peek() == '+' || peek() == '-') ++pos_;
            while (peek() >= '0' && peek() <= '9') ++pos_;
        }
        std::string token = text_.substr(start, pos_ - start);
        try {
            if (is_double) return Value(std::stod(token));
            return Value(static_cast<int64_t>(std::stoll(token)));
        } catch (...) {
            fail("invalid number");
            return {};
        }
    }
};

ParseResult parse(const std::string& text) {
    Parser parser(text);
    return parser.run();
}

}  // namespace fwperm::json
