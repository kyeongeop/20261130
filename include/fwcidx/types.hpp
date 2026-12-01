#pragma once

#include <cstdint>
#include <map>
#include <string>
#include <vector>

namespace fwcidx {

// High-level credential category used for scoring and reporting.
enum class CredentialType {
    Password,
    ApiToken,
    PrivateKey,
    AwsCredential,
    ConnectionString,
    GenericSecret,
};

// Intended use derived from the surrounding variable / file context.
enum class Purpose {
    DefaultLogin,
    TestFixture,
    ServiceAuth,
    CloudAccess,
    DebugBackdoor,
    Unknown,
};

std::string toString(CredentialType type);
std::string toString(Purpose purpose);

// One concrete occurrence of a credential value.
struct SourceLocation {
    std::string path;        // Logical path, including archive member names.
    std::size_t line = 0;    // 1-based line number; 0 for binary matches.
    std::size_t column = 0;  // 1-based column of the matched value.
    std::string variable;    // Identifier / key associated with the value.
    std::string evidence;    // Redacted source line or binary snippet.
};

// A single detection rule hit, before duplicate merging.
struct CredentialFinding {
    CredentialType type = CredentialType::GenericSecret;
    Purpose purpose = Purpose::Unknown;
    std::string value;       // Full matched secret (kept in memory only).
    SourceLocation source;
};

// One entry of the embedded credential index. Repeated values are merged:
// the canonical entry owns the (masked) value and every source location.
struct CredentialEntry {
    CredentialType type = CredentialType::GenericSecret;
    Purpose purpose = Purpose::Unknown;
    std::string valueHash;                 // SHA-256 of the normalized value.
    std::string maskedValue;               // Masked value, shown by default.
    std::string fullValue;                 // Only populated when reveal=true.
    std::size_t valueLength = 0;
    int score = 0;                         // 0-100 weighted risk score.
    std::string severity;                  // critical/high/medium/low.
    std::map<std::string, int> factors;    // Human-readable scoring factors.
    std::vector<SourceLocation> locations; // Every source kept after merging.
};

struct ScanSummary {
    std::size_t filesScanned = 0;
    std::size_t archivesOpened = 0;
    std::size_t rawFindings = 0;
    std::size_t uniqueEntries = 0;
};

struct CredentialIndex {
    ScanSummary summary;
    std::vector<CredentialEntry> entries;
};

} // namespace fwcidx
