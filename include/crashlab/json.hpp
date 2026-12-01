#pragma once

#include <cstdint>
#include <map>
#include <stdexcept>
#include <string>
#include <string_view>
#include <variant>
#include <vector>

namespace crashlab {

class JsonError : public std::runtime_error {
public:
  using std::runtime_error::runtime_error;
};

class Json {
public:
  using Array = std::vector<Json>;
  using Object = std::map<std::string, Json>;

  enum class Type { Null, Bool, Number, String, Array, Object };

  Json() = default;
  Json(std::nullptr_t) {}
  Json(bool value) : value_(value) {}
  Json(double value) : value_(value) {}
  Json(int value) : value_(static_cast<double>(value)) {}
  Json(std::int64_t value) : value_(static_cast<double>(value)) {}
  Json(std::uint64_t value) : value_(static_cast<double>(value)) {}
  Json(const char* value) : value_(std::string(value)) {}
  Json(std::string value) : value_(std::move(value)) {}
  Json(Array value) : value_(std::move(value)) {}
  Json(Object value) : value_(std::move(value)) {}

  static Json parse(std::string_view text);
  std::string dump(int indent = -1) const;

  Type type() const;
  bool isNull() const;
  bool isBool() const;
  bool isNumber() const;
  bool isString() const;
  bool isArray() const;
  bool isObject() const;

  bool asBool(bool fallback = false) const;
  double asNumber(double fallback = 0.0) const;
  std::int64_t asInt(std::int64_t fallback = 0) const;
  const std::string& asString() const;
  std::string stringOr(std::string fallback = {}) const;
  const Array& asArray() const;
  const Object& asObject() const;
  Array& asArray();
  Object& asObject();

  const Json* get(std::string_view key) const;
  Json* get(std::string_view key);
  bool contains(std::string_view key) const;
  Json& operator[](std::string key);
  const Json& operator[](std::string_view key) const;

private:
  using Value = std::variant<std::monostate, bool, double, std::string, Array, Object>;
  Value value_;
};

std::string jsonEscape(std::string_view value);

}  // namespace crashlab
