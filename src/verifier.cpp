#include "firmware_verifier/verifier.hpp"

#include "archive_reader.hpp"
#include "cms.hpp"
#include "manifest.hpp"
#include "process.hpp"
#include "sha256.hpp"
#include "time_utils.hpp"

#include <algorithm>
#include <chrono>
#include <cctype>
#include <filesystem>
#include <optional>
#include <set>
#include <stdexcept>
#include <string>
#include <string_view>
#include <vector>

namespace firmware_verifier {
namespace {

CheckResult& ensure_check(VerificationReport& report, std::string id,
                          std::string title) {
  const auto iterator =
      std::find_if(report.checks.begin(), report.checks.end(),
                   [&id](const CheckResult& check) { return check.id == id; });
  if (iterator != report.checks.end()) {
    return *iterator;
  }
  report.checks.push_back(
      CheckResult{std::move(id), std::move(title), CheckState::skipped, {}, {}});
  return report.checks.back();
}

void skip_remaining_checks(VerificationReport& report,
                           std::string_view reason) {
  ensure_check(report, "signature_integrity", "Signature integrity").summary =
      std::string(reason);
  ensure_check(report, "signature_coverage", "Signature coverage").summary =
      std::string(reason);
  ensure_check(report, "image_digest", "Image digest").summary =
      std::string(reason);
  ensure_check(report, "certificate_chain", "Certificate chain").summary =
      std::string(reason);
  ensure_check(report, "signing_time", "Signing time").summary =
      std::string(reason);
}

VerificationReport missing_signature_report(VerificationReport report,
                                            std::string summary) {
  report.verdict = Verdict::missing_signature;
  report.error = std::move(summary);
  auto& check =
      ensure_check(report, "signature_present", "Signature present");
  check.state = CheckState::failed;
  check.summary = report.error;
  skip_remaining_checks(report, "not evaluated because no signature exists");
  return report;
}

VerificationReport early_invalid_report(VerificationReport report,
                                        std::string check_id,
                                        std::string summary) {
  report.verdict = Verdict::invalid_signature;
  report.error = summary;
  auto& present =
      ensure_check(report, "signature_present", "Signature present");
  if (present.state == CheckState::skipped) {
    present.state = CheckState::passed;
    present.summary = "A signature object was found";
  }
  std::string title = "Signature coverage";
  if (check_id == "signature_integrity") {
    title = "Signature integrity";
  } else if (check_id == "image_digest") {
    title = "Image digest";
  } else if (check_id == "signing_time") {
    title = "Signing time";
  }
  auto& failed = ensure_check(report, std::move(check_id), title);
  failed.state = CheckState::failed;
  failed.summary = std::move(summary);
  skip_remaining_checks(report, "not evaluated after a signature failure");
  return report;
}

std::string lowercase(std::string value) {
  std::transform(value.begin(), value.end(), value.begin(),
                 [](unsigned char ch) {
                   return static_cast<char>(std::tolower(ch));
                 });
  return value;
}

std::string sanitize_evidence(const std::string& text,
                              std::size_t maximum_lines = 8) {
  std::vector<std::string> lines;
  std::size_t start = 0;
  while (start <= text.size()) {
    const auto end = text.find('\n', start);
    auto line = text.substr(start, end == std::string::npos
                                     ? text.size() - start
                                     : end - start);
    if (!line.empty() && line.back() == '\r') {
      line.pop_back();
    }
    if (!line.empty()) {
      lines.push_back(std::move(line));
    }
    if (end == std::string::npos) {
      break;
    }
    start = end + 1;
  }
  if (lines.size() > maximum_lines) {
    lines.erase(lines.begin(),
                lines.end() - static_cast<std::ptrdiff_t>(maximum_lines));
    lines.insert(lines.begin(), "[earlier output omitted]");
  }
  std::string result;
  for (const auto& line : lines) {
    if (!result.empty()) {
      result.push_back('\n');
    }
    result += line;
  }
  return result;
}

std::string replace_all(std::string value, std::string_view from,
                        std::string_view to) {
  if (from.empty()) {
    return value;
  }
  std::size_t position = 0;
  while ((position = value.find(from, position)) != std::string::npos) {
    value.replace(position, from.size(), to);
    position += to.size();
  }
  return value;
}

std::optional<std::filesystem::path> find_sibling_signature(
    const std::filesystem::path& input) {
  std::vector<std::filesystem::path> candidates;
  candidates.push_back(input.string() + ".p7s");
  candidates.push_back(input.string() + ".sig");
  auto replaced = input;
  replaced.replace_extension(".p7s");
  candidates.push_back(replaced);
  replaced = input;
  replaced.replace_extension(".sig");
  candidates.push_back(replaced);

  std::set<std::filesystem::path> visited;
  for (const auto& candidate : candidates) {
    if (candidate == input || !visited.insert(candidate).second) {
      continue;
    }
    std::error_code error;
    if (std::filesystem::is_regular_file(candidate, error)) {
      return candidate;
    }
  }
  return std::nullopt;
}

std::string trust_store_fingerprint(const std::filesystem::path& path) {
  if (std::filesystem::is_regular_file(path)) {
    return sha256_file_hex(path);
  }
  if (!std::filesystem::is_directory(path)) {
    throw std::runtime_error("trust store is neither a file nor a directory: " +
                             path.string());
  }

  std::vector<std::filesystem::path> files;
  std::error_code error;
  for (std::filesystem::recursive_directory_iterator iterator(
           path, std::filesystem::directory_options::skip_permission_denied,
           error),
       end;
       iterator != end; iterator.increment(error)) {
    if (error) {
      throw std::runtime_error("cannot enumerate trust store: " +
                               error.message());
    }
    if (iterator->is_regular_file(error)) {
      files.push_back(iterator->path());
    }
    if (error) {
      throw std::runtime_error("cannot inspect trust store entry: " +
                               error.message());
    }
  }
  if (error) {
    throw std::runtime_error("cannot enumerate trust store: " +
                             error.message());
  }
  std::sort(files.begin(), files.end());
  Sha256 aggregate;
  constexpr std::string_view kDomain = "firmware-trust-store/v1";
  aggregate.update(kDomain.data(), kDomain.size());
  for (const auto& file : files) {
    const auto relative = std::filesystem::relative(file, path, error);
    const auto name = error ? file.generic_string() : relative.generic_string();
    const auto digest = sha256_file_hex(file);
    aggregate.update(name.data(), name.size());
    aggregate.update(digest.data(), digest.size());
  }
  return aggregate.finish_hex();
}

}  // namespace

std::string_view to_string(Verdict verdict) {
  switch (verdict) {
    case Verdict::valid: return "valid";
    case Verdict::missing_signature: return "missing_signature";
    case Verdict::invalid_signature: return "invalid_signature";
    case Verdict::untrusted: return "untrusted";
    case Verdict::error: return "error";
  }
  return "error";
}

std::string_view to_string(CheckState state) {
  switch (state) {
    case CheckState::passed: return "passed";
    case CheckState::failed: return "failed";
    case CheckState::skipped: return "skipped";
  }
  return "skipped";
}

int exit_code(Verdict verdict) {
  switch (verdict) {
    case Verdict::valid: return 0;
    case Verdict::missing_signature: return 2;
    case Verdict::invalid_signature: return 3;
    case Verdict::untrusted: return 4;
    case Verdict::error: return 1;
  }
  return 1;
}

namespace {

struct InputLayout {
  enum class Status { ok, missing, invalid };

  Status status = Status::invalid;
  bool archive_package = false;
  std::string mode;
  std::string error;
  std::filesystem::path signature_path;
  std::string signature_source;
  bool signature_observed = false;
  std::vector<unsigned char> signature_bytes;
  std::vector<unsigned char> signed_content_bytes;
  std::filesystem::path content_path;
  std::vector<ArchiveFileRecord> payload_files;
};

InputLayout inspect_input(const VerifyOptions& options) {
  InputLayout layout;
  if (options.signature) {
    layout.mode = "detached-image";
    layout.content_path = options.input;
    if (!std::filesystem::is_regular_file(*options.signature)) {
      layout.status = InputLayout::Status::missing;
      layout.error = "the requested detached signature does not exist: " +
                     options.signature->string();
      return layout;
    }
    layout.signature_path = *options.signature;
    layout.signature_source = options.signature->string();
    layout.signature_observed = true;
    layout.status = InputLayout::Status::ok;
    return layout;
  }

  const auto snapshot = read_firmware_archive(options.input);
  if (snapshot.state == ArchiveSnapshot::State::failed) {
    layout.mode = "archive";
    layout.error = "cannot read firmware archive: " + snapshot.error;
    return layout;
  }

  if (snapshot.state == ArchiveSnapshot::State::ok) {
    layout.archive_package = true;
    layout.mode = "signed-manifest-archive";
    layout.payload_files = snapshot.payload_files;

    std::vector<std::pair<std::string, std::vector<unsigned char>>> signatures;
    for (const auto* name :
         {"signature.p7s", "signature.cms", "signature.sig"}) {
      const auto signature = snapshot.special_files.find(name);
      if (signature != snapshot.special_files.end()) {
        signatures.emplace_back(signature->first, signature->second);
      }
    }
    if (signatures.empty()) {
      layout.status = InputLayout::Status::missing;
      layout.error =
          "the firmware archive contains no signature.p7s, signature.cms "
          "or signature.sig";
      return layout;
    }
    if (signatures.size() > 1) {
      layout.signature_observed = true;
      layout.error =
          "the firmware archive contains more than one signature file";
      return layout;
    }
    layout.signature_bytes = std::move(signatures.front().second);
    layout.signature_source =
        signatures.front().first + " (archive member)";
    layout.signature_observed = true;
    const auto manifest = snapshot.special_files.find("manifest.json");
    if (manifest == snapshot.special_files.end()) {
      layout.status = InputLayout::Status::invalid;
      layout.error = "the archive has no manifest.json";
      return layout;
    }
    layout.signed_content_bytes = manifest->second;
    layout.status = InputLayout::Status::ok;
    return layout;
  }

  layout.mode = "detached-image";
  layout.content_path = options.input;
  const auto sibling = find_sibling_signature(options.input);
  if (!sibling) {
    layout.status = InputLayout::Status::missing;
    layout.error =
        "no signature was supplied, embedded, or found next to the image";
    return layout;
  }
  layout.signature_path = *sibling;
  layout.signature_source = sibling->string();
  layout.signature_observed = true;
  layout.status = InputLayout::Status::ok;
  return layout;
}

}  // namespace

VerificationReport verify_firmware(const VerifyOptions& options) {
  VerificationReport report;
  report.input_path = options.input.string();
  report.trust_store = options.trust_store.string();
  const auto now = options.verification_time.value_or(std::time(nullptr));
  report.verified_at = format_rfc3339_utc(now);

  if (!std::filesystem::is_regular_file(options.input)) {
    throw std::runtime_error("firmware input does not exist or is not a file: " +
                             options.input.string());
  }
  if (!std::filesystem::exists(options.trust_store)) {
    throw std::runtime_error("trust store does not exist: " +
                             options.trust_store.string());
  }
  report.trust_store_sha256 = trust_store_fingerprint(options.trust_store);

  auto layout = inspect_input(options);
  report.mode = layout.mode;
  if (layout.status == InputLayout::Status::missing) {
    return missing_signature_report(std::move(report), layout.error);
  }
  if (layout.status == InputLayout::Status::invalid) {
    auto result = early_invalid_report(std::move(report),
                                       "signature_coverage", layout.error);
    if (!layout.signature_observed) {
      auto& present =
          ensure_check(result, "signature_present", "Signature present");
      present.state = CheckState::skipped;
      present.summary =
          "signature presence cannot be determined from the unreadable input";
    }
    return result;
  }

  TemporaryDirectory temporary("firmware-verify");
  if (layout.archive_package) {
    layout.content_path = temporary.path() / "signed-content.bin";
    write_binary_file(layout.content_path, layout.signed_content_bytes);
    layout.signature_path = temporary.path() / "signature.der";
    write_binary_file(layout.signature_path, layout.signature_bytes);
    report.package_sha256 = sha256_file_hex(options.input);
  }

  const auto content_sha256 =
      layout.archive_package
          ? sha256_hex(layout.signed_content_bytes)
          : sha256_file_hex(layout.content_path);
  if (!layout.archive_package) {
    report.package_sha256 = content_sha256;
  }

  auto& present =
      ensure_check(report, "signature_present", "Signature present");
  present.state = CheckState::passed;
  present.summary = "Signature found: " + layout.signature_source;
  present.details.push_back("size: " +
                            std::to_string(std::filesystem::file_size(
                                layout.signature_path)) +
                            " bytes");
  ensure_check(report, "signature_integrity", "Signature integrity");
  ensure_check(report, "signature_coverage", "Signature coverage");
  ensure_check(report, "image_digest", "Image digest");
  ensure_check(report, "certificate_chain", "Certificate chain");
  ensure_check(report, "signing_time", "Signing time");

  const auto inspection = inspect_cms(layout.signature_path);
  if (!inspection.parsed) {
    auto result = early_invalid_report(
        std::move(report), "signature_integrity",
        "CMS signature structure is invalid or cannot be parsed");
    result.diagnostics.push_back(sanitize_evidence(inspection.error));
    return result;
  }
  if (inspection.signer_count != 1) {
    return early_invalid_report(
        std::move(report), "signature_integrity",
        "CMS signature must contain exactly one signer, found " +
            std::to_string(inspection.signer_count));
  }
  if (inspection.signing_time_count != 1 || !inspection.signing_time) {
    return early_invalid_report(
        std::move(report), "signature_integrity",
        "CMS signature must contain one valid signingTime attribute");
  }
  if (lowercase(inspection.digest_algorithm) != "sha256") {
    return early_invalid_report(
        std::move(report), "signature_integrity",
        "unsupported CMS digest algorithm: " +
            (inspection.digest_algorithm.empty()
                 ? std::string("<unknown>")
                 : inspection.digest_algorithm));
  }
  if (inspection.message_digest_count != 1 ||
      !inspection.message_digest_hex) {
    return early_invalid_report(
        std::move(report), "signature_integrity",
        "CMS signature must contain one readable messageDigest attribute");
  }
  if (inspection.message_digest_hex != content_sha256) {
    return early_invalid_report(
        std::move(report), "image_digest",
        "the CMS messageDigest does not match the signed content");
  }

  const auto signer_path = temporary.path() / "signer.pem";
  const auto embedded_path = temporary.path() / "embedded-certs.pem";
  const auto extracted_content =
      inspection.detached
          ? std::filesystem::path("/dev/null")
          : temporary.path() / "verified-content.bin";
  const auto cms_verification = verify_cms_signature(
      layout.signature_path, inspection.detached,
      inspection.detached
          ? std::optional<std::filesystem::path>(layout.content_path)
          : std::nullopt,
      signer_path, extracted_content);
  if (!cms_verification.verified) {
    auto result = early_invalid_report(
        std::move(report), "signature_integrity",
        "CMS cryptographic signature verification failed");
    result.diagnostics.push_back(
        sanitize_evidence(cms_verification.output));
    return result;
  }

  SignerInfo signer;
  try {
    signer = read_signer_certificate(signer_path);
  } catch (const std::exception& error) {
    auto result = early_invalid_report(
        std::move(report), "signature_integrity",
        "the CMS signature does not contain a usable signer certificate");
    result.diagnostics.push_back(error.what());
    return result;
  }
  if (signer.subject.empty()) {
    return early_invalid_report(
        std::move(report), "signature_integrity",
        "the CMS signer certificate has no subject");
  }
  signer.digest_algorithm = inspection.digest_algorithm;
  signer.signature_algorithm = inspection.signature_algorithm;
  report.signer = signer;
  report.signed_at = format_rfc3339_utc(*inspection.signing_time);

  const bool certificates_extracted =
      extract_embedded_certificates(layout.signature_path, embedded_path);
  const auto chain_certificates =
      certificates_extracted ? embedded_path : signer_path;

  auto& integrity =
      ensure_check(report, "signature_integrity", "Signature integrity");
  integrity.state = CheckState::passed;
  integrity.summary =
      "CMS signature and signed attributes verify over the complete content";
  integrity.details.push_back("digest algorithm: " +
                              inspection.digest_algorithm);
  if (!inspection.signature_algorithm.empty()) {
    integrity.details.push_back("signature algorithm: " +
                                inspection.signature_algorithm);
  }

  bool invalid = false;
  auto& coverage =
      ensure_check(report, "signature_coverage", "Signature coverage");
  auto& digest = ensure_check(report, "image_digest", "Image digest");

  bool attached_content_matches = true;
  if (!inspection.detached) {
    attached_content_matches =
        sha256_file_hex(extracted_content) == content_sha256;
    if (!attached_content_matches) {
      coverage.state = CheckState::failed;
      coverage.summary =
          "the attached CMS content does not match the firmware content";
      invalid = true;
    }
  }

  std::optional<ManifestData> manifest;
  if (layout.archive_package) {
    try {
      manifest = parse_manifest(layout.signed_content_bytes);
      report.product = manifest->product;
      report.version = manifest->version;
      report.files = manifest->files;
    } catch (const std::exception& error) {
      coverage.state = CheckState::failed;
      coverage.summary = "the signed manifest is invalid: ";
      coverage.summary += error.what();
      invalid = true;
    }

    if (manifest) {
      const auto manifest_coverage =
          check_manifest_coverage(*manifest, layout.payload_files);
      if (!manifest_coverage.coverage_errors.empty()) {
        coverage.state = CheckState::failed;
        coverage.summary =
            "the signed manifest does not cover the archive payload exactly";
        coverage.details = manifest_coverage.coverage_errors;
        invalid = true;
      } else if (attached_content_matches) {
        coverage.state = CheckState::passed;
        coverage.summary =
            "the CMS signature covers the complete manifest and the manifest "
            "covers every archive payload file";
        coverage.details.push_back(
            "manifest bytes: " +
            std::to_string(layout.signed_content_bytes.size()));
        coverage.details.push_back(
            "covered payload files: " +
            std::to_string(layout.payload_files.size()));
      }

      if (!manifest_coverage.digest_errors.empty()) {
        digest.state = CheckState::failed;
        digest.summary = "one or more image digests or sizes do not match";
        digest.details = manifest_coverage.digest_errors;
        invalid = true;
      } else {
        digest.state = CheckState::passed;
        digest.summary =
            "the signed SHA-256 digest and size match for every payload file";
        digest.details.push_back(
            "CMS messageDigest matches manifest SHA-256: " + content_sha256);
      }
    } else {
      digest.summary = "not evaluated because the signed manifest is invalid";
    }
  } else {
    report.files.push_back(
        SignedFile{options.input.filename().string(),
                   static_cast<std::uint64_t>(
                       std::filesystem::file_size(layout.content_path)),
                   content_sha256});
    coverage.state =
        attached_content_matches ? CheckState::passed : CheckState::failed;
    if (attached_content_matches) {
      coverage.summary =
          "the detached CMS signature covers every byte of the image";
      coverage.details.push_back(
          "covered image bytes: " +
          std::to_string(std::filesystem::file_size(layout.content_path)));
    }
    digest.state = CheckState::passed;
    digest.summary =
        "the CMS messageDigest matches the complete image SHA-256";
    digest.details.push_back("image SHA-256: " + content_sha256);
  }

  auto& signing_time =
      ensure_check(report, "signing_time", "Signing time");
  std::vector<std::string> time_errors;
  if (manifest && !manifest->signed_at.empty()) {
    const auto manifest_time = parse_rfc3339_utc(manifest->signed_at);
    if (!manifest_time) {
      time_errors.push_back(
          "manifest signed_at is not a valid RFC 3339 UTC timestamp: " +
          manifest->signed_at);
    } else {
      const auto allowed_gap =
          static_cast<long long>(std::max<std::uint32_t>(
              300, options.clock_skew_seconds));
      const auto difference = static_cast<long long>(*manifest_time) -
                              static_cast<long long>(*inspection.signing_time);
      if (difference > allowed_gap || difference < -allowed_gap) {
        time_errors.push_back(
            "manifest signed_at (" + manifest->signed_at +
            ") differs from CMS signingTime (" + report.signed_at +
            ") by more than the allowed tolerance");
      }
    }
  }
  const auto latest_allowed =
      static_cast<long long>(now) +
      static_cast<long long>(options.clock_skew_seconds);
  if (static_cast<long long>(*inspection.signing_time) > latest_allowed) {
    time_errors.push_back(
        "CMS signingTime is in the future relative to the verification clock");
  }
  if (time_errors.empty()) {
    signing_time.state = CheckState::passed;
    signing_time.summary =
        "CMS signingTime is present, viable, and consistent with the manifest";
    signing_time.details.push_back("signed at: " + report.signed_at);
    if (!inspection.signing_time_text.empty()) {
      signing_time.details.push_back(
          "CMS attribute: " + inspection.signing_time_text);
    }
  } else {
    signing_time.state = CheckState::failed;
    signing_time.summary = "the signature issue time is not valid";
    signing_time.details = time_errors;
    invalid = true;
  }

  auto& chain =
      ensure_check(report, "certificate_chain", "Certificate chain");
  const auto chain_verification = verify_certificate_chain(
      signer_path, chain_certificates, options.trust_store,
      *inspection.signing_time);
  chain.state = chain_verification.verified ? CheckState::passed
                                            : CheckState::failed;
  chain.summary = chain_verification.verified
                      ? "signer certificate chains to the supplied trust store"
                      : "signer certificate is not trusted for this signature";
  chain.details.push_back("subject: " + signer.subject);
  chain.details.push_back("issuer: " + signer.issuer);
  chain.details.push_back("trust store: " + options.trust_store.string());
  chain.details.push_back("validated at signing time: " + report.signed_at);
  const auto chain_output = sanitize_evidence(replace_all(
      chain_verification.output, signer_path.string(), "signer.pem"));
  if (!chain_output.empty()) {
    chain.details.push_back(chain_output);
  }

  if (invalid) {
    report.verdict = Verdict::invalid_signature;
    for (const auto& check : report.checks) {
      if (check.state == CheckState::failed &&
          check.id != "certificate_chain") {
        report.error = check.summary;
        break;
      }
    }
    if (report.error.empty()) {
      report.error = "signature verification failed";
    }
  } else if (!chain_verification.verified) {
    report.verdict = Verdict::untrusted;
    report.error = "the signature is cryptographically valid but its "
                   "certificate chain is not trusted";
  } else {
    report.verdict = Verdict::valid;
  }
  return report;
}

}  // namespace firmware_verifier
