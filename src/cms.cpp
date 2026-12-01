#include "cms.hpp"

#include "cms_parse.hpp"
#include "process.hpp"

#include <array>
#include <filesystem>
#include <fstream>
#include <stdexcept>
#include <string>
#include <string_view>
#include <vector>

#ifndef FW_OPENSSL_EXECUTABLE
#define FW_OPENSSL_EXECUTABLE "openssl"
#endif

namespace firmware_verifier {
namespace {

std::string openssl_program() { return FW_OPENSSL_EXECUTABLE; }

std::string input_format_flag(const std::filesystem::path& signature) {
  std::ifstream input(signature, std::ios::binary);
  if (!input) {
    throw std::runtime_error("cannot open signature: " + signature.string());
  }
  std::array<char, 32> prefix{};
  input.read(prefix.data(), static_cast<std::streamsize>(prefix.size()));
  const auto count = input.gcount();
  const std::string_view start(prefix.data(), static_cast<std::size_t>(count));
  return start.starts_with("-----BEGIN") ? "PEM" : "DER";
}

std::string run_openssl(std::vector<std::string> arguments) {
  arguments.insert(arguments.begin(), openssl_program());
  auto result = run_process(arguments);
  if (!result.started) {
    throw std::runtime_error(result.output);
  }
  return result.output;
}

}  // namespace

std::string cms_input_format(const std::filesystem::path& signature) {
  return input_format_flag(signature);
}

CmsInspection inspect_cms(const std::filesystem::path& signature) {
  CmsInspection inspection;
  ProcessResult command;
  try {
    const auto format = input_format_flag(signature);
    command = run_process({openssl_program(), "cms", "-cmsout", "-print",
                           "-inform", format, "-in", signature.string()});
  } catch (const std::exception& error) {
    inspection.error = error.what();
    return inspection;
  }
  if (!command.started) {
    inspection.error = command.output;
    return inspection;
  }
  if (command.exit_code != 0) {
    inspection.error = command.output.empty()
                           ? "OpenSSL could not parse the CMS signature"
                           : command.output;
    return inspection;
  }
  return parse_cms_print(command.output);
}

CmsVerification verify_cms_signature(
    const std::filesystem::path& signature, bool detached,
    const std::optional<std::filesystem::path>& signed_content,
    const std::filesystem::path& signer_certificate,
    const std::filesystem::path& extracted_content) {
  CmsVerification verification;
  try {
    const auto format = input_format_flag(signature);
    std::vector<std::string> arguments = {
        openssl_program(), "cms", "-verify", "-binary", "-inform", format,
        "-in", signature.string()};
    if (detached && signed_content) {
      arguments.insert(arguments.end(),
                       {"-content", signed_content->string()});
    }
    arguments.insert(arguments.end(),
                     {"-noverify", "-signer", signer_certificate.string(),
                      "-out", extracted_content.string()});
    auto command = run_process(arguments);
    verification.verified = command.started && command.exit_code == 0 &&
                            std::filesystem::exists(signer_certificate);
    verification.output = command.output;
    return verification;
  } catch (const std::exception& error) {
    verification.output = error.what();
    return verification;
  }
}

bool extract_embedded_certificates(const std::filesystem::path& signature,
                                   const std::filesystem::path& output) {
  try {
    const auto format = input_format_flag(signature);
    const auto command = run_process(
        {openssl_program(), "cms", "-cmsout", "-inform", format, "-in",
         signature.string(), "-certsout", output.string(), "-out",
         "/dev/null"});
    return command.started && command.exit_code == 0 &&
           std::filesystem::exists(output);
  } catch (const std::exception&) {
    return false;
  }
}

SignerInfo read_signer_certificate(
    const std::filesystem::path& signer_certificate) {
  auto output = run_openssl(
      {"x509", "-in", signer_certificate.string(), "-noout", "-subject",
       "-issuer", "-serial", "-startdate", "-enddate", "-fingerprint",
       "-sha256", "-nameopt", "RFC2253"});
  return parse_x509_text(output);
}

ChainVerification verify_certificate_chain(
    const std::filesystem::path& signer_certificate,
    const std::filesystem::path& embedded_certificates,
    const std::filesystem::path& trust_store, std::time_t verification_time) {
  ChainVerification verification;
  if (!std::filesystem::exists(trust_store)) {
    verification.output = "trust store does not exist: " +
                          trust_store.string();
    return verification;
  }
  std::vector<std::string> arguments = {openssl_program(), "verify"};
  if (std::filesystem::is_directory(trust_store)) {
    arguments.insert(arguments.end(),
                     {"-CApath", trust_store.string(), "-no-CAfile"});
  } else {
    arguments.insert(arguments.end(),
                     {"-CAfile", trust_store.string(), "-no-CApath"});
  }
  arguments.insert(arguments.end(),
                   {"-no-CAstore", "-untrusted",
                    embedded_certificates.string(), "-attime",
                    std::to_string(static_cast<long long>(verification_time)),
                    "-purpose", "any", "-show_chain",
                    signer_certificate.string()});
  auto command = run_process(arguments);
  verification.verified = command.started && command.exit_code == 0;
  verification.output = command.output;
  return verification;
}

}  // namespace firmware_verifier
