#include "cms_parse.hpp"

#include "time_utils.hpp"

#include <algorithm>
#include <array>
#include <cctype>
#include <optional>
#include <string>
#include <vector>

namespace firmware_verifier {
namespace {

std::string_view trim(std::string_view value) {
  while (!value.empty() &&
         std::isspace(static_cast<unsigned char>(value.front())) != 0) {
    value.remove_prefix(1);
  }
  while (!value.empty() &&
         std::isspace(static_cast<unsigned char>(value.back())) != 0) {
    value.remove_suffix(1);
  }
  return value;
}

std::vector<std::string_view> split_lines(std::string_view text) {
  std::vector<std::string_view> lines;
  std::size_t start = 0;
  while (start <= text.size()) {
    const auto end = text.find('\n', start);
    auto line = text.substr(
        start, end == std::string_view::npos ? text.size() - start
                                             : end - start);
    if (!line.empty() && line.back() == '\r') {
      line.remove_suffix(1);
    }
    lines.push_back(line);
    if (end == std::string_view::npos) {
      break;
    }
    start = end + 1;
  }
  return lines;
}

std::size_t indentation(std::string_view line) {
  std::size_t count = 0;
  while (count < line.size() && line[count] == ' ') {
    ++count;
  }
  return count;
}

std::optional<std::string> alg_after(std::string_view text,
                                     std::size_t start,
                                     std::string_view section) {
  const auto section_position = text.find(section, start);
  if (section_position == std::string_view::npos) {
    return std::nullopt;
  }
  const auto line_start = text.find('\n', section_position);
  if (line_start == std::string_view::npos) {
    return std::nullopt;
  }
  const auto line_end = text.find('\n', line_start + 1);
  const auto line =
      text.substr(line_start + 1, line_end == std::string_view::npos
                                      ? text.size() - line_start - 1
                                      : line_end - line_start - 1);
  const auto marker = line.find("algorithm:");
  if (marker == std::string_view::npos) {
    return std::nullopt;
  }
  auto value = trim(line.substr(marker + 10));
  const auto parameter = value.find(" (");
  if (parameter != std::string_view::npos) {
    value = value.substr(0, parameter);
  }
  return std::string(value);
}

int hex_value(char ch) {
  if (ch >= '0' && ch <= '9') {
    return ch - '0';
  }
  if (ch >= 'a' && ch <= 'f') {
    return ch - 'a' + 10;
  }
  if (ch >= 'A' && ch <= 'F') {
    return ch - 'A' + 10;
  }
  return -1;
}

std::optional<std::string> message_digest(std::string_view text,
                                          std::size_t attribute_position) {
  const auto octets =
      text.find("OCTET STRING:", attribute_position);
  if (octets == std::string_view::npos) {
    return std::nullopt;
  }
  auto lines = split_lines(text.substr(octets));
  std::string hex;
  for (std::size_t index = 1; index < lines.size(); ++index) {
    const auto marker = lines[index].find(" - ");
    if (marker == std::string_view::npos) {
      break;
    }
    auto cursor = marker + 3;
    bool saw_byte = false;
    while (cursor + 1 < lines[index].size()) {
      const int high = hex_value(lines[index][cursor]);
      const int low = hex_value(lines[index][cursor + 1]);
      if (high < 0 || low < 0) {
        break;
      }
      hex.push_back(static_cast<char>(high * 16 + low));
      saw_byte = true;
      cursor += 2;
      if (cursor < lines[index].size() &&
          (lines[index][cursor] == ' ' || lines[index][cursor] == '-')) {
        ++cursor;
      }
    }
    if (!saw_byte) {
      break;
    }
  }
  if (hex.size() != 32) {
    return std::nullopt;
  }
  static constexpr char kHex[] = "0123456789abcdef";
  std::string rendered;
  rendered.reserve(64);
  for (const unsigned char byte : hex) {
    rendered.push_back(kHex[byte >> 4U]);
    rendered.push_back(kHex[byte & 0x0fU]);
  }
  return rendered;
}

std::string line_value(std::string_view line, std::string_view key) {
  if (!line.starts_with(key)) {
    return {};
  }
  return std::string(trim(line.substr(key.size())));
}

}  // namespace

CmsInspection parse_cms_print(std::string_view text) {
  CmsInspection result;
  const auto signer_position = text.find("    signerInfos:");
  if (signer_position == std::string_view::npos) {
    result.error = "CMS has no signerInfos structure";
    return result;
  }

  const auto lines = split_lines(text);
  for (const auto line : lines) {
    if (indentation(line) == 8) {
      const auto value = trim(line);
      if (value == "d.issuerAndSerialNumber:" ||
          value == "d.subjectKeyIdentifier:") {
        ++result.signer_count;
      }
    }
    if (line.find("object: signingTime") != std::string_view::npos) {
      ++result.signing_time_count;
    }
    if (line.find("object: messageDigest") != std::string_view::npos) {
      ++result.message_digest_count;
    }
    if (trim(line) == "eContent: <ABSENT>") {
      result.detached = true;
    }
  }

  result.digest_algorithm =
      alg_after(text, 0, "digestAlgorithms:").value_or("");
  result.signature_algorithm =
      alg_after(text, signer_position, "signatureAlgorithm:").value_or("");

  const auto signing_position = text.find("object: signingTime");
  if (signing_position != std::string_view::npos) {
    auto time_position = text.find("UTCTIME:", signing_position);
    std::size_t marker_size = 8;
    const auto generalized =
        text.find("GENERALIZEDTIME:", signing_position);
    if (generalized != std::string_view::npos &&
        (time_position == std::string_view::npos ||
         generalized < time_position)) {
      time_position = generalized;
      marker_size = 16;
    }
    if (time_position != std::string_view::npos) {
      const auto end = text.find('\n', time_position);
      result.signing_time_text = std::string(trim(text.substr(
          time_position + marker_size,
          end == std::string_view::npos ? text.size() - time_position -
                                              marker_size
                                        : end - time_position - marker_size)));
      result.signing_time =
          parse_openssl_generalized_time(result.signing_time_text);
    }
  }
  const auto digest_position = text.find("object: messageDigest");
  if (digest_position != std::string_view::npos) {
    result.message_digest_hex = message_digest(text, digest_position);
  }
  result.parsed = true;
  return result;
}

SignerInfo parse_x509_text(std::string_view text) {
  SignerInfo info;
  for (const auto line : split_lines(text)) {
    if (info.subject.empty()) {
      info.subject = line_value(line, "subject=");
    }
    if (info.issuer.empty()) {
      info.issuer = line_value(line, "issuer=");
    }
    if (info.serial.empty()) {
      info.serial = line_value(line, "serial=");
    }
    if (info.sha256_fingerprint.empty()) {
      auto fingerprint = line_value(line, "sha256 Fingerprint=");
      if (!fingerprint.empty()) {
        info.sha256_fingerprint = std::move(fingerprint);
      }
    }
    auto not_before = line_value(line, "notBefore=");
    if (!not_before.empty()) {
      const auto parsed = parse_openssl_generalized_time(not_before);
      info.not_before =
          parsed ? format_rfc3339_utc(*parsed) : std::move(not_before);
    }
    auto not_after = line_value(line, "notAfter=");
    if (!not_after.empty()) {
      const auto parsed = parse_openssl_generalized_time(not_after);
      info.not_after =
          parsed ? format_rfc3339_utc(*parsed) : std::move(not_after);
    }
  }
  return info;
}

}  // namespace firmware_verifier
