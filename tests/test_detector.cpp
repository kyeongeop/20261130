#include <algorithm>

#include "fwcidx/detector.hpp"

#include "test_framework.hpp"

namespace {

bool containsType(const std::vector<fwcidx::CredentialFinding>& findings,
                  fwcidx::CredentialType type) {
    return std::any_of(findings.begin(), findings.end(),
                       [&](const fwcidx::CredentialFinding& finding) {
                           return finding.type == type;
                       });
}

const fwcidx::CredentialFinding* findValue(
    const std::vector<fwcidx::CredentialFinding>& findings,
    const std::string& value) {
    for (const auto& finding : findings) {
        if (finding.value == value) {
            return &finding;
        }
    }
    return nullptr;
}

} // namespace

TEST_CASE(detects_password_assignment_across_languages) {
    fwcidx::CredentialDetector detector;
    const std::string content =
        "admin_password = \"Chang3Me!2026\"\n"
        "char* apiKey: 'AKIAIOSFODNN7FAKE0001'\n"
        "const char *pwd = \"hunter2\";\n";
    const auto findings = detector.scanText("etc/default/app.conf", content);
    CHECK_TRUE(findValue(findings, "Chang3Me!2026") != nullptr);
    CHECK_TRUE(findValue(findings, "hunter2") != nullptr);
    const auto* password = findValue(findings, "Chang3Me!2026");
    CHECK_EQ(password->source.line, std::size_t(1));
    CHECK_TRUE(password->source.evidence.find("Chang3Me!2026") ==
               std::string::npos);
}

TEST_CASE(detects_aws_credentials_and_jwt) {
    fwcidx::CredentialDetector detector;
    const std::string content =
        "aws_access_key_id=AKIAIOSFODNN7FAKE0001\n"
        "token=eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dBjftJeZ4CVP"
        "-mB92K27uhbUJU1p1r_wW1gFWFOEjXk\n";
    const auto findings = detector.scanText("cloud/aws.env", content);
    CHECK_TRUE(containsType(findings, fwcidx::CredentialType::AwsCredential));
    CHECK_TRUE(containsType(findings, fwcidx::CredentialType::ApiToken));
}

TEST_CASE(detects_connection_string_with_embedded_password) {
    fwcidx::CredentialDetector detector;
    const std::string content =
        "DB_URL=postgres://dbuser:Pr1vat3Pwd@db.internal:5432/appdb\n";
    const auto findings = detector.scanText("config/services.ini", content);
    CHECK_TRUE(containsType(findings,
                            fwcidx::CredentialType::ConnectionString));
}

TEST_CASE(skips_placeholders_and_short_strings) {
    fwcidx::CredentialDetector detector;
    const std::string content =
        "password = \"changeme\"\n"
        "api_token = \"your_token_here\"\n"
        "placeholder = \"xxxx-xxxx-xxxx\"\n";
    const auto findings = detector.scanText("docs/example.conf", content);
    CHECK_TRUE(findValue(findings, "your_token_here") == nullptr);
    CHECK_TRUE(findValue(findings, "xxxx-xxxx-xxxx") == nullptr);
}

TEST_CASE(high_entropy_token_flagged_as_generic_secret) {
    fwcidx::CredentialDetector detector;
    const std::string content =
        "session = \"aZ39pQ72vK51nM84rT06wL13cF97bH22\"\n";
    const auto findings = detector.scanText("src/session.cpp", content);
    CHECK_TRUE(containsType(findings, fwcidx::CredentialType::GenericSecret));
}

TEST_CASE(entropy_heuristic_can_be_disabled) {
    fwcidx::DetectorConfig config;
    config.enableEntropyHeuristic = false;
    fwcidx::CredentialDetector detector(config);
    const std::string content =
        "session = \"aZ39pQ72vK51nM84rT06wL13cF97bH22\"\n";
    const auto findings = detector.scanText("src/session.cpp", content);
    CHECK_TRUE(!containsType(findings, fwcidx::CredentialType::GenericSecret));
}

TEST_CASE(detects_pem_block_in_binary) {
    fwcidx::CredentialDetector detector;
    const std::string bytes =
        std::string("binary\0prefix\0", 13) +
        "-----BEGIN RSA PRIVATE KEY-----\nMIIEpAIBAAKCAQEA0Z3VS5JJcds3xfn/we\n"
        "-----END RSA PRIVATE KEY-----\n";
    const auto findings = detector.scanBinary("firmware/bin/blob", bytes);
    CHECK_TRUE(containsType(findings, fwcidx::CredentialType::PrivateKey));
}
