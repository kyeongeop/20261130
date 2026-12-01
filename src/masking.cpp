#include "fwcidx/masking.hpp"

#include <algorithm>
#include <cctype>

#include "fwcidx/hashing.hpp"

namespace fwcidx {

std::string toString(CredentialType type) {
    switch (type) {
    case CredentialType::Password:
        return "password";
    case CredentialType::ApiToken:
        return "api_token";
    case CredentialType::PrivateKey:
        return "private_key";
    case CredentialType::AwsCredential:
        return "aws_credential";
    case CredentialType::ConnectionString:
        return "connection_string";
    case CredentialType::GenericSecret:
        return "generic_secret";
    }
    return "generic_secret";
}

std::string toString(Purpose purpose) {
    switch (purpose) {
    case Purpose::DefaultLogin:
        return "default_login";
    case Purpose::TestFixture:
        return "test_fixture";
    case Purpose::ServiceAuth:
        return "service_auth";
    case Purpose::CloudAccess:
        return "cloud_access";
    case Purpose::DebugBackdoor:
        return "debug_backdoor";
    case Purpose::Unknown:
        return "unknown";
    }
    return "unknown";
}

std::string maskValue(const std::string& value) {
    if (value.empty()) {
        return "";
    }
    constexpr std::size_t kKeepPrefix = 2;
    constexpr std::size_t kKeepSuffix = 2;
    if (value.size() <= 4) {
        return std::string(value.size(), '*');
    }
    const std::size_t hidden = value.size() - kKeepPrefix - kKeepSuffix;
    return value.substr(0, kKeepPrefix) + std::string(hidden, '*') +
           value.substr(value.size() - kKeepSuffix);
}

std::string maskEvidence(std::string evidence, const std::string& secret) {
    if (secret.empty()) {
        return evidence;
    }
    const std::string masked = maskValue(secret);
    std::size_t pos = 0;
    while ((pos = evidence.find(secret, pos)) != std::string::npos) {
        evidence.replace(pos, secret.size(), masked);
        pos += masked.size();
    }
    return evidence;
}

std::string normalizeValue(std::string value) {
    auto isSpace = [](unsigned char ch) {
        return std::isspace(ch) != 0;
    };
    value.erase(value.begin(),
                std::find_if_not(value.begin(), value.end(), isSpace));
    value.erase(std::find_if(value.rbegin(), value.rend(),
                             [&](unsigned char ch) {
                                 return !isSpace(ch);
                             })
                    .base(),
                value.end());
    if (value.size() >= 2 &&
        ((value.front() == '"' && value.back() == '"') ||
         (value.front() == '\'' && value.back() == '\''))) {
        value = value.substr(1, value.size() - 2);
    }
    const bool looksHex = value.size() >= 8 &&
                          std::all_of(value.begin(), value.end(), [](char ch) {
                              return std::isxdigit(static_cast<unsigned char>(ch));
                          });
    if (looksHex) {
        std::transform(value.begin(), value.end(), value.begin(),
                       [](unsigned char ch) {
                           return static_cast<char>(std::tolower(ch));
                       });
    }
    return value;
}

std::string sha256Hex(const std::string& input) {
    return sha256(input);
}

std::string normalizeIdentifier(const std::string& identifier) {
    std::string result;
    result.reserve(identifier.size());
    auto isSeparator = [](unsigned char ch) {
        return !std::isalnum(ch);
    };
    for (char ch : identifier) {
        const unsigned char uch = static_cast<unsigned char>(ch);
        if (std::isalnum(uch)) {
            result.push_back(static_cast<char>(std::tolower(uch)));
        } else if (!result.empty() && !isSeparator(
                                          static_cast<unsigned char>(
                                              result.back()))) {
            result.push_back('_');
        }
    }
    while (!result.empty() && result.back() == '_') {
        result.pop_back();
    }
    return result;
}

std::string severityFor(int score) {
    if (score >= 85) {
        return "critical";
    }
    if (score >= 70) {
        return "high";
    }
    if (score >= 45) {
        return "medium";
    }
    return "low";
}

} // namespace fwcidx
