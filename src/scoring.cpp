#include "fwcidx/scoring.hpp"

#include <algorithm>
#include <array>
#include <cctype>
#include <map>
#include <string>

#include "fwcidx/masking.hpp"

namespace fwcidx {
namespace {

std::string lower(std::string text) {
    std::transform(text.begin(), text.end(), text.begin(),
                   [](unsigned char ch) {
                       return static_cast<char>(std::tolower(ch));
                   });
    return text;
}

bool contains(const std::string& haystack, const std::string& needle) {
    return haystack.find(needle) != std::string::npos;
}

bool hasUpper(const std::string& value) {
    return std::any_of(value.begin(), value.end(), [](unsigned char ch) {
        return std::isupper(ch) != 0;
    });
}

bool hasDigit(const std::string& value) {
    return std::any_of(value.begin(), value.end(), [](unsigned char ch) {
        return std::isdigit(ch) != 0;
    });
}

bool hasSymbol(const std::string& value) {
    return std::any_of(value.begin(), value.end(), [](unsigned char ch) {
        return std::ispunct(ch) != 0;
    });
}

} // namespace

int scoreValueType(CredentialType type) {
    // Weight: 25/100.
    switch (type) {
    case CredentialType::PrivateKey:
        return 25;
    case CredentialType::AwsCredential:
        return 24;
    case CredentialType::ApiToken:
        return 21;
    case CredentialType::Password:
        return 20;
    case CredentialType::ConnectionString:
        return 18;
    case CredentialType::GenericSecret:
        return 12;
    }
    return 12;
}

int scoreVariableName(const std::string& variable, CredentialType type) {
    // Weight: 20/100. Explicit credential identifiers rank highest; generic
    // names barely signal anything on their own.
    const std::string name = normalizeIdentifier(variable);
    if (name.empty()) {
        return 6;
    }
    static const std::array<std::pair<std::string, int>, 9> kStrong = {{
        {"passwd", 18}, {"password", 18}, {"passphrase", 18},
        {"secret", 17}, {"token", 17}, {"apikey", 18}, {"api_key", 18},
        {"private_key", 20}, {"aws_secret", 20},
    }};
    for (const auto& [needle, points] : kStrong) {
        if (contains(name, needle)) {
            return points;
        }
    }
    if (contains(name, "auth") || contains(name, "credential")) {
        return 15;
    }
    if (type == CredentialType::GenericSecret) {
        return 8;
    }
    return 12;
}

int scorePath(const std::string& path) {
    // Weight: 20/100. Default/factory configuration and debug code are the
    // classic places for shipped credentials; tests and docs are less risky.
    const std::string normalized = lower(path);
    if (contains(normalized, "default") || contains(normalized, "factory") ||
        contains(normalized, "init") || contains(normalized, "config")) {
        return 20;
    }
    if (contains(normalized, "debug") || contains(normalized, "backdoor") ||
        contains(normalized, "recovery")) {
        return 19;
    }
    if (contains(normalized, "auth") || contains(normalized, "login") ||
        contains(normalized, "credential")) {
        return 16;
    }
    if (contains(normalized, "test") || contains(normalized, "mock") ||
        contains(normalized, "fixture") || contains(normalized, "example") ||
        contains(normalized, "doc")) {
        return 7;
    }
    return 11;
}

int scorePurpose(Purpose purpose) {
    // Weight: 25/100.
    switch (purpose) {
    case Purpose::DebugBackdoor:
        return 25;
    case Purpose::DefaultLogin:
        return 24;
    case Purpose::CloudAccess:
        return 22;
    case Purpose::ServiceAuth:
        return 18;
    case Purpose::TestFixture:
        return 8;
    case Purpose::Unknown:
        return 12;
    }
    return 12;
}

int scoreValueStrength(const std::string& value) {
    // Weight: 10/100. Long, complex values are more likely real secrets;
    // well-known weak defaults stay low so reviewers focus elsewhere.
    static const std::array<std::string, 8> kWeakDefaults = {
        "admin", "password", "123456", "root", "guest", "test", "changeme",
        "default"};
    const std::string lowered = lower(value);
    for (const auto& weak : kWeakDefaults) {
        if (lowered == weak) {
            return 3;
        }
    }
    int classes = (hasUpper(value) ? 1 : 0) + (hasDigit(value) ? 1 : 0) +
                  (hasSymbol(value) ? 1 : 0) + 1;
    int points = 4;
    if (value.size() >= 16) {
        points += 3;
    } else if (value.size() >= 10) {
        points += 2;
    } else if (value.size() >= 6) {
        points += 1;
    }
    points += std::min(classes, 3);
    return std::min(points, 10);
}

ScoreBreakdown scoreFinding(const CredentialFinding& finding) {
    ScoreBreakdown result;
    const int typeScore = scoreValueType(finding.type);
    const int nameScore =
        scoreVariableName(finding.source.variable, finding.type);
    const int pathScore = scorePath(finding.source.path);
    const int purposeScore = scorePurpose(finding.purpose);
    const int strengthScore = scoreValueStrength(finding.value);

    result.factors["type"] = typeScore;
    result.factors["variable_name"] = nameScore;
    result.factors["file_path"] = pathScore;
    result.factors["purpose"] = purposeScore;
    result.factors["value_strength"] = strengthScore;

    int total = typeScore + nameScore + pathScore + purposeScore +
                strengthScore;

    // Up to 10 bonus points for high-signal combinations.
    const std::string path = lower(finding.source.path);
    if (finding.purpose == Purpose::DefaultLogin &&
        (contains(path, "default") || contains(path, "factory"))) {
        result.factors["bonus_default_shipped"] = 6;
        total += 6;
    }
    if (finding.type == CredentialType::PrivateKey) {
        result.factors["bonus_private_key"] = 5;
        total += 5;
    }
    result.score = std::clamp(total, 0, 100);
    return result;
}

} // namespace fwcidx
