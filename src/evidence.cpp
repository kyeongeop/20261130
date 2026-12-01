#include "fuzz_evidence/evidence.hpp"

#include <algorithm>
#include <array>
#include <chrono>
#include <ctime>
#include <filesystem>
#include <fstream>
#include <iomanip>
#include <set>
#include <sstream>
#include <stdexcept>

#include "fuzz_evidence/sha256.hpp"

namespace fuzz_evidence {
namespace fs = std::filesystem;
namespace {

constexpr const char* kSchema = "fuzz-evidence-package/v1";
constexpr const char* kGeneratorName = "fuzz-evidence";
constexpr const char* kGeneratorVersion = "0.1.0";

std::string read_file(const fs::path& path) {
    std::ifstream stream(path, std::ios::binary);
    if (!stream) {
        throw std::runtime_error("cannot read file: " + path.string());
    }
    std::ostringstream buffer;
    buffer << stream.rdbuf();
    return buffer.str();
}

void write_file(const fs::path& path, std::string_view contents) {
    fs::create_directories(path.parent_path());
    std::ofstream stream(path, std::ios::binary | std::ios::trunc);
    if (!stream) {
        throw std::runtime_error("cannot write file: " + path.string());
    }
    stream.write(contents.data(),
                 static_cast<std::streamsize>(contents.size()));
    if (!stream) {
        throw std::runtime_error("write failed: " + path.string());
    }
}

std::string json_escape(std::string_view value) {
    std::string out;
    out.reserve(value.size() + 2);
    for (char ch : value) {
        switch (ch) {
            case '"':
                out += "\\\"";
                break;
            case '\\':
                out += "\\\\";
                break;
            case '\n':
                out += "\\n";
                break;
            case '\r':
                out += "\\r";
                break;
            case '\t':
                out += "\\t";
                break;
            default:
                if (static_cast<unsigned char>(ch) < 0x20) {
                    std::ostringstream escaped;
                    escaped << "\\u" << std::hex << std::setw(4)
                            << std::setfill('0')
                            << static_cast<int>(static_cast<unsigned char>(ch));
                    out += escaped.str();
                } else {
                    out += ch;
                }
        }
    }
    return out;
}

std::string json_string_or_null(const std::optional<std::string>& value) {
    if (!value) {
        return "null";
    }
    return "\"" + json_escape(*value) + "\"";
}

std::string json_number_or_null(const std::optional<std::uintmax_t>& value) {
    return value ? std::to_string(*value) : "null";
}

std::string json_hash_or_null(const std::optional<std::string>& value) {
    return value ? ("\"" + *value + "\"") : "null";
}

std::string utc_timestamp() {
    const auto now = std::chrono::system_clock::now();
    const std::time_t raw = std::chrono::system_clock::to_time_t(now);
    std::tm broken{};
#if defined(_WIN32)
    gmtime_s(&broken, &raw);
#else
    gmtime_r(&raw, &broken);
#endif
    std::ostringstream out;
    out << std::put_time(&broken, "%Y-%m-%dT%H:%M:%SZ");
    return out.str();
}

std::string default_package_path(EvidenceRole role) {
    switch (role) {
        case EvidenceRole::RunConfiguration:
            return "artifacts/run-config.json";
        case EvidenceRole::CrashLog:
            return "artifacts/crash.log";
        case EvidenceRole::MinimizedInput:
            return "artifacts/minimized-input.bin";
        case EvidenceRole::Statistics:
            return "artifacts/statistics.txt";
        case EvidenceRole::BinaryDigest:
            return "binary-digest.txt";
    }
    throw std::runtime_error("unknown evidence role");
}

std::string marker_name(EvidenceRole role) {
    switch (role) {
        case EvidenceRole::RunConfiguration:
            return "missing/run-config.missing.txt";
        case EvidenceRole::CrashLog:
            return "missing/crash-log.missing.txt";
        case EvidenceRole::MinimizedInput:
            return "missing/minimized-input.missing.txt";
        case EvidenceRole::Statistics:
            return "missing/statistics.missing.txt";
        case EvidenceRole::BinaryDigest:
            return "missing/binary.missing.txt";
    }
    throw std::runtime_error("unknown evidence role");
}

std::string missing_marker(const ArtifactRecord& record,
                           std::string_view package_root) {
    std::ostringstream out;
    out << "FUZZ EVIDENCE ARTIFACT MISSING\n"
        << "role: " << role_name(record.role) << '\n'
        << "title: " << record.title << '\n'
        << "requested_source: "
        << (record.source_path ? *record.source_path : "null") << '\n'
        << "reason: " << record.detail << "\n\n"
        << "This placeholder is part of the evidence package at "
        << package_root << ".\n"
        << "Do not treat a missing artifact as a clean result. Obtain the\n"
        << "source artifact and rerun the exporter before verification.\n";
    return out.str();
}

}  // namespace

std::string role_name(EvidenceRole role) {
    switch (role) {
        case EvidenceRole::RunConfiguration:
            return "run_configuration";
        case EvidenceRole::CrashLog:
            return "crash_log";
        case EvidenceRole::MinimizedInput:
            return "minimized_input";
        case EvidenceRole::Statistics:
            return "statistics";
        case EvidenceRole::BinaryDigest:
            return "binary_digest";
    }
    throw std::runtime_error("unknown evidence role");
}

std::string role_title(EvidenceRole role) {
    switch (role) {
        case EvidenceRole::RunConfiguration:
            return "Run configuration";
        case EvidenceRole::CrashLog:
            return "Crash log";
        case EvidenceRole::MinimizedInput:
            return "Minimized input";
        case EvidenceRole::Statistics:
            return "Fuzzing statistics";
        case EvidenceRole::BinaryDigest:
            return "Binary SHA-256 digest";
    }
    throw std::runtime_error("unknown evidence role");
}

namespace {

std::string manifest_record_json(const ArtifactRecord& record) {
    std::ostringstream out;
    out << "    {\n"
        << "      \"role\": \"" << role_name(record.role) << "\",\n"
        << "      \"title\": \"" << json_escape(record.title) << "\",\n"
        << "      \"status\": "
        << (record.present ? "\"present\"" : "\"missing\"") << ",\n"
        << "      \"source_path\": "
        << json_string_or_null(record.source_path) << ",\n"
        << "      \"package_path\": "
        << (record.present ? json_string_or_null(record.package_path)
                           : std::string("null"))
        << ",\n"
        << "      \"marker_path\": \"" << record.marker_path << "\",\n"
        << "      \"size_bytes\": "
        << json_number_or_null(record.size_bytes) << ",\n"
        << "      \"sha256\": " << json_hash_or_null(record.sha256)
        << ",\n"
        << "      \"detail\": \"" << json_escape(record.detail) << "\"\n"
        << "    }";
    return out.str();
}

}  // namespace

std::string build_manifest(const std::vector<ArtifactRecord>& records,
                           const std::string& label,
                           const std::string& created_utc,
                           const ExportResult& result,
                           const std::string& package_root) {
    std::ostringstream out;
    out << "{\n"
        << "  \"schema\": \"" << kSchema << "\",\n"
        << "  \"created_utc\": \"" << created_utc << "\",\n"
        << "  \"label\": \"" << json_escape(label) << "\",\n"
        << "  \"generator\": {\n"
        << "    \"name\": \"" << kGeneratorName << "\",\n"
        << "    \"version\": \"" << kGeneratorVersion << "\"\n"
        << "  },\n"
        << "  \"status\": "
        << (result.complete() ? "\"complete\"" : "\"incomplete\"")
        << ",\n"
        << "  \"verification\": {\n"
        << "    \"checklist\": \"CHECKLIST.md\",\n"
        << "    \"checksums\": \"SHA256SUMS\",\n"
        << "    \"independent\": true\n"
        << "  },\n"
        << "  \"package_root\": \""
        << json_escape(package_root) << "\",\n";

    const auto split_role = [&](EvidenceRole role) {
        std::vector<const ArtifactRecord*> matched;
        for (const ArtifactRecord& record : records) {
            if (record.role == role) {
                matched.push_back(&record);
            }
        }
        return matched;
    };

    const auto binary = split_role(EvidenceRole::BinaryDigest);
    out << "  \"artifacts\": [\n";
    bool first = true;
    for (const ArtifactRecord& record : records) {
        if (record.role == EvidenceRole::BinaryDigest) {
            continue;
        }
        out << (first ? "" : ",\n") << manifest_record_json(record);
        first = false;
    }
    out << "\n  ],\n  \"binary\": [\n";
    for (std::size_t i = 0; i < binary.size(); ++i) {
        out << (i == 0 ? "" : ",\n") << manifest_record_json(*binary[i]);
    }
    out << "\n  ],\n"
        << "  \"summary\": {\n"
        << "    \"artifact_count\": " << records.size() << ",\n"
        << "    \"present_count\": " << result.present_count << ",\n"
        << "    \"missing_count\": " << result.missing_count << ",\n"
        << "    \"package_files_hashed_in\": \"SHA256SUMS\"\n"
        << "  }\n}\n";
    return out.str();
}

std::string build_readme(const std::vector<ArtifactRecord>& records,
                         const std::string& label,
                         const std::string& created_utc,
                         const ExportResult& result,
                         const std::string& package_root,
                         std::string_view digest_text) {
    std::ostringstream out;
    out << "# Fuzz Evidence Package\n\n"
        << "- Status: **"
        << (result.complete() ? "COMPLETE" : "INCOMPLETE") << "**\n"
        << "- Label: `" << label << "`\n"
        << "- Created (UTC): `" << created_utc << "`\n"
        << "- Package root: `" << package_root << "`\n"
        << "- Generator: " << kGeneratorName << " " << kGeneratorVersion
        << "\n\n## Evidence inventory\n\n"
        << "| Role | Status | Package location | SHA-256 |\n"
        << "|---|---|---|---|\n";
    for (const ArtifactRecord& record : records) {
        out << "| " << role_name(record.role) << " | "
            << (record.present ? "present" : "**missing**") << " | ";
        if (record.present) {
            out << "`" << record.package_path << "`";
        } else {
            out << "`" << record.marker_path << " (placeholder)`";
        }
        out << " | "
            << (record.sha256 ? *record.sha256 : std::string("n/a"))
            << " |\n";
    }

    const bool has_missing = result.missing_count > 0;
    out << "\n## Missing evidence\n\n";
    if (!has_missing) {
        out << "All required evidence roles are present. The exporter "
               "removes stale markers on every run, so no `missing/` "
               "entries apply to this package.\n";
    } else {
        out << "This package is incomplete. Missing artifacts are "
               "represented by `.missing.txt` placeholders and by "
               "`\"status\": \"missing\"` entries in `manifest.json`. Do "
               "not accept a fuzzing conclusion while any item below is "
               "unresolved.\n\n";
        for (const ArtifactRecord& record : records) {
            if (!record.present) {
                out << "- `" << role_name(record.role) << "`: "
                    << (record.detail.empty() ? "no reason recorded"
                                             : record.detail)
                    << '\n';
            }
        }
    }

    out << "\n## Binary digest\n\n```\n" << digest_text << "```\n"
        << "\n## Verification\n\n"
        << "Use `CHECKLIST.md` as an independent review checklist, then "
           "run:\n\n```sh\ncd \""
        << package_root << "\"\n"
        << "sha256sum --check --strict SHA256SUMS\n```\n";
    return out.str();
}

std::string build_checklist(const std::vector<ArtifactRecord>& records,
                            const std::string& label,
                            const std::string& created_utc,
                            const ExportResult& result,
                            const std::string& package_root) {
    std::ostringstream out;
    out << "# Independent Verification Checklist\n\n"
        << "> Package status: **"
        << (result.complete() ? "COMPLETE" : "INCOMPLETE") << "**  \n"
        << "> Label: `" << label << "`  \n"
        << "> Created (UTC): `" << created_utc << "`  \n"
        << "> Package root: `" << package_root << "`\n\n"
        << "A checked box is only valid after the command or review is\n"
           "performed against this package. A missing item is blocking.\n\n"
           "## 1. Package integrity\n\n"
        << "- [ ] Change to the package root: `cd '"
        << package_root << "'`\n"
        << "- [ ] Run `sha256sum --check --strict SHA256SUMS`; every line "
           "must report `OK`.\n"
        << "- [ ] Confirm that `SHA256SUMS` was received over a trusted "
           "channel or has a detached signature. The checksum file cannot "
           "authenticate itself.\n"
        << "- [ ] Confirm `manifest.json`, `CHECKLIST.md`, and "
           "`binary-digest.txt` are listed in `SHA256SUMS`.\n\n"
           "## 2. Inventory and missing evidence\n\n"
        << "- [ ] Open `manifest.json` and verify every required role has "
           "`status` equal to `present` or `missing`, with no other "
           "value.\n"
        << "- [ ] For every `missing` entry, locate its `.missing.txt` "
           "marker or missing digest record and confirm the stated "
           "reason.\n"
        << "- [ ] Do not approve the fuzzing conclusion while any required "
           "entry is `missing`.\n\n";

    for (const ArtifactRecord& record : records) {
        if (record.present) {
            out << "- [ ] `" << role_name(record.role) << "` is present. "
                << "Verify SHA-256 `" << record.sha256.value()
                << "` and size " << record.size_bytes.value()
                << " bytes at `"
                << (record.role == EvidenceRole::BinaryDigest
                        ? std::string("binary-digest.txt")
                        : record.package_path)
                << "`.\n";
        } else {
            out << "- [BLOCKED] `" << role_name(record.role)
                << "` is missing. Reason: "
                << (record.detail.empty() ? "not recorded" : record.detail)
                << ".\n";
        }
    }

    out << "\n## 3. Run configuration review\n\n"
        << "- [ ] Review `artifacts/run-config.json` and confirm the fuzz "
           "command, corpus, dictionary, run count, timeout, and artifact "
           "prefix are recorded.\n"
        << "- [ ] Confirm the build uses C++20 and Clang/libFuzzer with "
           "both AddressSanitizer and UndefinedBehaviorSanitizer.\n"
        << "- [ ] Confirm the recorded compiler, flags, environment "
           "variables, and binary path match the reviewed test run.\n\n"
           "## 4. Crash and minimized input reproduction\n\n";

    const ArtifactRecord* crash = nullptr;
    const ArtifactRecord* minimized = nullptr;
    const ArtifactRecord* binary = nullptr;
    for (const ArtifactRecord& record : records) {
        if (record.role == EvidenceRole::CrashLog) {
            crash = &record;
        } else if (record.role == EvidenceRole::MinimizedInput) {
            minimized = &record;
        } else if (record.role == EvidenceRole::BinaryDigest) {
            binary = &record;
        }
    }
    if (crash && crash->present && minimized && minimized->present &&
        binary && binary->present) {
        out << "- [ ] Inspect `artifacts/crash.log` and record the "
               "sanitizer error class, top stack frame, and exit code.\n"
            << "- [ ] Verify the minimized input is "
            << minimized->size_bytes.value()
            << " bytes with SHA-256 `" << minimized->sha256.value()
            << "`.\n"
            << "- [ ] Reproduce from the reviewed binary:\n\n```sh\n"
            << "ASAN_OPTIONS=abort_on_error=1:detect_leaks=0:symbolize=1 "
               "\\\n"
            << "UBSAN_OPTIONS=halt_on_error=1:print_stacktrace=1 \\\n"
            << "'" << binary->source_path.value()
            << "' 'artifacts/minimized-input.bin'\n```\n"
            << "- [ ] Confirm the reproduced sanitizer report matches the "
               "provided crash log. A different crash is a new finding, "
               "not confirmation of this one.\n";
    } else {
        out << "- [BLOCKED] Reproduction cannot be completed because the "
               "crash log, minimized input, or source binary is missing.\n";
    }

    out << "\n## 5. Binary digest review\n\n";
    if (binary && binary->present) {
        out << "- [ ] Run `sha256sum -- '"
            << binary->source_path.value() << "'` and compare it with `"
            << binary->sha256.value()
            << "` in `binary-digest.txt`.\n"
            << "- [ ] Confirm the binary size is "
            << binary->size_bytes.value()
            << " bytes and that the binary matches the binary used for the "
               "crash reproduction.\n";
    } else {
        out << "- [BLOCKED] Binary digest is missing; provenance cannot be "
               "verified.\n";
    }
    out << "- [ ] Record binary provenance (build target, commit, "
           "compiler, and sanitizer runtime versions) in the review "
           "notes.\n\n"
           "## 6. Fuzzing statistics review\n\n"
        << "- [ ] Review `artifacts/statistics.txt` and record executed "
           "units, run time, coverage, features, and crash count.\n"
        << "- [ ] Confirm the statistics correspond to the command and "
           "binary recorded in the run configuration.\n"
        << "- [ ] Re-run the recorded configuration when practical and "
           "explain any differences in corpus growth or coverage.\n\n"
           "## 7. Review decision\n\n"
        << "- [ ] Mark the conclusion `REPRODUCED` only when all required "
           "evidence is present, integrity checks pass, and the minimized "
           "input reproduces the same sanitizer finding.\n"
        << "- [ ] Mark the conclusion `INCOMPLETE` if any item is missing "
           "or cannot be independently verified.\n"
        << "- [ ] Record reviewer name, review time (UTC), commands run, "
           "observed output, and any deviations from the configuration.\n";
    return out.str();
}

ExportResult export_package(const ExportOptions& options) {
    if (options.label.empty()) {
        throw std::runtime_error("package label must not be empty");
    }
    if (options.artifacts.empty()) {
        throw std::runtime_error("at least one artifact is required");
    }

    std::set<EvidenceRole> seen;
    for (const ArtifactSpec& spec : options.artifacts) {
        if (!seen.insert(spec.role).second) {
            throw std::runtime_error("duplicate artifact role: " +
                                     role_name(spec.role));
        }
    }

    const fs::path root = fs::absolute(options.output_dir);
    fs::create_directories(root / "artifacts");
    fs::create_directories(root / "missing");
    // Re-exporting over an old package must not leave stale markers from
    // a previous run: every .missing.txt file is regenerated below only
    // for roles that are actually missing this time.
    fs::remove_all(root / "missing");
    fs::create_directories(root / "missing");
    fs::remove_all(root / "artifacts");
    fs::create_directories(root / "artifacts");

    const std::string created = utc_timestamp();
    std::vector<ArtifactRecord> records;
    records.reserve(options.artifacts.size());
    std::vector<std::pair<std::string, std::string>> checksum_entries;

    for (const ArtifactSpec& spec : options.artifacts) {
        if (spec.role == EvidenceRole::BinaryDigest) {
            // The binary digest is derived below, not copied as a blob.
            continue;
        }
        ArtifactRecord record;
        record.role = spec.role;
        record.title = role_title(spec.role);
        record.package_path = default_package_path(spec.role);
        record.marker_path = marker_name(spec.role);
        record.detail = spec.missing_reason;

        const bool has_source =
            spec.source_path && !spec.source_path->empty() &&
            fs::exists(*spec.source_path) &&
            fs::is_regular_file(*spec.source_path);

        if (has_source) {
            const fs::path source = *spec.source_path;
            const fs::path destination = root / record.package_path;
            fs::create_directories(destination.parent_path());
            fs::copy_file(source, destination,
                          fs::copy_options::overwrite_existing);
            fs::remove(root / record.marker_path);

            const std::string contents = read_file(destination);
            record.present = true;
            record.source_path = fs::absolute(source).string();
            record.size_bytes = fs::file_size(destination);
            record.sha256 = sha256_hex(contents);
            checksum_entries.emplace_back(record.package_path,
                                          *record.sha256);
        } else {
            record.present = false;
            record.source_path = spec.source_path;
            const fs::path marker = root / record.marker_path;
            const std::string marker_text =
                missing_marker(record, root.string());
            write_file(marker, marker_text);
            checksum_entries.emplace_back(
                record.marker_path, sha256_hex(marker_text));
        }
        records.push_back(record);
    }

    // Binary digest is a derived text record rather than a copied blob.
    ArtifactRecord binary_record;
    binary_record.role = EvidenceRole::BinaryDigest;
    binary_record.title = role_title(EvidenceRole::BinaryDigest);
    binary_record.package_path =
        default_package_path(EvidenceRole::BinaryDigest);
    binary_record.marker_path =
        marker_name(EvidenceRole::BinaryDigest);
    for (const ArtifactSpec& spec : options.artifacts) {
        if (spec.role == EvidenceRole::BinaryDigest) {
            binary_record.detail = spec.missing_reason;
            binary_record.source_path = spec.source_path;
            break;
        }
    }

    std::ostringstream digest_text;
    digest_text << "algorithm: sha256\n";
    if (options.binary_path && fs::exists(*options.binary_path) &&
        fs::is_regular_file(*options.binary_path)) {
        const fs::path binary = *options.binary_path;
        const std::string contents = read_file(binary);
        binary_record.present = true;
        binary_record.source_path = fs::absolute(binary).string();
        binary_record.size_bytes = fs::file_size(binary);
        binary_record.sha256 = sha256_hex(contents);
        binary_record.detail.clear();
        fs::remove(root / binary_record.marker_path);
        digest_text << "status: present\n"
                    << "source: \"" << binary_record.source_path.value()
                    << "\"\n"
                    << "size_bytes: " << *binary_record.size_bytes << '\n'
                    << "sha256: " << *binary_record.sha256 << '\n';
    } else {
        binary_record.present = false;
        binary_record.source_path = options.binary_path;
        binary_record.detail =
            binary_record.detail.empty()
                ? "binary path was not supplied or does not exist"
                : binary_record.detail;
        digest_text << "status: missing\n"
                    << "source: "
                    << (options.binary_path ? *options.binary_path : "null")
                    << '\n'
                    << "size_bytes: null\n"
                    << "sha256: null\n"
                    << "reason: " << binary_record.detail << '\n';
        const fs::path marker = root / binary_record.marker_path;
        const std::string marker_text =
            missing_marker(binary_record, root.string());
        write_file(marker, marker_text);
        checksum_entries.emplace_back(
            binary_record.marker_path, sha256_hex(marker_text));
    }
    const std::string digest_contents = digest_text.str();
    write_file(root / "binary-digest.txt", digest_contents);
    records.push_back(binary_record);

    ExportResult result;
    result.package_root = root.string();
    for (const ArtifactRecord& record : records) {
        if (record.present) {
            ++result.present_count;
        } else {
            ++result.missing_count;
        }
    }

    write_file(root / "manifest.json",
               build_manifest(records, options.label, created, result,
                              root.string()));
    write_file(root / "README.md",
               build_readme(records, options.label, created, result, root,
                            digest_contents));
    write_file(root / "CHECKLIST.md",
               build_checklist(records, options.label, created, result,
                               root.string()));

    std::ostringstream checksums;
    std::vector<std::string> ordered_paths;
    // Empty marker directories add noise to a COMPLETE package; drop them
    // only when they contain nothing (all roles were present).
    if (fs::is_empty(root / "missing")) {
        fs::remove(root / "missing");
    }
    for (const auto& entry : checksum_entries) {
        ordered_paths.push_back(entry.first);
    }
    for (const char* top_file :
         {"manifest.json", "README.md", "CHECKLIST.md",
          "binary-digest.txt"}) {
        ordered_paths.emplace_back(top_file);
    }
    std::sort(ordered_paths.begin(), ordered_paths.end());
    ordered_paths.erase(
        std::unique(ordered_paths.begin(), ordered_paths.end()),
        ordered_paths.end());
    for (const std::string& relative : ordered_paths) {
        const std::string contents = read_file(root / relative);
        checksums << sha256_hex(contents) << "  " << relative << '\n';
    }
    write_file(root / "SHA256SUMS", checksums.str());

    result.manifest_path = (root / "manifest.json").string();
    result.checklist_path = (root / "CHECKLIST.md").string();
    result.checksums_path = (root / "SHA256SUMS").string();
    return result;
}

}  // namespace fuzz_evidence
