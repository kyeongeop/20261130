#pragma once

#include <string>

namespace fwcidx {

// Lowercase hexadecimal SHA-256 digest. Self-contained implementation so the
// project only relies on the system C++ runtime and libarchive.
std::string sha256(const std::string& input);

} // namespace fwcidx
