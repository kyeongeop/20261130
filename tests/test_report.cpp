#include <sstream>
#include <string>

#include "fwcidx/report.hpp"

#include "test_framework.hpp"

namespace {

fwcidx::CredentialIndex sampleIndex() {
    fwcidx::CredentialIndex index;
    index.summary.filesScanned = 2;
    index.summary.rawFindings = 2;
    index.summary.uniqueEntries = 1;

    fwcidx::CredentialEntry entry;
    entry.type = fwcidx::CredentialType::Password;
    entry.purpose = fwcidx::Purpose::DefaultLogin;
    entry.valueHash = "deadbeef";
    entry.maskedValue = "Sh**********26";
    entry.fullValue = "ShippedDefaultPwd2026";
    entry.valueLength = 21;
    entry.score = 90;
    entry.severity = "critical";
    entry.factors["type"] = 20;

    fwcidx::SourceLocation first;
    first.path = "etc/default/a.conf";
    first.line = 3;
    first.column = 19;
    first.variable = "admin_password";
    first.evidence = "admin_password = Sh**********26";
    fwcidx::SourceLocation second = first;
    second.path = "src/debug/b.cpp";
    second.line = 7;
    entry.locations = {first, second};
    index.entries.push_back(std::move(entry));
    return index;
}

} // namespace

TEST_CASE(masked_json_omits_full_value_and_lists_all_locations) {
    const fwcidx::CredentialIndex index = sampleIndex();
    fwcidx::ReportOptions options;
    options.pretty = false;
    const std::string json = fwcidx::toJson(index, options);
    CHECK_TRUE(json.find("ShippedDefaultPwd2026") == std::string::npos);
    CHECK_TRUE(json.find("etc/default/a.conf") != std::string::npos);
    CHECK_TRUE(json.find("src/debug/b.cpp") != std::string::npos);
    CHECK_TRUE(json.find("\"masked\":true") != std::string::npos);
}

TEST_CASE(reveal_json_emits_full_value_and_marks_masked_false) {
    const fwcidx::CredentialIndex index = sampleIndex();
    fwcidx::ReportOptions options;
    options.revealValues = true;
    const std::string json = fwcidx::toJson(index, options);
    CHECK_TRUE(json.find("ShippedDefaultPwd2026") != std::string::npos);
    CHECK_TRUE(json.find("\"masked\": false") != std::string::npos);
}

TEST_CASE(text_report_contains_score_evidence_and_masking_notice) {
    const fwcidx::CredentialIndex index = sampleIndex();
    const std::string text = fwcidx::toText(index);
    CHECK_TRUE(text.find("score=90") != std::string::npos);
    CHECK_TRUE(text.find("critical") != std::string::npos);
    CHECK_TRUE(text.find("MASKED") != std::string::npos);
    CHECK_TRUE(text.find("ShippedDefaultPwd2026") == std::string::npos);
    CHECK_TRUE(text.find("etc/default/a.conf:3:19") != std::string::npos);
}
