#include <filesystem>
#include <fstream>

#include "fwcidx/masking.hpp"
#include "fwcidx/report.hpp"
#include "fwcidx/scanner.hpp"

#include "test_framework.hpp"

namespace {

void writeFile(const std::filesystem::path& path,
               const std::string& content) {
    std::filesystem::create_directories(path.parent_path());
    std::ofstream stream(path, std::ios::binary);
    stream << content;
}

const fwcidx::CredentialEntry* findHash(
    const std::vector<fwcidx::CredentialEntry>& entries,
    const std::string& hash) {
    for (const auto& entry : entries) {
        if (entry.valueHash == hash) {
            return &entry;
        }
    }
    return nullptr;
}

} // namespace

TEST_CASE(duplicate_values_merge_but_keep_every_location) {
    const auto root =
        std::filesystem::temp_directory_path() / "fwcidx_merge_test";
    std::filesystem::remove_all(root);
    writeFile(root / "etc/default/login.conf",
              "admin_password = \"SharedS3cret2026\"\n");
    writeFile(root / "src/debug/backdoor.cpp",
              "const char* pwd = \"SharedS3cret2026\";\n");

    fwcidx::CredentialScanner scanner;
    const fwcidx::CredentialIndex index = scanner.scan(root.string());

    const std::string hash =
        fwcidx::sha256Hex(fwcidx::normalizeValue("SharedS3cret2026"));
    const auto* entry = findHash(index.entries, hash);
    CHECK_TRUE(entry != nullptr);
    CHECK_EQ(entry->locations.size(), std::size_t(2));
    CHECK_EQ(index.summary.rawFindings, std::size_t(2));
    CHECK_EQ(index.summary.uniqueEntries, std::size_t(1));
    CHECK_TRUE(entry->fullValue.empty());
    CHECK_TRUE(entry->maskedValue.find("SharedS3cret") ==
               std::string::npos);
    for (const auto& location : entry->locations) {
        CHECK_TRUE(location.evidence.find("SharedS3cret2026") ==
                   std::string::npos);
    }
    std::filesystem::remove_all(root);
}

TEST_CASE(reveal_option_populates_full_value) {
    const auto root =
        std::filesystem::temp_directory_path() / "fwcidx_reveal_test";
    std::filesystem::remove_all(root);
    writeFile(root / "secret.env", "api_token = \"Tok3nWithRevealData99\"\n");

    fwcidx::ScanOptions options;
    options.revealValues = true;
    fwcidx::CredentialScanner scanner(options);
    const fwcidx::CredentialIndex index = scanner.scan(root.string());

    CHECK_EQ(index.entries.size(), std::size_t(1));
    CHECK_EQ(index.entries.front().fullValue, "Tok3nWithRevealData99");
    std::filesystem::remove_all(root);
}

TEST_CASE(json_report_never_emits_full_value_by_default) {
    const auto root =
        std::filesystem::temp_directory_path() / "fwcidx_json_test";
    std::filesystem::remove_all(root);
    writeFile(root / "config.ini",
              "password = \"Def4ultFactoryPwd\"\n");

    fwcidx::CredentialScanner scanner;
    const fwcidx::CredentialIndex index = scanner.scan(root.string());
    const std::string json = fwcidx::toJson(index);
    CHECK_TRUE(json.find("Def4ultFactoryPwd") == std::string::npos);
    CHECK_TRUE(json.find("masked_value") != std::string::npos);
    CHECK_TRUE(json.find("locations") != std::string::npos);
    std::filesystem::remove_all(root);
}

TEST_CASE(entries_are_sorted_by_descending_score) {
    const auto root =
        std::filesystem::temp_directory_path() / "fwcidx_sort_test";
    std::filesystem::remove_all(root);
    writeFile(root / "tests/fixture.conf",
              "test_token = \"aZ39pQ72vK51nM84rT06wL13cF97bH22\"\n");
    writeFile(root / "etc/default/factory.conf",
              "admin_password = \"ShippedDefaultPwd2026\"\n");

    fwcidx::CredentialScanner scanner;
    const fwcidx::CredentialIndex index = scanner.scan(root.string());
    CHECK_TRUE(index.entries.size() >= 2);
    for (std::size_t i = 1; i < index.entries.size(); ++i) {
        CHECK_TRUE(index.entries[i - 1].score >= index.entries[i].score);
    }
    std::filesystem::remove_all(root);
}
