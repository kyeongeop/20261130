#pragma once

#include "firmware_verifier/verifier.hpp"

#include <ctime>
#include <filesystem>
#include <optional>
#include <string>

namespace firmware_verifier {

struct CmsInspection {
  bool parsed = false;
  std::string error;
  int signer_count = 0;
  int signing_time_count = 0;
  int message_digest_count = 0;
  bool detached = false;
  std::optional<std::time_t> signing_time;
  std::string signing_time_text;
  std::string digest_algorithm;
  std::string signature_algorithm;
  std::optional<std::string> message_digest_hex;
};

struct CmsVerification {
  bool verified = false;
  std::string output;
};

struct ChainVerification {
  bool verified = false;
  std::string output;
};

std::string cms_input_format(const std::filesystem::path& signature);
CmsInspection inspect_cms(const std::filesystem::path& signature);
CmsVerification verify_cms_signature(
    const std::filesystem::path& signature, bool detached,
    const std::optional<std::filesystem::path>& signed_content,
    const std::filesystem::path& signer_certificate,
    const std::filesystem::path& extracted_content);
bool extract_embedded_certificates(const std::filesystem::path& signature,
                                   const std::filesystem::path& output);
SignerInfo read_signer_certificate(
    const std::filesystem::path& signer_certificate);
ChainVerification verify_certificate_chain(
    const std::filesystem::path& signer_certificate,
    const std::filesystem::path& embedded_certificates,
    const std::filesystem::path& trust_store, std::time_t verification_time);

}  // namespace firmware_verifier
