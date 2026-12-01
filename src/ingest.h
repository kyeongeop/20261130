#pragma once

#include <optional>
#include <string>

#include "archive_reader.h"
#include "common.h"
#include "evidence.h"

namespace fwctl {

struct IngestOutcome {
  ExitCode exit_code = ExitCode::Ok;
  fs::path case_dir;
  bool recognized = false;
  std::string message;
};

struct RetryOutcome {
  ExitCode exit_code = ExitCode::Ok;
  bool recognized = false;
  std::string attempt_id;
  fs::path attempt_dir;
  std::string message;
};

// Runs probing and automatic container detection. Unrecognized containers
// are preserved as degraded cases instead of failing the whole pipeline.
IngestOutcome ingest_firmware(CaseStore& store, const std::string& source,
                              std::uintmax_t segment_size);

// Re-runs container parsing using the operator-filled retry request. All
// evidence from previous attempts is retained, even when this attempt fails.
RetryOutcome retry_case(CaseStore& store, const fs::path& case_dir,
                        const fs::path& request_path);

// Human-readable summary of a case manifest.
std::string render_case_summary(const JsonValue& manifest);

}  // namespace fwctl
