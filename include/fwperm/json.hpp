#pragma once

#include <cstdint>
#include <map>
#include <string>
#include <variant>
#include <vector>

namespace fwperm::json {

class Value;
using Object = std::map<std::string, Value>;
using Array = std::vector<Value>;

class Value {
public:
    using Storage = std::variant<std::nullptr_t, bool, int64_t, double,
                                 std::string, Array, Object>;

    Value() : data_(nullptr) {}
    Value(std::nullptr_t) : data_(nullptr) {}
    Value(bool v) : data_(v) {}
    Value(int v) : data_(static_cast<int64_t>(v)) {}
    Value(int64_t v) : data_(v) {}
    Value(uint64_t v) : data_(static_cast<int64_t>(v)) {}
    Value(double v) : data_(v) {}
    Value(const char* v) : data_(std::string(v)) {}
    Value(std::string v) : data_(std::move(v)) {}
    Value(Array v) : data_(std::move(v)) {}
    Value(Object v) : data_(std::move(v)) {}

    bool isObject() const { return std::holds_alternative<Object>(data_); }
    bool isArray() const { return std::holds_alternative<Array>(data_); }
    bool isString() const { return std::holds_alternative<std::string>(data_); }
    bool isInt() const { return std::holds_alternative<int64_t>(data_); }
    bool isDouble() const { return std::holds_alternative<double>(data_); }
    bool isBool() const { return std::holds_alternative<bool>(data_); }
    bool isNull() const { return std::holds_alternative<std::nullptr_t>(data_); }

    const std::string& asString() const { return std::get<std::string>(data_); }
    int64_t asInt() const { return std::get<int64_t>(data_); }
    double asDouble() const { return std::get<double>(data_); }
    bool asBool() const { return std::get<bool>(data_); }
    const Array& asArray() const { return std::get<Array>(data_); }
    const Object& asObject() const { return std::get<Object>(data_); }
    Object& asObject() { return std::get<Object>(data_); }

    const Value* find(const std::string& key) const {
        if (!isObject()) return nullptr;
        auto it = asObject().find(key);
        return it == asObject().end() ? nullptr : &it->second;
    }

private:
    Storage data_;
};

std::string escape(const std::string& raw);
std::string serialize(const Value& value);

struct ParseResult {
    bool ok = false;
    std::string error;
    Value value;
};

ParseResult parse(const std::string& text);

}  // namespace fwperm::json
