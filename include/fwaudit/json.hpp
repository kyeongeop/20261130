#pragma once

#include <cstdint>
#include <map>
#include <stdexcept>
#include <string>
#include <string_view>
#include <variant>
#include <vector>

namespace fwaudit {

class Json {
public:
    using Array = std::vector<Json>;
    using Object = std::map<std::string, Json>;
    using Storage = std::variant<std::nullptr_t, bool, std::int64_t, double,
                                 std::string, Array, Object>;

    Json() = default;
    Json(std::nullptr_t);
    Json(bool value);
    Json(int value);
    Json(std::int64_t value);
    Json(std::uint64_t value);
    Json(double value);
    Json(const char* value);
    Json(std::string value);
    Json(Array value);
    Json(Object value);

    static Json parse(std::string_view text);

    bool is_null() const;
    bool is_bool() const;
    bool is_integer() const;
    bool is_number() const;
    bool is_string() const;
    bool is_array() const;
    bool is_object() const;

    bool as_bool() const;
    std::int64_t as_integer() const;
    double as_number() const;
    const std::string& as_string() const;
    const Array& as_array() const;
    Array& as_array();
    const Object& as_object() const;
    Object& as_object();

    const Json* find(std::string_view key) const;
    Json* find(std::string_view key);
    const Json& at(std::string_view key) const;
    Json& operator[](const std::string& key);
    Json& operator[](std::string&& key);
    Json& operator[](const char* key);

    void push(Json value);
    std::size_t size() const;

    std::string dump(int indent = 2) const;
    std::string canonical_dump() const;

private:
    Storage value_{nullptr};
};

} // namespace fwaudit
