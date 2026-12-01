#pragma once

#include <cstdint>
#include <optional>
#include <string>
#include <vector>

#include "common.h"
#include "json.h"
#include "probe.h"

namespace fwctl {

inline constexpr const char* kStateIngested = "unknown_pending_review";
inline constexpr const char* kStateRecognized = "recognized";
inline constexpr const char* kStateRetryFailed = "retry_failed";

struct RetryRequest {
  std::string container_type;
  std::uintmax_t offset = 0;
  std::string operator_note;
  bool valid = false;
  std::string error;
};

struct AttemptRecord {
  std::string attempt_id;
  std::string timestamp;
  std::string container_type;
  std::uintmax_t offset = 0;
  bool recognized = false;
  std::string result;       // recognized | failed
  std::string detail;
};

class CaseStore {
 public:
  explicit CaseStore(fs::path root);

  const fs::path& root() const { return root_; }

  // Creates a new evidence case directory and preserves the source file by
  // copying it. Returns empty path on failure.
  fs::path create_case(const std::string& source_path,
                       const ProbeReport& report);

  // Writes or atomically replaces the manifest while keeping a timestamped
  // backup of every previous revision.
  bool write_manifest(const fs::path& case_dir, const JsonValue& manifest,
                      std::string* error = nullptr);
  std::optional<JsonValue> read_manifest(const fs::path& case_dir,
                                         std::string* error = nullptr);

  // Creates the next attempt directory (attempt_001, attempt_002, ...).
  fs::path next_attempt_dir(const fs::path& case_dir);

  // Appends one line to the append-only case journal.
  bool append_journal(const fs::path& case_dir, const std::string& line,
                      std::string* error = nullptr);

  // Parses a human-filled retry request file.
  static RetryRequest parse_retry_request(const std::string& text);

 private:
  fs::path root_;
};

// Builds the manifest JSON document from a probe report.
JsonValue build_manifest(const std::string& case_id,
                         const std::string& source_path,
                         const ProbeReport& report,
                         const std::string& state);

// Renders the human-editable retry request template.
std::string render_retry_template(const JsonValue& manifest);

// Extracts attempt records from a manifest.
std::vector<AttemptRecord> extract_attempts(const JsonValue& manifest);

}  // namespace fwctl
