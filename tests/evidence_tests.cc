#include <array>
#include <cstdint>
#include <cstdlib>
#include <filesystem>
#include <fstream>
#include <iostream>
#include <optional>
#include <sstream>
#include <string>
#include <vector>

#include "fuzz_evidence/evidence.hpp"
#include "fuzz_evidence/sha256.hpp"

namespace fs = std::filesystem;

namespace {

int g_failures = 0;

void check(bool condition, const std::string& message) {
    if (!condition) {
        std::cerr << "FAIL: " << message << '\n';
        ++g_failures;
    }
}

std::string read_text(const fs::path& path) {
    std::ifstream stream(path, std::ios::binary);
    std::ostringstream buffer;
    buffer << stream.rdbuf();
    return buffer.str();
}

void write_text(const fs::path& path, const std::string& contents) {
    fs::create_directories(path.parent_path());
    std::ofstream stream(path, std::ios::binary);
    stream << contents;
}

bool contains(std::string_view haystack, std::string_view needle) {
    return haystack.find(needle) != std::string_view::npos;
}

// NIST CAVS SHA-256 short message vector ("abc").
void test_sha256_known_answer() {
    const std::string digest =
        fuzz_evidence::sha256_hex("abc");
    check(digest ==
              "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f2"
              "0015ad",
          "SHA-256 of abc must match the NIST test vector");

    const std::string empty =
        fuzz_evidence::sha256_hex("");
    check(empty ==
              "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b785"
              "2b855",
          "SHA-256 of the empty string must match the NIST test vector");

    fuzz_evidence::Sha256 hasher;
    hasher.update("ab");
    hasher.update("c");
    check(fuzz_evidence::to_hex(hasher.finish()) ==
              "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f2"
              "0015ad",
          "streaming SHA-256 must equal the one-shot digest");
}

fs::path make_workdir() {
    const fs::path base =
        fs::temp_directory_path() / "fuzz-evidence-tests";
    fs::remove_all(base);
    fs::create_directories(base);
    return base;
}

fuzz_evidence::ExportOptions base_options(const fs::path& work) {
    fuzz_evidence::ExportOptions options;
    options.label = "unit-test-package";
    options.output_dir = (work / "package").string();
    options.binary_path = (work / "target.bin").string();

    write_text(work / "target.bin", std::string("binary-bytes", 12));
    write_text(work / "run-config.json",
               "{\"fuzzing_engine\":\"libFuzzer\"}");
    write_text(work / "crash.log", "ERROR: AddressSanitizer: test\n");
    write_text(work / "minimized.bin", std::string("FZEV", 4));
    write_text(work / "statistics.txt",
               "stat::number_of_executed_units: 42\n");

    using Role = fuzz_evidence::EvidenceRole;
    options.artifacts = {
        {Role::RunConfiguration, (work / "run-config.json").string(), ""},
        {Role::CrashLog, (work / "crash.log").string(), ""},
        {Role::MinimizedInput, (work / "minimized.bin").string(), ""},
        {Role::Statistics, (work / "statistics.txt").string(), ""},
        {Role::BinaryDigest, std::nullopt, ""},
    };
    return options;
}

}  // namespace

int main() {
    test_sha256_known_answer();
    const fs::path work = make_workdir();

    // Complete package: every role present, checksums must verify.
    {
        fuzz_evidence::ExportOptions options = base_options(work);
        const fuzz_evidence::ExportResult result =
            fuzz_evidence::export_package(options);
        check(result.complete(), "all-supplied package must be complete");
        check(result.missing_count == 0 && result.present_count == 5,
              "complete package must report five present artifacts");

        const fs::path root = result.package_root;
        check(fs::exists(root / "manifest.json"),
              "manifest.json must be written");
        check(fs::exists(root / "CHECKLIST.md"),
              "CHECKLIST.md must be written");
        check(fs::exists(root / "SHA256SUMS"),
              "SHA256SUMS must be written");
        check(fs::exists(root / "binary-digest.txt"),
              "binary-digest.txt must be written");
        check(fs::exists(root / "artifacts" / "minimized-input.bin"),
              "minimized input must be copied into artifacts/");

        const std::string manifest = read_text(root / "manifest.json");
        check(contains(manifest, "\"status\": \"complete\""),
              "manifest must record complete status");
        check(contains(manifest, "fuzz-evidence-package/v1"),
              "manifest must use the package v1 schema");

        const std::string checklist = read_text(root / "CHECKLIST.md");
        check(contains(checklist, "Package status: **COMPLETE**"),
              "checklist must announce COMPLETE");
        check(!contains(checklist, "[BLOCKED]"),
              "complete package checklist must have no blocked items");

        const std::string readme = read_text(root / "README.md");
        check(contains(readme, "## Binary digest"),
              "README must include the binary digest section");
    }

    // Incomplete package: missing roles get markers and blocked items.
    {
        fuzz_evidence::ExportOptions options = base_options(work);
        options.label = "unit-test-missing";
        options.output_dir = (work / "package-missing").string();
        options.binary_path = std::nullopt;
        for (auto& artifact : options.artifacts) {
            if (artifact.role ==
                    fuzz_evidence::EvidenceRole::MinimizedInput ||
                artifact.role ==
                    fuzz_evidence::EvidenceRole::BinaryDigest) {
                artifact.source_path = std::nullopt;
                artifact.missing_reason = "intentional test gap";
            }
        }
        const fuzz_evidence::ExportResult result =
            fuzz_evidence::export_package(options);
        check(!result.complete(),
              "package with gaps must report incomplete");
        check(result.missing_count == 2,
              "two missing roles must be counted");

        const fs::path root = result.package_root;
        check(fs::exists(root / "missing" /
                         "minimized-input.missing.txt"),
              "missing minimized input must leave a marker file");
        check(fs::exists(root / "missing" / "binary.missing.txt"),
              "missing binary digest must leave a marker file");
        const std::string manifest = read_text(root / "manifest.json");
        check(contains(manifest, "\"status\": \"missing\""),
              "manifest must record missing status entries");
        check(contains(manifest, "intentional test gap"),
              "manifest must carry the missing reason");
        const std::string checklist = read_text(root / "CHECKLIST.md");
        check(contains(checklist, "Package status: **INCOMPLETE**"),
              "checklist must announce INCOMPLETE");
        check(contains(checklist, "[BLOCKED]"),
              "checklist must block reproduction on missing evidence");
    }

    // Re-exporting must overwrite deterministically and keep every hashed
    // file consistent with SHA256SUMS.
    {
        fuzz_evidence::ExportOptions options = base_options(work);
        options.output_dir = (work / "package-repeat").string();
        const fuzz_evidence::ExportResult first =
            fuzz_evidence::export_package(options);
        const std::string first_checksums =
            read_text(first.checksums_path);
        const fuzz_evidence::ExportResult second =
            fuzz_evidence::export_package(options);
        check(first_checksums == read_text(second.checksums_path),
              "repeated exports must produce identical checksums");
    }

    if (g_failures != 0) {
        std::cerr << g_failures << " test(s) failed\n";
        return EXIT_FAILURE;
    }
    std::cout << "all fuzz-evidence tests passed\n";
    return EXIT_SUCCESS;
}
