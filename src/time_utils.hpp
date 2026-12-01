#pragma once

#include <ctime>
#include <optional>
#include <string>
#include <string_view>

namespace firmware_verifier {

std::optional<std::time_t> parse_rfc3339_utc(std::string_view value);
std::string format_rfc3339_utc(std::time_t value);
std::optional<std::time_t> parse_openssl_generalized_time(
    std::string_view value);

}  // namespace firmware_verifier
