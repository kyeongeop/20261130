#pragma once

#include "archive_reader.hpp"
#include "firmware_verifier/verifier.hpp"

#include <cstdint>
#include <span>
#include <string>
#include <vector>

namespace firmware_verifier {

struct ManifestData {
  std::string format;
  std::string product;
  std::string version;
  std::string signed_at;
  std::vector<SignedFile> files;
};

ManifestData parse_manifest(std::span<const unsigned char> bytes);

struct ManifestCoverage {
  std::vector<std::string> coverage_errors;
  std::vector<std::string> digest_errors;
};

ManifestCoverage check_manifest_coverage(
    const ManifestData& manifest,
    const std::vector<ArchiveFileRecord>& archive_files);

}  // namespace firmware_verifier
