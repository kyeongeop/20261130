#pragma once

#include <cstddef>
#include <string>

#include "fwcidx/types.hpp"

namespace fwcidx {

// Mask a credential value while keeping enough structure for triage:
// short values collapse to asterisks, longer ones retain a small prefix and
// suffix. The full secret is never returned by this function.
std::string maskValue(const std::string& value);

// Replace every occurrence of a secret inside an evidence line with its mask.
std::string maskEvidence(std::string evidence, const std::string& secret);

// Normalize a value before duplicate comparison (trim surrounding whitespace
// and quotes; lowercase hex-like tokens so casing does not split groups).
std::string normalizeValue(std::string value);

// Lowercase an identifier and collapse non-alphanumeric runs to underscores.
std::string normalizeIdentifier(const std::string& identifier);

// Lowercase hexadecimal SHA-256 digest of the input.
std::string sha256Hex(const std::string& input);

// Map a numeric score to a severity band.
std::string severityFor(int score);

} // namespace fwcidx
