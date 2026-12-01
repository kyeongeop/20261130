#pragma once

#include <cstdint>
#include <map>
#include <optional>
#include <string>
#include <variant>
#include <vector>

namespace covbudget {

// Small, dependency-free JSON value.
//
// The fuzzing lab only needs object/array/string/integer/bool/null data, so
// this intentionally covers that subset rather than pulling in an external
// library. Integers are stored as int64_t; doubles are retained for fields
// such as exec/s.
class JsonValue {
public:
    using Object = std::map<std::string, JsonValue>;
    using Array = std::vector<JsonValue>;
    using Storage =
        std::variant<std::nullptr_t, bool, std::int64_t, double,
                     std::string, Array, Object>;

    JsonValue() = default;
    JsonValue(std::nullptr_t) {}
    JsonValue(bool value) : data_(value) {}
    JsonValue(int value) : data_(static_cast<std::int64_t>(value)) {}
    JsonValue(std::int64_t value) : data_(value) {}
    JsonValue(std::uint64_t value)
        : data_(static_cast<std::int64_t>(value)) {}
    JsonValue(double value) : data_(value) {}
    JsonValue(const char* value) : data_(std::string(value)) {}
    JsonValue(std::string value) : data_(std::move(value)) {}
    JsonValue(Array value) : data_(std::move(value)) {}
    JsonValue(Object value) : data_(std::move(value)) {}

    bool is_null() const noexcept;
    bool is_object() const noexcept;
    bool is_array() const noexcept;
    bool is_string() const noexcept;
    bool is_integer() const noexcept;
    bool is_number() const noexcept;
    bool is_bool() const noexcept;

    const Object& as_object() const;
    const Array& as_array() const;
    const std::string& as_string() const;
    std::int64_t as_integer() const;
    double as_double() const;
    bool as_bool() const;

    Object& as_object();

    // Object helpers. Missing keys return a null value; the const finders
    // throw std::out_of_range only when an existing value has the wrong type.
    const JsonValue* find(const std::string& key) const;
    bool contains(const std::string& key) const;

    // Serialize with stable key ordering (Object is an ordered map), either
    // compact or pretty-printed for human-edited checkpoints.
    std::string dump(int indent_step = 0) const;

private:
    Storage data_{nullptr};
};

struct JsonParseError : public std::exception {
    std::string message;
    std::size_t offset;
    JsonParseError(std::string msg, std::size_t pos)
        : message(std::move(msg)), offset(pos) {}
    const char* what() const noexcept override { return message.c_str(); }
};

JsonValue json_parse(const std::string& text);

}  // namespace covbudget
