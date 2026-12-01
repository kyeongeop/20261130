#include "firmware_verifier/report.hpp"

#include "json.hpp"

#include <string>

namespace firmware_verifier {
namespace {

void append_member(std::string& output, std::string_view name,
                   std::string_view value, bool& first) {
  if (!first) {
    output.push_back(',');
  }
  first = false;
  output += json::quote(name);
  output.push_back(':');
  output += json::quote(value);
}

void append_number(std::string& output, std::string_view name,
                   std::uint64_t value, bool& first) {
  if (!first) {
    output.push_back(',');
  }
  first = false;
  output += json::quote(name);
  output.push_back(':');
  output += std::to_string(value);
}

}  // namespace

std::string render_json_report(const VerificationReport& report) {
  std::string output;
  output.reserve(8192);
  output += "{\n";
  bool first = true;
  append_member(output, "schema", "firmware-signature-verification/v1", first);
  append_member(output, "verdict", to_string(report.verdict), first);
  append_number(output, "exit_code",
                static_cast<std::uint64_t>(exit_code(report.verdict)), first);
  append_member(output, "input", report.input_path, first);
  append_member(output, "package_sha256", report.package_sha256, first);
  append_member(output, "mode", report.mode, first);
  append_member(output, "product", report.product, first);
  append_member(output, "version", report.version, first);
  append_member(output, "signed_at", report.signed_at, first);
  append_member(output, "verified_at", report.verified_at, first);
  append_member(output, "trust_store", report.trust_store, first);
  append_member(output, "trust_store_sha256", report.trust_store_sha256, first);
  append_member(output, "error", report.error, first);

  if (!first) {
    output.push_back(',');
  }
  output += "\"signer\":{";
  bool first_signer = true;
  append_member(output, "subject", report.signer.subject, first_signer);
  append_member(output, "issuer", report.signer.issuer, first_signer);
  append_member(output, "serial", report.signer.serial, first_signer);
  append_member(output, "not_before", report.signer.not_before, first_signer);
  append_member(output, "not_after", report.signer.not_after, first_signer);
  append_member(output, "sha256_fingerprint",
                report.signer.sha256_fingerprint, first_signer);
  append_member(output, "digest_algorithm",
                report.signer.digest_algorithm, first_signer);
  append_member(output, "signature_algorithm",
                report.signer.signature_algorithm, first_signer);
  output += "},\n";

  output += "\"checks\":[";
  for (std::size_t index = 0; index < report.checks.size(); ++index) {
    const auto& check = report.checks[index];
    if (index != 0) {
      output.push_back(',');
    }
    output += "\n  {\"id\":";
    output += json::quote(check.id);
    output += ",\"title\":";
    output += json::quote(check.title);
    output += ",\"state\":";
    output += json::quote(to_string(check.state));
    output += ",\"summary\":";
    output += json::quote(check.summary);
    output += ",\"details\":[";
    for (std::size_t detail = 0; detail < check.details.size(); ++detail) {
      if (detail != 0) {
        output.push_back(',');
      }
      output += json::quote(check.details[detail]);
    }
    output += "]}";
  }
  output += "\n],\n";

  output += "\"files\":[";
  for (std::size_t index = 0; index < report.files.size(); ++index) {
    const auto& file = report.files[index];
    if (index != 0) {
      output.push_back(',');
    }
    output += "\n  {\"path\":";
    output += json::quote(file.path);
    output += ",\"size\":";
    output += std::to_string(file.size);
    output += ",\"sha256\":";
    output += json::quote(file.sha256);
    output += "}";
  }
  output += "\n],\n";

  output += "\"diagnostics\":[";
  for (std::size_t index = 0; index < report.diagnostics.size(); ++index) {
    if (index != 0) {
      output.push_back(',');
    }
    output += json::quote(report.diagnostics[index]);
  }
  output += "]\n}\n";
  return output;
}

}  // namespace firmware_verifier
