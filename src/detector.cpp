#include "fwcidx/detector.hpp"

#include <algorithm>
#include <array>
#include <cctype>
#include <cmath>
#include <map>
#include <regex>
#include <set>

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

struct SplitAssignment {
    std::string key;
    std::string value;
    std::size_t valueColumn = 0; // 1-based column of the value start.
};

// Split "  const char* pwd = "s3cr3t";" style lines into key and value.
SplitAssignment splitAssignment(const std::string& line) {
    static const std::array<char, 2> kSeparators = {'=', ':'};
    std::size_t separator = std::string::npos;
    for (char candidate : kSeparators) {
        const std::size_t pos = line.find(candidate);
        if (pos != std::string::npos &&
            (separator == std::string::npos || pos < separator)) {
            separator = pos;
        }
    }
    if (separator == std::string::npos) {
        return {};
    }
    std::string left = line.substr(0, separator);
    std::string right = line.substr(separator + 1);

    std::vector<std::string> words;
    std::string current;
    for (char ch : left) {
        const unsigned char uch = static_cast<unsigned char>(ch);
        if (std::isalnum(uch) || ch == '_') {
            current.push_back(ch);
        } else if (!current.empty()) {
            words.push_back(current);
            current.clear();
        }
    }
    if (!current.empty()) {
        words.push_back(current);
    }
    if (words.empty()) {
        return {};
    }
    SplitAssignment result;
    result.key = words.back();

    std::size_t begin = 0;
    while (begin < right.size() &&
           std::isspace(static_cast<unsigned char>(right[begin]))) {
        ++begin;
    }
    std::size_t end = right.size();
    while (end > begin &&
           std::isspace(static_cast<unsigned char>(right[end - 1]))) {
        --end;
    }
    if (begin < end &&
        (right[begin] == '"' || right[begin] == '\'' ||
         right[begin] == '`')) {
        const char quote = right[begin];
        const std::size_t close = right.find(quote, begin + 1);
        if (close != std::string::npos && close > begin) {
            result.value = right.substr(begin + 1, close - begin - 1);
            result.valueColumn = separator + 1 + (begin + 1) + 1;
            return result;
        }
    }
    result.value = right.substr(begin, end - begin);
    result.valueColumn = separator + 1 + begin + 1;
    // Trim trailing statement punctuation / commas.
    while (!result.value.empty() &&
           (result.value.back() == ';' || result.value.back() == ',')) {
        result.value.pop_back();
    }
    return result;
}

CredentialType typeFromKey(const std::string& key) {
    const std::string name = normalizeIdentifier(key);
    if (contains(name, "private_key") || contains(name, "ssh_key") ||
        name == "key_pem") {
        return CredentialType::PrivateKey;
    }
    if (contains(name, "aws_secret") || contains(name, "aws_access") ||
        contains(name, "access_key_id") ||
        contains(name, "secret_access_key")) {
        return CredentialType::AwsCredential;
    }
    if (contains(name, "connection_string") || contains(name, "conn_str") ||
        contains(name, "database_url") || contains(name, "db_url")) {
        return CredentialType::ConnectionString;
    }
    if (contains(name, "api_key") || contains(name, "apikey") ||
        contains(name, "token") || contains(name, "bearer") ||
        contains(name, "auth_key") || contains(name, "access_token") ||
        contains(name, "refresh_token") || contains(name, "jwt")) {
        return CredentialType::ApiToken;
    }
    if (contains(name, "password") || contains(name, "passwd") ||
        contains(name, "pwd") || contains(name, "passphrase") ||
        contains(name, "secret")) {
        return CredentialType::Password;
    }
    return CredentialType::GenericSecret;
}

bool isCredentialKey(const std::string& key) {
    const std::string name = normalizeIdentifier(key);
    static const std::array<const char*, 14> kHints = {
        "password", "passwd", "pwd", "secret", "token", "apikey", "api_key",
        "auth", "credential", "private_key", "passphrase", "access_key",
        "connection_string", "bearer"};
    for (const char* hint : kHints) {
        if (contains(name, hint)) {
            return true;
        }
    }
    return false;
}

Purpose inferPurpose(const std::string& key, const std::string& path) {
    const std::string name = normalizeIdentifier(key);
    const std::string where = lower(path);
    if (contains(name, "test") || contains(where, "test") ||
        contains(where, "mock") || contains(where, "fixture")) {
        return Purpose::TestFixture;
    }
    if (contains(where, "debug") || contains(name, "backdoor") ||
        contains(name, "recovery") || contains(name, "bypass")) {
        return Purpose::DebugBackdoor;
    }
    if (contains(name, "aws") || contains(name, "cloud") ||
        contains(where, "cloud")) {
        return Purpose::CloudAccess;
    }
    if (contains(name, "default") || contains(where, "default") ||
        contains(where, "factory") || contains(name, "factory")) {
        return Purpose::DefaultLogin;
    }
    if (contains(where, "auth") || contains(where, "login") ||
        contains(name, "login")) {
        return Purpose::ServiceAuth;
    }
    return Purpose::Unknown;
}

} // namespace

double shannonEntropy(const std::string& value) {
    if (value.empty()) {
        return 0.0;
    }
    std::array<int, 256> counts{};
    for (unsigned char ch : value) {
        ++counts[ch];
    }
    double entropy = 0.0;
    const double length = static_cast<double>(value.size());
    for (int count : counts) {
        if (count == 0) {
            continue;
        }
        const double probability = count / length;
        entropy -= probability * std::log2(probability);
    }
    return entropy;
}

} // namespace fwcidx

namespace fwcidx {
namespace {

const std::regex& awsKeyIdPattern() {
    static const std::regex pattern("(AKIA|ASIA|AGPA|AIDA|AROA|ANPA|ANVA)[A-Z0-9]{16}");
    return pattern;
}

const std::regex& awsSecretPattern() {
    static const std::regex pattern(R"(aws_secret_access_key\s*[=:]\s*["']?([A-Za-z0-9/+=]{40})["']?)",
                                    std::regex::icase);
    return pattern;
}

const std::regex& bearerPattern() {
    static const std::regex pattern(R"([Bb]earer\s+([A-Za-z0-9_\-\.=]{20,}))");
    return pattern;
}

const std::regex& jwtPattern() {
    static const std::regex pattern(R"(eyJ[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,})");
    return pattern;
}

const std::regex& connUrlPattern() {
    static const std::regex pattern(
        R"(([a-zA-Z][a-zA-Z0-9+.\-]*://[^\s"'<>]{6,}))");
    return pattern;
}

const std::regex& tokenWordPattern() {
    static const std::regex pattern(R"([A-Za-z0-9+/_=\-]{20,})");
    return pattern;
}

const std::regex& pemBeginPattern() {
    static const std::regex pattern(R"(-----BEGIN [A-Z ]*PRIVATE KEY-----)");
    return pattern;
}

// Extract a full PEM block starting at `begin`; returns the whole block
// including the END line, or just the BEGIN marker when no END line exists.
std::string extractPemBlock(const std::string& content, std::size_t begin) {
    const std::size_t endMarker = content.find("-----END", begin);
    if (endMarker == std::string::npos) {
        const std::size_t lineEnd = content.find('\n', begin);
        return content.substr(begin, lineEnd == std::string::npos
                                          ? std::string::npos
                                          : lineEnd - begin);
    }
    std::size_t finish = content.find('\n', endMarker);
    if (finish == std::string::npos) {
        finish = content.size();
    }
    return content.substr(begin, finish - begin);
}

bool looksBinary(const std::string& content) {
    const std::size_t sample = std::min(content.size(), std::size_t(4096));
    std::size_t nul = 0;
    for (std::size_t i = 0; i < sample; ++i) {
        if (content[i] == '\0') {
            ++nul;
        }
    }
    return sample > 0 && nul * 16 > sample;
}

bool isPlaceholder(const std::string& value) {
    static const std::array<const char*, 9> kPlaceholders = {
        "xxxx", "example", "your_", "changeme", "placeholder", "<",
        "${", "%s", "dummy"};
    const std::string lowered = lower(value);
    for (const char* marker : kPlaceholders) {
        if (contains(lowered, marker)) {
            return true;
        }
    }
    return false;
}

bool entropyLooksSecret(const std::string& value) {
    if (value.size() < 20 || value.size() > 256) {
        return false;
    }
    int digitCount = 0;
    int lowerCount = 0;
    int upperCount = 0;
    int symbolCount = 0;
    for (unsigned char ch : value) {
        if (std::isdigit(ch)) {
            ++digitCount;
        } else if (std::islower(ch)) {
            ++lowerCount;
        } else if (std::isupper(ch)) {
            ++upperCount;
        } else {
            ++symbolCount;
        }
    }
    int classes = (digitCount > 0) + (lowerCount > 0) + (upperCount > 0) +
                  (symbolCount > 0);
    if (classes < 2) {
        return false;
    }
    // Reject obvious paths, version strings and word-like tokens.
    if (contains(value, "//") || contains(value, "....")) {
        return false;
    }
    return shannonEntropy(value) >= 4.0;
}

SourceLocation makeLocation(const std::string& path, std::size_t line,
                            std::size_t column, const std::string& variable,
                            const std::string& evidence,
                            const std::string& value) {
    SourceLocation location;
    location.path = path;
    location.line = line;
    location.column = column;
    location.variable = variable;
    location.evidence = maskEvidence(evidence, value);
    return location;
}

} // namespace

CredentialDetector::CredentialDetector(DetectorConfig config)
    : config_(config) {}

std::vector<CredentialFinding> CredentialDetector::scanText(
    const std::string& logicalPath, const std::string& content) const {
    std::vector<CredentialFinding> findings;
    if (content.empty() || looksBinary(content)) {
        return findings;
    }
    std::set<std::pair<std::size_t, std::string>> claimed;

    auto addFinding = [&](CredentialType type, Purpose purpose,
                          const std::string& value, std::size_t line,
                          std::size_t column, const std::string& variable,
                          const std::string& evidence) {
        if (value.empty() || value.size() < 3 || isPlaceholder(value)) {
            return;
        }
        auto key = std::make_pair(line, normalizeValue(value));
        auto existing = std::find_if(
            findings.begin(), findings.end(),
            [&](const CredentialFinding& finding) {
                return finding.source.line == line &&
                       normalizeValue(finding.value) == key.second;
            });
        if (existing != findings.end()) {
            // The same value may be hit by both a structured pattern and an
            // assignment parse; keep the more specific classification.
            if (type != CredentialType::GenericSecret) {
                existing->type = type;
            }
            if (purpose != Purpose::Unknown) {
                existing->purpose = purpose;
            }
            return;
        }
        if (claimed.insert(key).second) {
            CredentialFinding finding;
            finding.type = type;
            finding.purpose = purpose;
            finding.value = value;
            finding.source = makeLocation(logicalPath, line, column, variable,
                                          evidence, value);
            findings.push_back(std::move(finding));
        }
    };

    auto runRegex = [&](const std::regex& regex, CredentialType type,
                        std::size_t captureGroup, const std::string& variable) {
        std::size_t lineNo = 1;
        std::size_t pos = 0;
        while (pos < content.size()) {
            const std::size_t newline = content.find('\n', pos);
            const std::string line = content.substr(
                pos, newline == std::string::npos ? std::string::npos
                                                  : newline - pos);
            std::sregex_iterator it(line.begin(), line.end(), regex);
            std::sregex_iterator end;
            for (; it != end; ++it) {
                const std::smatch& match = *it;
                const std::string value =
                    captureGroup < match.size() && match[captureGroup].matched
                        ? match[captureGroup].str()
                        : match.str();
                const std::size_t column =
                    match.position(captureGroup < match.size() ? captureGroup
                                                               : 0) +
                    1;
                addFinding(type, inferPurpose(variable, logicalPath), value,
                           lineNo, column, variable, line);
            }
            if (newline == std::string::npos) {
                break;
            }
            pos = newline + 1;
            ++lineNo;
        }
    };

    runRegex(awsKeyIdPattern(), CredentialType::AwsCredential, 0,
             "aws_access_key_id");
    runRegex(awsSecretPattern(), CredentialType::AwsCredential, 1,
             "aws_secret_access_key");
    runRegex(jwtPattern(), CredentialType::ApiToken, 0, "jwt");
    runRegex(bearerPattern(), CredentialType::ApiToken, 1,
             "authorization_bearer");

    // PEM blocks span multiple lines, so handle them outside line parsing.
    std::sregex_iterator pemIt(content.begin(), content.end(),
                               pemBeginPattern());
    std::sregex_iterator pemEnd;
    for (; pemIt != pemEnd; ++pemIt) {
        const std::size_t begin =
            static_cast<std::size_t>(pemIt->position());
        const std::string block = extractPemBlock(content, begin);
        const std::size_t line =
            static_cast<std::size_t>(
                std::count(content.begin(), content.begin() +
                                                static_cast<std::ptrdiff_t>(begin),
                           '\n')) +
            1;
        addFinding(CredentialType::PrivateKey,
                   inferPurpose("private_key", logicalPath), block, line, 1,
                   "embedded_private_key",
                   block.substr(0, block.find('\n')));
    }

    // Line-oriented assignment and URL scanning, with line numbers.
    std::size_t lineNo = 1;
    std::size_t pos = 0;
    while (pos < content.size()) {
        const std::size_t newline = content.find('\n', pos);
        const std::string line = content.substr(
            pos, newline == std::string::npos ? std::string::npos
                                              : newline - pos);

        const SplitAssignment assignment = splitAssignment(line);
        if (!assignment.key.empty() && !assignment.value.empty() &&
            isCredentialKey(assignment.key)) {
            const bool coveredByPattern = std::any_of(
                findings.begin(), findings.end(),
                [&](const CredentialFinding& finding) {
                    return finding.source.line == lineNo &&
                           assignment.value.find(finding.value) !=
                               std::string::npos;
                });
            if (!coveredByPattern) {
                addFinding(typeFromKey(assignment.key),
                           inferPurpose(assignment.key, logicalPath),
                           assignment.value, lineNo, assignment.valueColumn,
                           assignment.key, line);
            }
        }

        std::sregex_iterator urlIt(line.begin(), line.end(), connUrlPattern());
        std::sregex_iterator urlEnd;
        for (; urlIt != urlEnd; ++urlIt) {
            const std::string candidate = (*urlIt).str();
            // Only connection strings that actually embed a credential.
            if (contains(candidate, ":") &&
                (contains(candidate, "@") ||
                 contains(lower(candidate), "password=") ||
                 contains(lower(candidate), "pwd="))) {
                addFinding(CredentialType::ConnectionString,
                           inferPurpose("connection_string", logicalPath),
                           candidate, lineNo,
                           static_cast<std::size_t>(urlIt->position()) + 1,
                           "connection_string", line);
            }
        }

        if (config_.enableEntropyHeuristic) {
            std::sregex_iterator tokenIt(line.begin(), line.end(),
                                         tokenWordPattern());
            std::sregex_iterator tokenEnd;
            for (; tokenIt != tokenEnd; ++tokenIt) {
                const std::string candidate = (*tokenIt).str();
                const bool alreadyClaimed = std::any_of(
                    findings.begin(), findings.end(),
                    [&](const CredentialFinding& finding) {
                        return finding.source.line == lineNo &&
                               (finding.value.find(candidate) !=
                                    std::string::npos ||
                                candidate.find(finding.value) !=
                                    std::string::npos);
                    });
                if (!alreadyClaimed && entropyLooksSecret(candidate)) {
                    addFinding(CredentialType::GenericSecret,
                               inferPurpose("", logicalPath), candidate,
                               lineNo,
                               static_cast<std::size_t>(tokenIt->position()) +
                                   1,
                               "high_entropy_string", line);
                }
            }
        }

        if (newline == std::string::npos) {
            break;
        }
        pos = newline + 1;
        ++lineNo;
    }
    return findings;
}

std::vector<CredentialFinding> CredentialDetector::scanBinary(
    const std::string& logicalPath, const std::string& bytes) const {
    std::vector<CredentialFinding> findings;
    if (bytes.size() > config_.maxFileBytes) {
        return findings;
    }
    std::sregex_iterator it(bytes.begin(), bytes.end(), pemBeginPattern());
    std::sregex_iterator end;
    for (; it != end; ++it) {
        const std::size_t begin =
            static_cast<std::size_t>(it->position());
        const std::string value = extractPemBlock(bytes, begin);
        CredentialFinding finding;
        finding.type = CredentialType::PrivateKey;
        finding.purpose = inferPurpose("private_key", logicalPath);
        finding.value = value;
        finding.source = makeLocation(logicalPath, 0, begin + 1,
                                      "embedded_private_key",
                                      value.substr(0, value.find('\n')),
                                      value);
        findings.push_back(std::move(finding));
    }
    return findings;
}

} // namespace fwcidx
