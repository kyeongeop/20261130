#include "evidence.h"

#include <array>
#include <fstream>
#include <iomanip>
#include <random>
#include <sstream>

#include "log.h"

namespace fwctl {

namespace {

constexpr const char* kOriginalDir = "original";
constexpr const char* kOriginalFile = "firmware.bin";
constexpr const char* kManifestName = "manifest.json";
constexpr const char* kRetryTemplateName = "retry_request.txt";
constexpr const char* kJournalName = "events.log";
constexpr const char* kAttemptsDir = "attempts";

std::string make_case_id() {
  const std::time_t now = std::time(nullptr);
  std::tm tm{};
  gmtime_r(&now, &tm);
  std::array<char, 16> buffer{};
  std::strftime(buffer.data(), buffer.size(), "%Y%m%d-%H%M%S", &tm);

  std::random_device rd;
  std::uniform_int_distribution<int> dist(0, 0xFFFF);
  std::ostringstream id;
  id << "fw-" << buffer.data() << '-' << std::hex << std::setw(4)
     << std::setfill('0') << dist(rd);
  return id.str();
}

bool write_text_atomic(const fs::path& target, const std::string& content,
                       std::string* error) {
  fs::path tmp = target;
  tmp += ".tmp";
  {
    std::ofstream out(tmp, std::ios::binary | std::ios::trunc);
    if (!out) {
      if (error != nullptr) {
        *error = "cannot write " + tmp.string();
      }
      return false;
    }
    out << content;
    out.flush();
    if (!out) {
      if (error != nullptr) {
        *error = "write failed for " + tmp.string();
      }
      return false;
    }
  }
  std::error_code ec;
  fs::rename(tmp, target, ec);
  if (ec) {
    if (error != nullptr) {
      *error = "rename failed: " + ec.message();
    }
    return false;
  }
  return true;
}

}  // namespace

CaseStore::CaseStore(fs::path root) : root_(std::move(root)) {}

fs::path CaseStore::create_case(const std::string& source_path,
                                const ProbeReport& report) {
  std::error_code ec;
  fs::create_directories(root_, ec);
  if (ec) {
    FWLOG(Error) << "cannot create evidence root " << root_ << ": "
                 << ec.message();
    return {};
  }

  const std::string case_id = make_case_id();
  const fs::path case_dir = root_ / case_id;
  if (fs::exists(case_dir)) {
    FWLOG(Error) << "case directory already exists: " << case_dir;
    return {};
  }
  const fs::path original_dir = case_dir / kOriginalDir;
  const fs::path attempts_dir = case_dir / kAttemptsDir;
  fs::create_directories(original_dir, ec);
  if (ec) {
    FWLOG(Error) << "cannot create " << original_dir << ": " << ec.message();
    return {};
  }
  fs::create_directories(attempts_dir, ec);
  if (ec) {
    FWLOG(Error) << "cannot create " << attempts_dir << ": " << ec.message();
    return {};
  }

  const fs::path preserved = original_dir / kOriginalFile;
  fs::copy_file(source_path, preserved,
                fs::copy_options::skip_existing, ec);
  if (ec || !fs::exists(preserved)) {
    FWLOG(Error) << "failed to preserve original file in " << original_dir
                 << ": " << ec.message();
    return {};
  }

  JsonValue manifest =
      build_manifest(case_id, fs::absolute(source_path).string(), report,
                     kStateIngested);
  std::string write_error;
  if (!write_manifest(case_dir, manifest, &write_error)) {
    FWLOG(Error) << write_error;
    return {};
  }
  if (!write_text_atomic(case_dir / kRetryTemplateName,
                         render_retry_template(manifest), &write_error)) {
    FWLOG(Error) << write_error;
    return {};
  }
  append_journal(case_dir,
                 "case_created source=" + source_path + " sha256=" +
                     report.sha256 + " size=" + std::to_string(report.size));
  return case_dir;
}

bool CaseStore::write_manifest(const fs::path& case_dir,
                               const JsonValue& manifest,
                               std::string* error) {
  const fs::path target = case_dir / kManifestName;
  std::error_code ec;
  if (fs::exists(target)) {
    // Keep every previous revision; evidence is never deleted or overwritten
    // silently. A numeric suffix keeps backup names unique even when several
    // retries happen within the same second.
    int revision = 0;
    for (const auto& entry : fs::directory_iterator(case_dir, ec)) {
      const std::string name = entry.path().filename().string();
      const std::string prefix = "manifest.";
      const std::string suffix = ".json.bak";
      if (name.rfind(prefix, 0) == 0 &&
          name.compare(name.size() - suffix.size(), suffix.size(),
                       suffix) == 0) {
        const std::string middle =
            name.substr(prefix.size(),
                        name.size() - prefix.size() - suffix.size());
        const auto dash = middle.rfind('-');
        if (dash != std::string::npos) {
          try {
            revision = std::max(
                revision, std::stoi(middle.substr(dash + 1)));
          } catch (...) {
          }
        }
      }
    }
    const fs::path backup =
        case_dir / ("manifest." + utc_timestamp() + "-" +
                    std::to_string(revision + 1) + ".json.bak");
    fs::copy_file(target, backup,
                  fs::copy_options::overwrite_existing, ec);
    if (ec) {
      if (error != nullptr) {
        *error = "cannot back up previous manifest: " + ec.message();
      }
      return false;
    }
  }
  return write_text_atomic(target, json_serialize(manifest), error);
}

std::optional<JsonValue> CaseStore::read_manifest(const fs::path& case_dir,
                                                  std::string* error) {
  const auto text = read_text_file(case_dir / kManifestName);
  if (!text) {
    if (error != nullptr) {
      *error = "manifest not found in " + case_dir.string();
    }
    return std::nullopt;
  }
  auto parsed = json_parse(*text);
  if (!parsed) {
    if (error != nullptr) {
      *error = "manifest is not valid JSON: " + case_dir.string();
    }
  }
  return parsed;
}

fs::path CaseStore::next_attempt_dir(const fs::path& case_dir) {
  const fs::path attempts_root = case_dir / kAttemptsDir;
  std::error_code ec;
  fs::create_directories(attempts_root, ec);
  int index = 0;
  for (const auto& entry : fs::directory_iterator(attempts_root, ec)) {
    const std::string name = entry.path().filename().string();
    if (name.rfind("attempt_", 0) == 0) {
      try {
        index = std::max(index, std::stoi(name.substr(8)));
      } catch (...) {
      }
    }
  }
  std::ostringstream dir_name;
  dir_name << "attempt_" << std::setw(3) << std::setfill('0')
           << (index + 1);
  const fs::path attempt_dir = attempts_root / dir_name.str();
  fs::create_directories(attempt_dir, ec);
  return attempt_dir;
}

bool CaseStore::append_journal(const fs::path& case_dir,
                               const std::string& line,
                               std::string* error) {
  const fs::path journal = case_dir / kJournalName;
  std::ofstream out(journal, std::ios::binary | std::ios::app);
  if (!out) {
    if (error != nullptr) {
      *error = "cannot open journal " + journal.string();
    }
    return false;
  }
  out << utc_timestamp() << ' ' << line << '\n';
  return static_cast<bool>(out);
}

RetryRequest CaseStore::parse_retry_request(const std::string& text) {
  RetryRequest request;
  bool saw_type = false;
  std::istringstream stream(text);
  std::string line;
  while (std::getline(stream, line)) {
    if (!line.empty() && line.back() == '\r') {
      line.pop_back();
    }
    const auto hash = line.find('#');
    if (hash != std::string::npos) {
      line.erase(hash);
    }
    const auto equals = line.find('=');
    if (equals == std::string::npos) {
      continue;
    }
    const std::string key = trim_lower(line.substr(0, equals));
    std::string value = line.substr(equals + 1);
    while (!value.empty() &&
           std::isspace(static_cast<unsigned char>(value.front()))) {
      value.erase(value.begin());
    }
    while (!value.empty() &&
           std::isspace(static_cast<unsigned char>(value.back()))) {
      value.pop_back();
    }
    if (key == "container_type") {
      request.container_type = value;
      saw_type = !value.empty();
    } else if (key == "offset") {
      try {
        request.offset = static_cast<std::uintmax_t>(
            std::stoull(value, nullptr, 0));
      } catch (...) {
        request.error = "offset is not a valid integer: " + value;
      }
    } else if (key == "note") {
      request.operator_note = value;
    }
  }
  if (!request.error.empty()) {
    return request;
  }
  if (!saw_type) {
    request.error = "container_type is required in the retry request";
    return request;
  }
  request.valid = true;
  return request;
}

JsonValue build_manifest(const std::string& case_id,
                         const std::string& source_path,
                         const ProbeReport& report,
                         const std::string& state) {
  JsonValue manifest = JsonValue::make_object();
  manifest["schema_version"] = 1;
  manifest["case_id"] = case_id;
  manifest["state"] = state;
  manifest["created_at"] = utc_timestamp();
  manifest["updated_at"] = utc_timestamp();

  JsonValue source = JsonValue::make_object();
  source["original_path"] = source_path;
  source["preserved_path"] = "original/firmware.bin";
  source["size_bytes"] = static_cast<long long>(report.size);
  source["sha256"] = report.sha256;
  source["read_ok"] = report.readable;
  if (!report.error.empty()) {
    source["read_error"] = report.error;
  }
  manifest["source"] = std::move(source);

  JsonValue probe = JsonValue::make_object();
  probe["segment_size_bytes"] = static_cast<long long>(report.segment_size);
  JsonValue segments = JsonValue::make_array();
  for (const auto& segment : report.segments) {
    JsonValue item = JsonValue::make_object();
    item["index"] = static_cast<long long>(segment.index);
    item["offset"] = static_cast<long long>(segment.offset);
    item["length"] = static_cast<long long>(segment.length);
    item["sha256"] = segment.sha256;
    segments.push(std::move(item));
  }
  probe["segments"] = std::move(segments);

  JsonValue signatures = JsonValue::make_array();
  for (const auto& hit : report.signatures) {
    JsonValue item = JsonValue::make_object();
    item["offset"] = static_cast<long long>(hit.offset);
    item["signature"] = hit.signature;
    signatures.push(std::move(item));
  }
  probe["signature_hits"] = std::move(signatures);
  manifest["probe"] = std::move(probe);

  JsonValue review = JsonValue::make_object();
  review["container_type"] = "";
  review["offset"] = 0LL;
  review["operator_note"] = "";
  manifest["manual_review"] = std::move(review);
  manifest["attempts"] = JsonValue::make_array();
  return manifest;
}

std::string render_retry_template(const JsonValue& manifest) {
  std::ostringstream out;
  out << "# Manual container review for "
      << (manifest.contains("case_id") ? manifest.at("case_id").as_string()
                                       : std::string("unknown case"))
      << '\n';
  out << "# Edit container_type and offset, then run:\n";
  out << "#   fwctl retry --case <case-dir> --request "
         "retry_request.txt\n";
  out << "# Run 'fwctl list-formats' for accepted container_type values.\n";
  out << "# Decimal or 0x-prefixed hexadecimal offsets are accepted.\n";
  out << "container_type=\n";
  out << "offset=0\n";
  out << "note=\n";
  return out.str();
}

std::vector<AttemptRecord> extract_attempts(const JsonValue& manifest) {
  std::vector<AttemptRecord> records;
  if (!manifest.contains("attempts") ||
      !manifest.at("attempts").is_array()) {
    return records;
  }
  for (const auto& item : manifest.at("attempts").as_array()) {
    AttemptRecord record;
    if (item.contains("attempt_id")) {
      record.attempt_id = item.at("attempt_id").as_string();
    }
    if (item.contains("timestamp")) {
      record.timestamp = item.at("timestamp").as_string();
    }
    if (item.contains("container_type")) {
      record.container_type = item.at("container_type").as_string();
    }
    if (item.contains("offset")) {
      record.offset =
          static_cast<std::uintmax_t>(item.at("offset").as_integer());
    }
    if (item.contains("recognized")) {
      record.recognized = item.at("recognized").as_boolean();
    }
    if (item.contains("result")) {
      record.result = item.at("result").as_string();
    }
    if (item.contains("detail")) {
      record.detail = item.at("detail").as_string();
    }
    records.push_back(std::move(record));
  }
  return records;
}

}  // namespace fwctl
