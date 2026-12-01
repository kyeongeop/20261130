#include "fwaudit/json.hpp"

#include "fwaudit/error.hpp"

#include <charconv>
#include <cmath>
#include <cstdint>
#include <limits>
#include <string>
#include <string_view>

namespace fwaudit {
namespace {

class Parser {
public:
    explicit Parser(std::string_view text) : text_(text) {}

    Json parse_document() {
        skip_space();
        Json value = parse_value(0);
        skip_space();
        if (position_ != text_.size()) {
            fail("unexpected data after JSON document");
        }
        return value;
    }

private:
    [[noreturn]] void fail(const std::string& message) const {
        throw Error("JSON parse error at byte " + std::to_string(position_) +
                    ": " + message);
    }

    char peek() const {
        return position_ < text_.size() ? text_[position_] : '\0';
    }

    char take() {
        if (position_ >= text_.size()) {
            fail("unexpected end of JSON document");
        }
        return text_[position_++];
    }

    void expect(char wanted) {
        if (take() != wanted) {
            fail(std::string("expected '") + wanted + "'");
        }
    }

    void skip_space() {
        while (position_ < text_.size()) {
            const char c = text_[position_];
            if (c != ' ' && c != '\t' && c != '\n' && c != '\r') {
                break;
            }
            ++position_;
        }
    }

    void consume_word(std::string_view word) {
        if (text_.substr(position_, word.size()) != word) {
            fail("invalid JSON literal");
        }
        position_ += word.size();
    }

    Json parse_value(int depth) {
        if (depth > 128) {
            fail("JSON nesting is too deep");
        }
        if (position_ >= text_.size()) {
            fail("expected a JSON value");
        }
        switch (peek()) {
        case '{':
            return parse_object(depth);
        case '[':
            return parse_array(depth);
        case '"':
            return Json(parse_string());
        case 't':
            consume_word("true");
            return Json(true);
        case 'f':
            consume_word("false");
            return Json(false);
        case 'n':
            consume_word("null");
            return Json(nullptr);
        default:
            if (peek() == '-' || (peek() >= '0' && peek() <= '9')) {
                return parse_number();
            }
            fail("expected a JSON value");
        }
    }

    Json parse_object(int depth) {
        expect('{');
        skip_space();
        Json::Object object;
        if (peek() == '}') {
            ++position_;
            return Json(std::move(object));
        }
        while (true) {
            if (peek() != '"') {
                fail("object key must be a string");
            }
            std::string key = parse_string();
            skip_space();
            expect(':');
            skip_space();
            auto [it, inserted] = object.emplace(std::move(key),
                                                 parse_value(depth + 1));
            if (!inserted) {
                fail("duplicate object key");
            }
            skip_space();
            const char next = take();
            if (next == '}') {
                break;
            }
            if (next != ',') {
                fail("expected ',' or '}' in object");
            }
            skip_space();
        }
        return Json(std::move(object));
    }

    Json parse_array(int depth) {
        expect('[');
        skip_space();
        Json::Array array;
        if (peek() == ']') {
            ++position_;
            return Json(std::move(array));
        }
        while (true) {
            array.push_back(parse_value(depth + 1));
            skip_space();
            const char next = take();
            if (next == ']') {
                break;
            }
            if (next != ',') {
                fail("expected ',' or ']' in array");
            }
            skip_space();
        }
        return Json(std::move(array));
    }

    unsigned parse_hex4() {
        unsigned value = 0;
        for (int i = 0; i < 4; ++i) {
            const char c = take();
            value <<= 4U;
            if (c >= '0' && c <= '9') {
                value += static_cast<unsigned>(c - '0');
            } else if (c >= 'a' && c <= 'f') {
                value += static_cast<unsigned>(c - 'a' + 10);
            } else if (c >= 'A' && c <= 'F') {
                value += static_cast<unsigned>(c - 'A' + 10);
            } else {
                fail("invalid hexadecimal escape");
            }
        }
        return value;
    }

    static void append_utf8(std::string& output, unsigned code_point) {
        if (code_point <= 0x7fU) {
            output.push_back(static_cast<char>(code_point));
        } else if (code_point <= 0x7ffU) {
            output.push_back(static_cast<char>(0xc0U | (code_point >> 6U)));
            output.push_back(static_cast<char>(0x80U | (code_point & 0x3fU)));
        } else if (code_point <= 0xffffU) {
            output.push_back(static_cast<char>(0xe0U | (code_point >> 12U)));
            output.push_back(static_cast<char>(0x80U | ((code_point >> 6U) & 0x3fU)));
            output.push_back(static_cast<char>(0x80U | (code_point & 0x3fU)));
        } else {
            output.push_back(static_cast<char>(0xf0U | (code_point >> 18U)));
            output.push_back(static_cast<char>(0x80U | ((code_point >> 12U) & 0x3fU)));
            output.push_back(static_cast<char>(0x80U | ((code_point >> 6U) & 0x3fU)));
            output.push_back(static_cast<char>(0x80U | (code_point & 0x3fU)));
        }
    }

    std::string parse_string() {
        expect('"');
        std::string output;
        while (true) {
            const char c = take();
            if (c == '"') {
                return output;
            }
            if (static_cast<unsigned char>(c) < 0x20U) {
                fail("unescaped control character in string");
            }
            if (c != '\\') {
                output.push_back(c);
                continue;
            }
            switch (take()) {
            case '"': output.push_back('"'); break;
            case '\\': output.push_back('\\'); break;
            case '/': output.push_back('/'); break;
            case 'b': output.push_back('\b'); break;
            case 'f': output.push_back('\f'); break;
            case 'n': output.push_back('\n'); break;
            case 'r': output.push_back('\r'); break;
            case 't': output.push_back('\t'); break;
            case 'u': {
                unsigned code_point = parse_hex4();
                if (code_point >= 0xd800U && code_point <= 0xdbffU) {
                    if (take() != '\\' || take() != 'u') {
                        fail("high surrogate without low surrogate");
                    }
                    const unsigned low = parse_hex4();
                    if (low < 0xdc00U || low > 0xdfffU) {
                        fail("invalid low surrogate");
                    }
                    code_point = 0x10000U + ((code_point - 0xd800U) << 10U) +
                                 (low - 0xdc00U);
                } else if (code_point >= 0xdc00U && code_point <= 0xdfffU) {
                    fail("unexpected low surrogate");
                }
                append_utf8(output, code_point);
                break;
            }
            default:
                fail("invalid string escape");
            }
        }
    }

    Json parse_number() {
        const std::size_t start = position_;
        if (peek() == '-') {
            ++position_;
        }
        if (peek() == '0') {
            ++position_;
        } else if (peek() >= '1' && peek() <= '9') {
            while (peek() >= '0' && peek() <= '9') {
                ++position_;
            }
        } else {
            fail("invalid JSON number");
        }
        bool floating = false;
        if (peek() == '.') {
            floating = true;
            ++position_;
            if (peek() < '0' || peek() > '9') {
                fail("fraction requires a digit");
            }
            while (peek() >= '0' && peek() <= '9') {
                ++position_;
            }
        }
        if (peek() == 'e' || peek() == 'E') {
            floating = true;
            ++position_;
            if (peek() == '+' || peek() == '-') {
                ++position_;
            }
            if (peek() < '0' || peek() > '9') {
                fail("exponent requires a digit");
            }
            while (peek() >= '0' && peek() <= '9') {
                ++position_;
            }
        }

        const std::string_view token = text_.substr(start, position_ - start);
        if (!floating) {
            std::int64_t integer = 0;
            const auto result = std::from_chars(token.data(),
                                                token.data() + token.size(),
                                                integer);
            if (result.ec == std::errc{} &&
                result.ptr == token.data() + token.size()) {
                return Json(integer);
            }
        }
        double number = 0;
        const auto result = std::from_chars(token.data(),
                                            token.data() + token.size(),
                                            number);
        if (result.ec != std::errc{} ||
            result.ptr != token.data() + token.size() ||
            !std::isfinite(number)) {
            fail("JSON number is out of range");
        }
        return Json(number);
    }

    std::string_view text_;
    std::size_t position_ = 0;
};

} // namespace

Json Json::parse(std::string_view text) {
    return Parser(text).parse_document();
}

} // namespace fwaudit
