#include "fuzzlab/time_utils.hpp"

#include <chrono>
#include <cstdio>
#include <ctime>

namespace fuzzlab {

std::int64_t now_ns() {
    return std::chrono::duration_cast<std::chrono::nanoseconds>(
               std::chrono::system_clock::now().time_since_epoch())
        .count();
}

std::string format_timestamp_utc(std::int64_t nanoseconds) {
    constexpr std::int64_t kNsPerSecond = 1'000'000'000;
    std::int64_t seconds = nanoseconds / kNsPerSecond;
    std::int64_t remainder = nanoseconds % kNsPerSecond;
    if (remainder < 0) {
        remainder += kNsPerSecond;
        --seconds;
    }

    const auto value = static_cast<std::time_t>(seconds);
    std::tm utc{};
#if defined(_WIN32)
    gmtime_s(&utc, &value);
#else
    gmtime_r(&value, &utc);
#endif

    char date[32]{};
    std::strftime(date, sizeof(date), "%Y-%m-%dT%H:%M:%S", &utc);

    char result[64]{};
    std::snprintf(result, sizeof(result), "%s.%09lldZ", date,
                  static_cast<long long>(remainder));
    return result;
}

}  // namespace fuzzlab
