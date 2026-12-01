#pragma once

#include "fwindex/bytes.hpp"
#include "fwindex/types.hpp"

#include <cstdint>
#include <optional>
#include <span>
#include <string>

namespace fwindex {

inline constexpr std::size_t kSignatureProbeBytes = 0x10060;

struct SignatureMatch {
    std::string name;
    FormatCategory category = FormatCategory::Unknown;
    std::string detection;
    std::string mime;
    std::uint64_t size_hint = 0;
    bool has_size_hint = false;
    unsigned priority = 0;
};

struct SignatureCandidate {
    std::uint64_t offset = 0;
    SignatureMatch match;
};

[[nodiscard]] std::optional<SignatureMatch> detect_signature(
    std::span<const std::byte> window);

[[nodiscard]] std::optional<SignatureMatch> detect_signature_at(
    const ByteSource& source,
    std::uint64_t offset);

[[nodiscard]] std::optional<SignatureCandidate> find_next_signature(
    const ByteSource& source,
    std::uint64_t begin,
    std::uint64_t end);

[[nodiscard]] std::string format_category_name(FormatCategory category);

} // namespace fwindex
