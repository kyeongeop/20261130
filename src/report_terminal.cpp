#include "firmware_verifier/report.hpp"

#include <algorithm>
#include <cctype>
#include <sstream>
#include <string>

namespace firmware_verifier {
namespace {

std::string uppercase(std::string value) {
  std::transform(value.begin(), value.end(), value.begin(),
                 [](unsigned char ch) {
                   return static_cast<char>(std::toupper(ch));
                 });
  return value;
}

std::string state_tag(CheckState state) {
  switch (state) {
    case CheckState::passed: return "[PASS]";
    case CheckState::failed: return "[FAIL]";
    case CheckState::skipped: return "[SKIP]";
  }
  return "[SKIP]";
}

}  // namespace

std::string render_terminal_report(const VerificationReport& report) {
  std::ostringstream output;
  output << "FIRMWARE IMAGE SIGNATURE VERIFICATION\n";
  output << "=====================================\n";
  output << "Verdict : " << uppercase(std::string(to_string(report.verdict)))
         << "\n";
  output << "Input   : " << report.input_path << "\n";
  if (!report.mode.empty()) {
    output << "Mode    : " << report.mode << "\n";
  }
  if (!report.package_sha256.empty()) {
    output << "Package : " << report.package_sha256 << "\n";
  }
  if (!report.product.empty() || !report.version.empty()) {
    output << "Release : " << report.product;
    if (!report.version.empty()) {
      output << " " << report.version;
    }
    output << "\n";
  }
  if (!report.error.empty()) {
    output << "Reason  : " << report.error << "\n";
  }

  output << "\nChecks\n------\n";
  for (const auto& check : report.checks) {
    output << state_tag(check.state) << " " << check.title << " - "
           << check.summary << "\n";
    for (const auto& detail : check.details) {
      std::istringstream lines(detail);
      std::string line;
      while (std::getline(lines, line)) {
        if (!line.empty()) {
          output << "       " << line << "\n";
        }
      }
    }
  }

  if (!report.signer.subject.empty()) {
    output << "\nSigner\n------\n";
    output << "Subject : " << report.signer.subject << "\n";
    output << "Issuer  : " << report.signer.issuer << "\n";
    output << "Serial  : " << report.signer.serial << "\n";
    output << "Valid   : " << report.signer.not_before << " to "
           << report.signer.not_after << "\n";
    output << "SHA-256 : " << report.signer.sha256_fingerprint << "\n";
  }
  if (!report.signed_at.empty()) {
    output << "Signed  : " << report.signed_at << "\n";
  }
  return output.str();
}

}  // namespace firmware_verifier
