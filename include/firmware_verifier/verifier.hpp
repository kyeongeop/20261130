#pragma once

#include <cstdint>
#include <ctime>
#include <filesystem>
#include <optional>
#include <string>
#include <string_view>
#include <vector>

namespace firmware_verifier {

enum class Verdict {
  valid,
  missing_signature,
  invalid_signature,
  untrusted,
  error
};

enum class CheckState { passed, failed, skipped };

struct CheckResult {
  std::string id;
  std::string title;
  CheckState state = CheckState::skipped;
  std::string summary;
  std::vector<std::string> details;
};

struct SignedFile {
  std::string path;
  std::uint64_t size = 0;
  std::string sha256;
};

struct SignerInfo {
  std::string subject;
  std::string issuer;
  std::string serial;
  std::string not_before;
  std::string not_after;
  std::string sha256_fingerprint;
  std::string digest_algorithm;
  std::string signature_algorithm;
};

struct VerifyOptions {
  std::filesystem::path input;
  std::optional<std::filesystem::path> signature;
  std::filesystem::path trust_store;
  std::optional<std::time_t> verification_time;
  std::uint32_t clock_skew_seconds = 300;
};

struct VerificationReport {
  Verdict verdict = Verdict::error;
  std::string input_path;
  std::string package_sha256;
  std::string mode;
  std::string product;
  std::string version;
  std::string signed_at;
  std::string verified_at;
  std::string trust_store;
  std::string trust_store_sha256;
  std::string error;
  SignerInfo signer;
  std::vector<CheckResult> checks;
  std::vector<SignedFile> files;
  std::vector<std::string> diagnostics;
};

std::string_view to_string(Verdict verdict);
std::string_view to_string(CheckState state);
int exit_code(Verdict verdict);

std::optional<std::time_t> parse_rfc3339_utc(std::string_view value);
std::string format_rfc3339_utc(std::time_t value);

VerificationReport verify_firmware(const VerifyOptions& options);

}  // namespace firmware_verifier
