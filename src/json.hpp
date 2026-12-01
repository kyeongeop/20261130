#pragma once

#include <map>
#include <memory>
#include <optional>
#include <string>
#include <vector>

namespace fw {

// Minimal JSON value: enough for manifests, baselines and reports.
class Json {
public:
  enum class Type { Null, Bool, Number, String, Array, Object };

  using Array = std::vector<Json>;
  using Object = std::map<std::string, Json>;

  Json() : type_(Type::Null) {}
  static Json boolean(bool v);
  static Json number(double v);
  static Json string(std::string v);
  static Json array(Array v);
  static Json object(Object v);

  Type type() const { return type_; }
  bool is_null() const { return type_ == Type::Null; }
  bool is_bool() const { return type_ == Type::Bool; }
  bool is_number() const { return type_ == Type::Number; }
  bool is_string() const { return type_ == Type::String; }
  bool is_array() const { return type_ == Type::Array; }
  bool is_object() const { return type_ == Type::Object; }

  bool as_bool() const { return bool_; }
  double as_number() const { return number_; }
  const std::string& as_string() const { return string_; }
  const Array& as_array() const { return *array_; }
  const Object& as_object() const { return *object_; }

  Array& as_array() { return *array_; }
  Object& as_object() { return *object_; }

  // Returns nullptr when the key is absent or this is not an object.
  const Json* find(const std::string& key) const;

  std::string dump(int indent = 2) const;

  // Throws std::runtime_error on malformed input.
  static Json parse(const std::string& text);

private:
  Type type_;
  bool bool_ = false;
  double number_ = 0.0;
  std::string string_;
  std::shared_ptr<Array> array_;
  std::shared_ptr<Object> object_;

  void dump_to(std::string& out, int indent, int level) const;
};

} // namespace fw
