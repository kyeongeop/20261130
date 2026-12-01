#pragma once

#include <string>
#include <vector>

#include "fwcidx/types.hpp"

namespace fwcidx {

struct DetectorConfig {
    // Skip files larger than this many bytes when scanning raw content.
    std::size_t maxFileBytes = 16 * 1024 * 1024;
    // Report high-entropy uncategorized strings as generic secrets.
    bool enableEntropyHeuristic = true;
};

class CredentialDetector {
public:
    explicit CredentialDetector(DetectorConfig config = {});

    // Scan one text-like file body. `logicalPath` is the path used for
    // scoring and reporting (it may include archive member prefixes).
    std::vector<CredentialFinding> scanText(const std::string& logicalPath,
                                            const std::string& content) const;

    // Scan a binary body for block-style secrets (e.g. PEM private keys).
    std::vector<CredentialFinding> scanBinary(
        const std::string& logicalPath, const std::string& bytes) const;

private:
    DetectorConfig config_;
};

// Shannon entropy in bits per byte; used by the high-entropy token heuristic.
double shannonEntropy(const std::string& value);

} // namespace fwcidx
