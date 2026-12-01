#include "fwaudit/json.hpp"

#include "fwaudit/error.hpp"

#include <type_traits>

namespace fwaudit {

Json::Json(std::nullptr_t) : value_(nullptr) {}
Json::Json(bool value) : value_(value) {}
Json::Json(int value) : value_(static_cast<std::int64_t>(value)) {}
Json::Json(std::int64_t value) : value_(value) {}
Json::Json(std::uint64_t value) {
    if (value > static_cast<std::uint64_t>(INT64_MAX)) {
        throw Error("JSON integer is too large");
    }
    value_ = static_cast<std::int64_t>(value);
}
Json::Json(double value) : value_(value) {}
Json::Json(const char* value) : value_(std::string(value)) {}
Json::Json(std::string value) : value_(std::move(value)) {}
Json::Json(Array value) : value_(std::move(value)) {}
Json::Json(Object value) : value_(std::move(value)) {}

bool Json::is_null() const {
    return std::holds_alternative<std::nullptr_t>(value_);
}
bool Json::is_bool() const {
    return std::holds_alternative<bool>(value_);
}
bool Json::is_integer() const {
    return std::holds_alternative<std::int64_t>(value_);
}
bool Json::is_number() const {
    return is_integer() || std::holds_alternative<double>(value_);
}
bool Json::is_string() const {
    return std::holds_alternative<std::string>(value_);
}
bool Json::is_array() const {
    return std::holds_alternative<Array>(value_);
}
bool Json::is_object() const {
    return std::holds_alternative<Object>(value_);
}

bool Json::as_bool() const {
    if (!is_bool()) {
        throw Error("JSON value is not a boolean");
    }
    return std::get<bool>(value_);
}

std::int64_t Json::as_integer() const {
    if (!is_integer()) {
        throw Error("JSON value is not an integer");
    }
    return std::get<std::int64_t>(value_);
}

double Json::as_number() const {
    if (is_integer()) {
        return static_cast<double>(std::get<std::int64_t>(value_));
    }
    if (std::holds_alternative<double>(value_)) {
        return std::get<double>(value_);
    }
    throw Error("JSON value is not a number");
}

const std::string& Json::as_string() const {
    if (!is_string()) {
        throw Error("JSON value is not a string");
    }
    return std::get<std::string>(value_);
}

const Json::Array& Json::as_array() const {
    if (!is_array()) {
        throw Error("JSON value is not an array");
    }
    return std::get<Array>(value_);
}

Json::Array& Json::as_array() {
    if (!is_array()) {
        throw Error("JSON value is not an array");
    }
    return std::get<Array>(value_);
}

const Json::Object& Json::as_object() const {
    if (!is_object()) {
        throw Error("JSON value is not an object");
    }
    return std::get<Object>(value_);
}

Json::Object& Json::as_object() {
    if (!is_object()) {
        throw Error("JSON value is not an object");
    }
    return std::get<Object>(value_);
}

const Json* Json::find(std::string_view key) const {
    if (!is_object()) {
        return nullptr;
    }
    const auto& object = std::get<Object>(value_);
    const auto it = object.find(std::string(key));
    return it == object.end() ? nullptr : &it->second;
}

Json* Json::find(std::string_view key) {
    if (!is_object()) {
        return nullptr;
    }
    auto& object = std::get<Object>(value_);
    const auto it = object.find(std::string(key));
    return it == object.end() ? nullptr : &it->second;
}

const Json& Json::at(std::string_view key) const {
    const Json* value = find(key);
    if (value == nullptr) {
        throw Error("missing JSON field '" + std::string(key) + "'");
    }
    return *value;
}

Json& Json::operator[](const std::string& key) {
    if (is_null()) {
        value_ = Object{};
    }
    if (!is_object()) {
        throw Error("JSON value is not an object");
    }
    return std::get<Object>(value_)[key];
}

Json& Json::operator[](std::string&& key) {
    if (is_null()) {
        value_ = Object{};
    }
    if (!is_object()) {
        throw Error("JSON value is not an object");
    }
    return std::get<Object>(value_)[std::move(key)];
}

Json& Json::operator[](const char* key) {
    return (*this)[std::string(key)];
}

void Json::push(Json value) {
    if (is_null()) {
        value_ = Array{};
    }
    if (!is_array()) {
        throw Error("JSON value is not an array");
    }
    std::get<Array>(value_).push_back(std::move(value));
}

std::size_t Json::size() const {
    if (is_array()) {
        return std::get<Array>(value_).size();
    }
    if (is_object()) {
        return std::get<Object>(value_).size();
    }
    if (is_string()) {
        return std::get<std::string>(value_).size();
    }
    throw Error("JSON scalar value has no size");
}

} // namespace fwaudit
