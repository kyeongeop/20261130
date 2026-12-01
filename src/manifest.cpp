#include "manifest.hpp"

#include "json.hpp"

#include <algorithm>
#include <cctype>
#include <map>
#include <set>
#include <stdexcept>
#include <string_view>

namespace firmware_verifier {
namespace {

constexpr std::string_view kManifestFormat = "firmware-manifest/v1";
constexpr std::size_t kMaximumReportedErrors = 100;

void append_error(std::vector<std::string>& errors, std::string message) {
  if (errors.size() < kMaximumReportedErrors) {
    errors.push_back(std::move(message));
  } else if (errors.size() == kMaximumReportedErrors) {
    errors.push_back("additional errors omitted from this report");
  }
}

std::string require_string(const json::Value& object, std::string_view key,
                           bool optional = false) {
  const auto* value = object.find(key);
  if (value == nullptr || value->is_null()) {
    if (optional) {
      return {};
    }
    throw std::runtime_error("manifest is missing string field: " +
                             std::string(key));
  }
  if (!value->is_string()) {
    throw std::runtime_error("manifest field is not a string: " +
                             std::string(key));
  }
  return value->as_string();
}

std::string normalize_manifest_path(std::string_view path) {
  if (path.empty() || path.front() == '/') {
    throw std::runtime_error("manifest contains an invalid path: " +
                             std::string(path));
  }
  std::string result;
  std::size_t start = 0;
  while (start <= path.size()) {
    const auto separator = path.find('/', start);
    const auto end =
        separator == std::string_view::npos ? path.size() : separator;
    const auto component = path.substr(start, end - start);
    if (component.empty() || component == "." || component == ".." ||
        component.find('\\') != std::string_view::npos) {
      throw std::runtime_error("manifest path is not canonical: " +
                               std::string(path));
    }
    if (!result.empty()) {
      result.push_back('/');
    }
    result.append(component);
    if (separator == std::string_view::npos) {
      break;
    }
    start = separator + 1;
  }
  return result;
}

std::string lowercase(std::string value) {
  std::transform(value.begin(), value.end(), value.begin(),
                 [](unsigned char ch) {
                   return static_cast<char>(std::tolower(ch));
                 });
  return value;
}

std::string require_sha256(const json::Value& object) {
  auto digest = lowercase(require_string(object, "sha256"));
  if (digest.size() != 64 ||
      !std::all_of(digest.begin(), digest.end(), [](unsigned char ch) {
        return std::isxdigit(ch) != 0;
      })) {
    throw std::runtime_error("manifest SHA-256 value is not 64 hex digits");
  }
  return digest;
}

}  // namespace

ManifestData parse_manifest(std::span<const unsigned char> bytes) {
  if (bytes.size() > 4U * 1024U * 1024U) {
    throw std::runtime_error("manifest exceeds the 4 MiB size limit");
  }
  const std::string text(reinterpret_cast<const char*>(bytes.data()),
                         bytes.size());
  const auto root = json::parse(text);
  if (!root.is_object()) {
    throw std::runtime_error("manifest root must be a JSON object");
  }

  ManifestData manifest;
  manifest.format = require_string(root, "format");
  if (manifest.format != kManifestFormat) {
    throw std::runtime_error("unsupported manifest format: " +
                             manifest.format);
  }
  manifest.product = require_string(root, "product", true);
  manifest.version = require_string(root, "version", true);
  manifest.signed_at = require_string(root, "signed_at", true);

  const auto* files = root.find("files");
  if (files == nullptr || !files->is_array() || files->as_array().empty()) {
    throw std::runtime_error(
        "manifest files must be a non-empty array");
  }
  std::set<std::string> seen;
  for (const auto& entry : files->as_array()) {
    if (!entry.is_object()) {
      throw std::runtime_error("manifest file entry must be an object");
    }
    SignedFile file;
    file.path = normalize_manifest_path(require_string(entry, "path"));
    const auto* size = entry.find("size");
    if (size == nullptr || !size->is_integer() || size->as_integer() < 0) {
      throw std::runtime_error(
          "manifest file size must be a non-negative integer");
    }
    file.size = static_cast<std::uint64_t>(size->as_integer());
    file.sha256 = require_sha256(entry);
    if (!seen.insert(file.path).second) {
      throw std::runtime_error("manifest contains duplicate file path: " +
                               file.path);
    }
    manifest.files.push_back(std::move(file));
  }
  return manifest;
}

ManifestCoverage check_manifest_coverage(
    const ManifestData& manifest,
    const std::vector<ArchiveFileRecord>& archive_files) {
  ManifestCoverage result;
  std::map<std::string, const SignedFile*> declared;
  for (const auto& file : manifest.files) {
    declared.emplace(file.path, &file);
  }
  std::set<std::string> actual_paths;
  for (const auto& file : archive_files) {
    actual_paths.insert(file.path);
    const auto iterator = declared.find(file.path);
    if (iterator == declared.end()) {
      append_error(result.coverage_errors,
                   "archive payload is not covered by the signed manifest: " +
                       file.path);
      continue;
    }
    if (iterator->second->size != file.size) {
      append_error(result.digest_errors,
                   "size mismatch for " + file.path + " (signed " +
                       std::to_string(iterator->second->size) +
                       " bytes, actual " + std::to_string(file.size) +
                       " bytes)");
    }
    if (iterator->second->sha256 != file.sha256) {
      append_error(result.digest_errors,
                   "SHA-256 mismatch for " + file.path + " (signed " +
                       iterator->second->sha256 + ", actual " + file.sha256 +
                       ")");
    }
  }
  for (const auto& file : manifest.files) {
    if (!actual_paths.contains(file.path)) {
      append_error(result.coverage_errors,
                   "manifest references a missing archive file: " + file.path);
    }
  }
  return result;
}

}  // namespace firmware_verifier
