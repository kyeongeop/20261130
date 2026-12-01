#include "fwcidx/scoring.hpp"
#include "fwcidx/types.hpp"

#include "test_framework.hpp"

namespace {

fwcidx::CredentialFinding makeFinding(fwcidx::CredentialType type,
                                      fwcidx::Purpose purpose,
                                      const std::string& variable,
                                      const std::string& path,
                                      const std::string& value) {
    fwcidx::CredentialFinding finding;
    finding.type = type;
    finding.purpose = purpose;
    finding.value = value;
    finding.source.variable = variable;
    finding.source.path = path;
    return finding;
}

} // namespace

TEST_CASE(private_key_outranks_generic_secret) {
    const auto key = makeFinding(fwcidx::CredentialType::PrivateKey,
                                 fwcidx::Purpose::ServiceAuth,
                                 "device_private_key",
                                 "etc/device/key.pem", "x");
    const auto generic = makeFinding(fwcidx::CredentialType::GenericSecret,
                                     fwcidx::Purpose::Unknown, "value",
                                     "src/main.cpp", "x");
    CHECK_TRUE(fwcidx::scoreFinding(key).score >
               fwcidx::scoreFinding(generic).score);
}

TEST_CASE(default_config_path_scores_higher_than_test_fixture) {
    const auto shipped = makeFinding(
        fwcidx::CredentialType::Password, fwcidx::Purpose::DefaultLogin,
        "admin_password", "etc/default/factory.conf", "hunter2hunter2");
    const auto fixture = makeFinding(
        fwcidx::CredentialType::Password, fwcidx::Purpose::TestFixture,
        "admin_password", "tests/fixtures/login.conf", "hunter2hunter2");
    const int shippedScore = fwcidx::scoreFinding(shipped).score;
    const int fixtureScore = fwcidx::scoreFinding(fixture).score;
    CHECK_TRUE(shippedScore > fixtureScore);
    CHECK_TRUE(shippedScore <= 100);
}

TEST_CASE(weak_well_known_passwords_get_low_strength_score) {
    CHECK_EQ(fwcidx::scoreValueStrength("admin"), 3);
    CHECK_EQ(fwcidx::scoreValueStrength("123456"), 3);
    CHECK_TRUE(fwcidx::scoreValueStrength("X9#qp27vLm41!baZ") >= 8);
}

TEST_CASE(breakdown_records_all_five_dimensions) {
    const auto finding = makeFinding(
        fwcidx::CredentialType::ApiToken, fwcidx::Purpose::ServiceAuth,
        "api_token", "src/auth/client.cpp", "tok_abcdefghijklmnop1234");
    const fwcidx::ScoreBreakdown breakdown = fwcidx::scoreFinding(finding);
    CHECK_TRUE(breakdown.factors.count("type") == 1);
    CHECK_TRUE(breakdown.factors.count("variable_name") == 1);
    CHECK_TRUE(breakdown.factors.count("file_path") == 1);
    CHECK_TRUE(breakdown.factors.count("purpose") == 1);
    CHECK_TRUE(breakdown.factors.count("value_strength") == 1);
}
