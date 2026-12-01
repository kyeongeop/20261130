#pragma once

#include <cstdint>
#include <optional>
#include <string>
#include <string_view>
#include <vector>

namespace fuzz_evidence {

// Logical evidence roles every fuzzing review package must account for.
// Keep these strings stable: they appear in manifest.json and are part of
// the package contract consumed by security reviewers.
enum class EvidenceRole {
    RunConfiguration,
    CrashLog,
    MinimizedInput,
    Statistics,
    BinaryDigest,
};

std::string role_name(EvidenceRole role);
std::string role_title(EvidenceRole role);

struct ArtifactSpec {
    EvidenceRole role;
    // Absolute path of the source artifact on the build machine. Nullopt
    // means the evidence was not available when the package was exported.
    std::optional<std::string> source_path;
    // Free-form explanation recorded for missing artifacts.
    std::string missing_reason;
};

struct ArtifactRecord {
    EvidenceRole role;
    std::string title;
    bool present = false;
    std::optional<std::string> source_path;
    std::string package_path;
    std::string marker_path;
    std::optional<std::uintmax_t> size_bytes;
    std::optional<std::string> sha256;
    std::string detail;
};

struct ExportOptions {
    std::string label;
    std::string output_dir;
    std::vector<ArtifactSpec> artifacts;
    // Binary path hashed into binary-digest.txt; nullopt marks it missing.
    std::optional<std::string> binary_path;
};

struct ExportResult {
    std::string package_root;
    std::string manifest_path;
    std::string checklist_path;
    std::string checksums_path;
    std::size_t present_count = 0;
    std::size_t missing_count = 0;
    bool complete() const { return missing_count == 0; }
};

// Copies (or explicitly marks) every requested artifact and writes
// manifest.json, README.md, CHECKLIST.md, binary-digest.txt and
// SHA256SUMS under options.output_dir. Throws std::runtime_error on I/O
// failures or an invalid artifact set.
ExportResult export_package(const ExportOptions& options);

// Document builders exposed for unit testing. The exporter itself only
// calls export_package, which owns the on-disk layout.
std::string build_manifest(const std::vector<ArtifactRecord>& records,
                           const std::string& label,
                           const std::string& created_utc,
                           const ExportResult& result,
                           const std::string& package_root);
std::string build_readme(const std::vector<ArtifactRecord>& records,
                         const std::string& label,
                         const std::string& created_utc,
                         const ExportResult& result,
                         const std::string& package_root,
                         std::string_view digest_text);
std::string build_checklist(const std::vector<ArtifactRecord>& records,
                            const std::string& label,
                            const std::string& created_utc,
                            const ExportResult& result,
                            const std::string& package_root);

}  // namespace fuzz_evidence
