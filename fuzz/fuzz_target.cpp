#include "fuzzlab/compare.h"
#include "fuzzlab/model.h"
#include "fuzzlab/report.h"

#include <cstddef>
#include <cstdint>
#include <exception>
#include <string>
#include <string_view>

extern "C" int LLVMFuzzerTestOneInput(const std::uint8_t* data, std::size_t size) {
    if (size == 0) {
        return 0;
    }

    const auto* text = reinterpret_cast<const char*>(data);
    const std::string_view input(text, size);
    try {
        constexpr std::string_view separator = "\n---\n";
        const std::size_t split = input.find(separator);
        if (split == std::string_view::npos) {
            const auto document = fuzzlab::json::parse(input);
            static_cast<void>(fuzzlab::parse_snapshot(document, "fuzz"));
            return 0;
        }
        const auto baseline = fuzzlab::parse_snapshot(
            fuzzlab::json::parse(input.substr(0, split)), "baseline");
        const auto current = fuzzlab::parse_snapshot(
            fuzzlab::json::parse(input.substr(split + separator.size())), "current");
        const auto comparison = fuzzlab::compare(baseline, current);
        static_cast<void>(fuzzlab::render_json(comparison));
        static_cast<void>(fuzzlab::render_text(comparison));
    } catch (const std::exception&) {
    }
    return 0;
}
