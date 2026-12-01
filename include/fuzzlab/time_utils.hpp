#pragma once

#include <cstdint>
#include <string>

namespace fuzzlab {

[[nodiscard]] std::int64_t now_ns();
[[nodiscard]] std::string format_timestamp_utc(std::int64_t nanoseconds);

}  // namespace fuzzlab
