#include "ingest.h"

#include <fstream>
#include <sstream>

#include "log.h"
#include "probe.h"
#include "sha256.h"

namespace fwctl {

namespace {

constexpr const char* kOriginalFile = "original/firmware.bin";

JsonValue archive_result_to_json(const ArchiveReadResult& result) {
  JsonValue value = JsonValue::make_object();
  value["recognized"] = result.recognized;
  value["container_type"] = result.container_type;
  value["format_name"] = result.format_name;
  value["compression"] = result.compression_name;
  value["offset"] = static_cast<long long>(result.offset);
  value["entry_count"] = static_cast<long long>(result.entries.size());
  if (!result.error.empty()) {
    value["error"] = result.error;
  }
  JsonValue entries = JsonValue::make_array();
  for (const auto& entry : result.entries) {
    JsonValue item = JsonValue::make_object();
    item["path"] = entry.path;
    item["size_bytes"] = static_cast<long long>(entry.size);
    item["is_directory"] = entry.is_directory;
    entries.push(std::move(item));
  }
  value["entries"] = std::move(entries);
  return value;
}

bool save_attempt_artifact(const fs::path& attempt_dir,
                           const ArchiveReadResult& result,
                           const std::string& request_hash) {
  std::ostringstream body;
  body << "attempt artifact\n";
  body << "generated_at: " << utc_timestamp() << '\n';
  body << "request_sha256: " << request_hash << '\n';
  body << "recognized: " << (result.recognized ? "true" : "false") << '\n';
  body << "container_type: " << result.container_type << '\n';
  body << "format_name: " << result.format_name << '\n';
  body << "compression: " << result.compression_name << '\n';
  body << "offset: " << result.offset << '\n';
  body << "entry_count: " << result.entries.size() << '\n';
  if (!result.error.empty()) {
    body << "error: " << result.error << '\n';
  }
  body << "\nentries:\n";
  for (const auto& entry : result.entries) {
    body << "  " << (entry.is_directory ? "d " : "f ") << entry.path
         << " (" << entry.size << " bytes)\n";
  }
  std::ofstream out(attempt_dir / "result.txt",
                    std::ios::binary | std::ios::trunc);
  if (!out) {
    return false;
  }
  out << body.str();
  return static_cast<bool>(out);
}

}  // namespace

IngestOutcome ingest_firmware(CaseStore& store, const std::string& source,
                              std::uintmax_t segment_size) {
  IngestOutcome outcome;
  std::error_code ec;
  if (!fs::exists(source, ec) || !fs::is_regular_file(source, ec)) {
    outcome.exit_code = ExitCode::IoError;
    outcome.message = "source file does not exist: " + source;
    return outcome;
  }

  FWLOG(Info) << "probing " << source;
  ProbeReport report = probe_file(source, segment_size);
  if (!report.readable) {
    outcome.exit_code = ExitCode::IoError;
    outcome.message = "cannot read source file: " + report.error;
    return outcome;
  }

  const fs::path case_dir = store.create_case(source, report);
  if (case_dir.empty()) {
    outcome.exit_code = ExitCode::IoError;
    outcome.message = "failed to create evidence case";
    return outcome;
  }
  outcome.case_dir = case_dir;

  FWLOG(Info) << "auto-detecting container format";
  ArchiveReadResult detected = read_archive(source, 0, "");

  std::string manifest_error;
  auto manifest = store.read_manifest(case_dir, &manifest_error);
  if (!manifest) {
    outcome.exit_code = ExitCode::IoError;
    outcome.message = manifest_error;
    return outcome;
  }

  JsonValue auto_attempt = archive_result_to_json(detected);
  auto_attempt["attempt_id"] = "attempt_000";
  auto_attempt["timestamp"] = utc_timestamp();
  auto_attempt["result"] =
      detected.recognized ? std::string("recognized")
                          : std::string("failed");
  auto_attempt["detail"] = detected.recognized
                               ? std::string("automatic detection")
                               : ("automatic detection failed: " +
                                  detected.error);
  (*manifest)["attempts"].push(std::move(auto_attempt));

  if (detected.recognized) {
    outcome.recognized = true;
    outcome.exit_code = ExitCode::Ok;
    (*manifest)["state"] = kStateRecognized;
    (*manifest)["detection"] = archive_result_to_json(detected);
    outcome.message = "recognized as " + detected.container_type +
                      " (" + detected.format_name + ")";
    store.append_journal(case_dir,
                         "auto_recognized type=" + detected.container_type);
  } else {
    outcome.recognized = false;
    outcome.exit_code = ExitCode::UnsupportedFormat;
    (*manifest)["state"] = kStateIngested;
    outcome.message =
        "unknown container format; evidence preserved, fill " +
        (case_dir / "retry_request.txt").string() + " and run 'fwctl retry'";
    store.append_journal(case_dir,
                         "auto_detection_failed reason=" + detected.error);
    FWLOG(Warn) << "unknown format, degraded handling engaged: "
                << case_dir;
  }
  (*manifest)["updated_at"] = utc_timestamp();
  store.write_manifest(case_dir, *manifest);
  return outcome;
}

RetryOutcome retry_case(CaseStore& store, const fs::path& case_dir,
                        const fs::path& request_path) {
  RetryOutcome outcome;
  std::string manifest_error;
  auto manifest = store.read_manifest(case_dir, &manifest_error);
  if (!manifest) {
    outcome.exit_code = ExitCode::NotFound;
    outcome.message = manifest_error;
    return outcome;
  }

  const auto request_text = read_text_file(request_path);
  if (!request_text) {
    outcome.exit_code = ExitCode::Usage;
    outcome.message = "cannot read retry request: " + request_path.string();
    return outcome;
  }
  RetryRequest request = CaseStore::parse_retry_request(*request_text);
  if (!request.valid) {
    outcome.exit_code = ExitCode::Usage;
    outcome.message = "invalid retry request: " + request.error;
    return outcome;
  }
  const std::string resolved_type =
      resolve_container_type(request.container_type);
  if (resolved_type.empty()) {
    outcome.exit_code = ExitCode::Usage;
    outcome.message = "unknown container_type '" + request.container_type +
                      "'; run 'fwctl list-formats'";
    return outcome;
  }

  const fs::path firmware = case_dir / kOriginalFile;
  if (!fs::exists(firmware)) {
    outcome.exit_code = ExitCode::IoError;
    outcome.message =
        "preserved original file missing: " + firmware.string();
    return outcome;
  }

  const fs::path attempt_dir = store.next_attempt_dir(case_dir);
  outcome.attempt_dir = attempt_dir;
  outcome.attempt_id = attempt_dir.filename().string();

  // Copy the exact request into the immutable attempt evidence.
  std::error_code ec;
  fs::copy_file(request_path, attempt_dir / "retry_request.txt",
                fs::copy_options::skip_existing, ec);
  const std::string request_hash =
      Sha256::hash_file_hex(request_path.string());

  FWLOG(Info) << "retrying with type=" << resolved_type
              << " offset=" << request.offset;
  ArchiveReadResult result =
      read_archive(firmware.string(), request.offset, resolved_type);

  save_attempt_artifact(attempt_dir, result, request_hash);

  JsonValue attempt = archive_result_to_json(result);
  attempt["attempt_id"] = outcome.attempt_id;
  attempt["timestamp"] = utc_timestamp();
  attempt["request_sha256"] = request_hash;
  attempt["note"] = request.operator_note;

  if (result.recognized) {
    outcome.recognized = true;
    outcome.exit_code = ExitCode::Ok;
    attempt["result"] = "recognized";
    attempt["detail"] = "manual retry succeeded";
    (*manifest)["state"] = kStateRecognized;
    (*manifest)["detection"] = archive_result_to_json(result);
    outcome.message = "retry succeeded: " + result.container_type +
                      " at offset " + std::to_string(result.offset);
    store.append_journal(case_dir,
                         "retry_success " + outcome.attempt_id + " type=" +
                             resolved_type +
                             " offset=" + std::to_string(request.offset));
  } else {
    // Critical: a failed retry must never erase prior evidence. State moves
    // to retry_failed but original file, probes and every prior attempt stay.
    outcome.recognized = false;
    outcome.exit_code = ExitCode::RetryFailed;
    attempt["result"] = "failed";
    attempt["detail"] = result.error;
    (*manifest)["state"] = kStateRetryFailed;
    outcome.message =
        "retry failed: " + result.error +
        "; all previous evidence remains under " + case_dir.string();
    store.append_journal(case_dir,
                         "retry_failed " + outcome.attempt_id + " reason=" +
                             result.error);
    FWLOG(Warn) << "retry failed; evidence preserved in " << case_dir;
  }
  (*manifest)["attempts"].push(std::move(attempt));

  JsonValue review = JsonValue::make_object();
  review["container_type"] = resolved_type;
  review["offset"] = static_cast<long long>(request.offset);
  review["operator_note"] = request.operator_note;
  (*manifest)["manual_review"] = std::move(review);
  (*manifest)["updated_at"] = utc_timestamp();

  std::string write_error;
  if (!store.write_manifest(case_dir, *manifest, &write_error)) {
    FWLOG(Error) << write_error;
  }
  return outcome;
}

std::string render_case_summary(const JsonValue& manifest) {
  std::ostringstream out;
  const auto get = [&](const char* key) -> std::string {
    return manifest.contains(key) ? manifest.at(key).as_string() : "";
  };
  out << "case: " << get("case_id") << '\n';
  out << "state: " << get("state") << '\n';
  out << "created: " << get("created_at") << '\n';
  out << "updated: " << get("updated_at") << '\n';
  if (manifest.contains("source")) {
    const auto& source = manifest.at("source");
    out << "source: "
        << (source.contains("original_path")
                ? source.at("original_path").as_string()
                : "")
        << '\n';
    out << "preserved: "
        << (source.contains("preserved_path")
                ? source.at("preserved_path").as_string()
                : "")
        << '\n';
    if (source.contains("size_bytes")) {
      out << "size: " << source.at("size_bytes").as_integer() << " bytes\n";
    }
    if (source.contains("sha256")) {
      out << "sha256: " << source.at("sha256").as_string() << '\n';
    }
  }
  if (manifest.contains("probe")) {
    const auto& probe = manifest.at("probe");
    if (probe.contains("segments")) {
      out << "segments: " << probe.at("segments").as_array().size() << '\n';
    }
    if (probe.contains("signature_hits")) {
      out << "signature hits:\n";
      for (const auto& hit : probe.at("signature_hits").as_array()) {
        out << "  offset " << hit.at("offset").as_integer() << ": "
            << hit.at("signature").as_string() << '\n';
      }
    }
  }
  const auto attempts = extract_attempts(manifest);
  out << "attempts: " << attempts.size() << '\n';
  for (const auto& attempt : attempts) {
    out << "  " << attempt.attempt_id << ' ' << attempt.result
        << " type=" << attempt.container_type
        << " offset=" << attempt.offset;
    if (!attempt.detail.empty()) {
      out << " (" << attempt.detail << ')';
    }
    out << '\n';
  }
  return out.str();
}

}  // namespace fwctl
