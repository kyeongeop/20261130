#pragma once

#include <cstdint>
#include <map>
#include <memory>
#include <string>
#include <string_view>
#include <variant>
#include <vector>

namespace firmware_verifier::json {

class Value {
 public:
  using Array = std::vector<Value>;
  using Object = std::map<std::string, Value, std::less<>>;

  Value();
  explicit Value(std::nullptr_t);
  explicit Value(bool value);
  explicit Value(std::int64_t value);
  explicit Value(std::string value);
  explicit Value(Array value);
  explicit Value(Object value);

  bool is_null() const;
  bool is_bool() const;
  bool is_integer() const;
  bool is_string() const;
  bool is_array() const;
  bool is_object() const;

  bool as_bool() const;
  std::int64_t as_integer() const;
  const std::string& as_string() const;
  const Array& as_array() const;
  const Object& as_object() const;
  const Value* find(std::string_view key) const;

 private:
  std::variant<std::nullptr_t, bool, std::int64_t, std::string, Array, Object>
      data_;
};

Value parse(std::string_view text);

std::string escape(std::string_view value);
std::string quote(std::string_view value);

}  // namespace firmware_verifier::json
