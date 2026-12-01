#include <string>

#include "fwcidx/hashing.hpp"
#include "fwcidx/masking.hpp"

#include "test_framework.hpp"

TEST_CASE(mask_short_values_hides_everything) {
    CHECK_EQ(fwcidx::maskValue("ab"), "**");
    CHECK_EQ(fwcidx::maskValue("admin"), "ad*in");
}

TEST_CASE(mask_long_value_keeps_edges_only) {
    const std::string masked = fwcidx::maskValue("supersecretvalue123");
    CHECK_EQ(masked.substr(0, 2), "su");
    CHECK_EQ(masked.substr(masked.size() - 2), "23");
    CHECK_TRUE(masked.find("supersecret") == std::string::npos);
}

TEST_CASE(mask_evidence_replaces_full_secret) {
    const std::string line =
        "static const char* token = \"abcdefghijklmnop1234\";";
    const std::string redacted =
        fwcidx::maskEvidence(line, "abcdefghijklmnop1234");
    CHECK_TRUE(redacted.find("abcdefghijklmnop1234") == std::string::npos);
    CHECK_TRUE(redacted.find('*') != std::string::npos);
}

TEST_CASE(normalize_strips_quotes_and_lowercases_hex) {
    CHECK_EQ(fwcidx::normalizeValue("  \"ABCD1234EF567890\"  "),
             "abcd1234ef567890");
    CHECK_EQ(fwcidx::normalizeValue("PlainTextValue"), "PlainTextValue");
}

TEST_CASE(sha256_matches_known_digest) {
    CHECK_EQ(fwcidx::sha256Hex("abc"),
             "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad");
    CHECK_EQ(fwcidx::sha256Hex("").size(), std::size_t(64));
}

TEST_CASE(severity_bands_are_ordered) {
    CHECK_EQ(fwcidx::severityFor(90), "critical");
    CHECK_EQ(fwcidx::severityFor(75), "high");
    CHECK_EQ(fwcidx::severityFor(50), "medium");
    CHECK_EQ(fwcidx::severityFor(10), "low");
}
