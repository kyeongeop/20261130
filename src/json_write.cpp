#include "fwaudit/json.hpp"

#include "fwaudit/error.hpp"

#include <charconv>
#include <cmath>
#include <cstdint>
#include <iomanip>
#include <sstream>
#include <string>

namespace fwaudit {
namespace {

void write_indent(std::string& output, int depth, int indent) {
    if (indent > 0) {
        output.append(static_cast<std::size_t>(depth * indent), ' ');
    }
}

void write_escaped(std::string& output, const std::string& value) {
    output.push_back('"');
    for (const char c : value) {
        switch (c) {
        case '"': output += "\\\""; break;
        case '\\': output += "\\\\"; break;
        case '\b': output += "\\b"; break;
        case '\f': output += "\\f"; break;
        case '\n': output += "\\n"; break;
        case '\r': output += "\\r"; break;
        case '\t': output += "\\t"; break;
        default:
            if (static_cast<unsigned char>(c) < 0x20U) {
                constexpr char digits[] = "0123456789abcdef";
                const auto byte = static_cast<unsigned char>(c);
                output += "\\u00";
                output.push_back(digits[(byte >> 4U) & 0x0fU]);
                output.push_back(digits[byte & 0x0fU]);
            } else {
                output.push_back(c);
            }
        }
    }
    output.push_back('"');
}

void write_double(std::string& output, double value) {
    if (!std::isfinite(value)) {
        throw Error("cannot serialize a non-finite JSON number");
    }
    char buffer[64];
    const auto result = std::to_chars(buffer, buffer + sizeof(buffer), value,
                                      std::chars_format::general);
    if (result.ec != std::errc{}) {
        throw Error("failed to serialize JSON number");
    }
    output.append(buffer, result.ptr);
}

void write_value(std::string& output, const Json& value, int depth, int indent);

void write_array(std::string& output, const Json::Array& array,
                 int depth, int indent) {
    output.push_back('[');
    if (!array.empty()) {
        output.push_back(indent > 0 ? '\n' : ' ');
        for (std::size_t i = 0; i < array.size(); ++i) {
            if (i != 0) {
                output.push_back(',');
                output.push_back(indent > 0 ? '\n' : ' ');
            }
            write_indent(output, depth + 1, indent);
            write_value(output, array[i], depth + 1, indent);
        }
        if (indent > 0) {
            output.push_back('\n');
            write_indent(output, depth, indent);
        } else {
            output.push_back(' ');
        }
    }
    output.push_back(']');
}

void write_object(std::string& output, const Json::Object& object,
                  int depth, int indent) {
    output.push_back('{');
    if (!object.empty()) {
        output.push_back(indent > 0 ? '\n' : ' ');
        std::size_t index = 0;
        for (const auto& [key, element] : object) {
            if (index++ != 0) {
                output.push_back(',');
                output.push_back(indent > 0 ? '\n' : ' ');
            }
            write_indent(output, depth + 1, indent);
            write_escaped(output, key);
            output += indent > 0 ? ": " : ":";
            write_value(output, element, depth + 1, indent);
        }
        if (indent > 0) {
            output.push_back('\n');
            write_indent(output, depth, indent);
        } else {
            output.push_back(' ');
        }
    }
    output.push_back('}');
}

void write_value(std::string& output, const Json& value, int depth, int indent) {
    if (value.is_null()) {
        output += "null";
    } else if (value.is_bool()) {
        output += value.as_bool() ? "true" : "false";
    } else if (value.is_integer()) {
        output += std::to_string(value.as_integer());
    } else if (value.is_number()) {
        write_double(output, value.as_number());
    } else if (value.is_string()) {
        write_escaped(output, value.as_string());
    } else if (value.is_array()) {
        write_array(output, value.as_array(), depth, indent);
    } else if (value.is_object()) {
        write_object(output, value.as_object(), depth, indent);
    } else {
        throw Error("unknown JSON value type");
    }
}

} // namespace

std::string Json::dump(int indent) const {
    if (indent < 0) {
        throw Error("JSON indentation cannot be negative");
    }
    std::string output;
    write_value(output, *this, 0, indent);
    output.push_back('\n');
    return output;
}

std::string Json::canonical_dump() const {
    std::string output;
    write_value(output, *this, 0, 0);
    return output;
}

} // namespace fwaudit
