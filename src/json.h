#pragma once

#include <cstdint>
#include <map>
#include <optional>
#include <string>
#include <vector>

namespace fwctl {

// Small recursive JSON value. Covers exactly what manifests need:
// objects, arrays, strings, booleans, integers and null.
class JsonValue {
 public:
  enum class Type { Null, Boolean, Integer, String, Array, Object };

  using Array = std::vector<JsonValue>;
  using Object = std::map<std::string, JsonValue>;

  JsonValue() = default;
  static JsonValue make_object() {
    JsonValue value;
    value.type_ = Type::Object;
    return value;
  }
  static JsonValue make_array() {
    JsonValue value;
    value.type_ = Type::Array;
    return value;
  }
  JsonValue(const char* text) : type_(Type::String), string_(text) {}
  JsonValue(std::string text) : type_(Type::String), string_(std::move(text)) {}
  JsonValue(bool flag) : type_(Type::Boolean), boolean_(flag) {}
  JsonValue(long long number) : type_(Type::Integer), integer_(number) {}
  JsonValue(int number) : type_(Type::Integer), integer_(number) {}
  JsonValue(std::size_t number)
      : type_(Type::Integer), integer_(static_cast<long long>(number)) {}

  Type type() const { return type_; }
  bool is_object() const { return type_ == Type::Object; }
  bool is_array() const { return type_ == Type::Array; }

  Object& as_object() { return object_; }
  const Object& as_object() const { return object_; }
  Array& as_array() { return array_; }
  const Array& as_array() const { return array_; }
  const std::string& as_string() const { return string_; }
  long long as_integer() const { return integer_; }
  bool as_boolean() const { return boolean_; }

  bool contains(const std::string& key) const {
    return type_ == Type::Object && object_.count(key) > 0;
  }
  const JsonValue& at(const std::string& key) const { return object_.at(key); }
  JsonValue& operator[](const std::string& key) {
    if (type_ != Type::Object) {
      type_ = Type::Object;
    }
    return object_[key];
  }

  void push(JsonValue value) {
    if (type_ != Type::Array) {
      type_ = Type::Array;
    }
    array_.push_back(std::move(value));
  }

 private:
  Type type_ = Type::Null;
  Object object_;
  Array array_;
  std::string string_;
  long long integer_ = 0;
  bool boolean_ = false;
};

std::string json_escape(const std::string& text);
std::string json_serialize(const JsonValue& value);

// Parses a JSON document; returns nullopt on malformed input.
std::optional<JsonValue> json_parse(const std::string& text);

}  // namespace fwctl
