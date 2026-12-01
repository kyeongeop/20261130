#include "firmware_verifier/report.hpp"

#include <cstdint>
#include <cstdio>
#include <filesystem>
#include <fstream>
#include <stdexcept>
#include <string>
#include <string_view>

namespace firmware_verifier {
namespace {

std::string escape_html(std::string_view value) {
  std::string output;
  output.reserve(value.size() + 16);
  for (const char ch : value) {
    switch (ch) {
      case '&': output += "&amp;"; break;
      case '<': output += "&lt;"; break;
      case '>': output += "&gt;"; break;
      case '"': output += "&quot;"; break;
      case '\'': output += "&#39;"; break;
      default: output.push_back(ch);
    }
  }
  return output;
}

std::string_view state_class(CheckState state) {
  switch (state) {
    case CheckState::passed: return "passed";
    case CheckState::failed: return "failed";
    case CheckState::skipped: return "skipped";
  }
  return "skipped";
}

std::string human_size(std::uint64_t size) {
  constexpr std::uint64_t kUnit = 1024;
  if (size < kUnit) {
    return std::to_string(size) + " B";
  }
  constexpr std::string_view kUnits[] = {"KiB", "MiB", "GiB", "TiB"};
  double value = static_cast<double>(size);
  std::size_t unit = 0;
  while (value >= static_cast<double>(kUnit) && unit + 1 < 4) {
    value /= static_cast<double>(kUnit);
    ++unit;
  }
  char buffer[32];
  std::snprintf(buffer, sizeof(buffer), "%.1f %s", value,
                std::string(kUnits[unit]).c_str());
  return buffer;
}

void append_metadata(std::string& html, std::string_view label,
                     std::string_view value) {
  if (value.empty()) {
    return;
  }
  html += "<div class=\"meta\"><span>";
  html += escape_html(label);
  html += "</span><strong>";
  html += escape_html(value);
  html += "</strong></div>";
}

constexpr std::string_view kStyle = R"CSS(
:root{color-scheme:light;--ink:#16211d;--muted:#64726c;--line:#dbe3df;
--paper:#f4f7f5;--card:#fff;--green:#117a52;--red:#b42318;--amber:#a15c00;
--violet:#6b3fa0;--gray:#667085}
*{box-sizing:border-box}body{margin:0;background:var(--paper);color:var(--ink);
font:15px/1.55 Inter,system-ui,-apple-system,"Segoe UI",sans-serif}
main{max-width:1120px;margin:0 auto;padding:36px 24px 64px}
.hero{background:var(--card);border:1px solid var(--line);border-radius:18px;
padding:28px 30px;box-shadow:0 10px 30px rgba(22,33,29,.06);
border-top:6px solid var(--gray)}
.hero.valid{border-top-color:var(--green)}.hero.missing_signature{border-top-color:var(--amber)}
.hero.invalid_signature,.hero.error{border-top-color:var(--red)}
.hero.untrusted{border-top-color:var(--violet)}
.eyebrow{text-transform:uppercase;letter-spacing:.12em;color:var(--muted);
font-size:12px;font-weight:700}h1{margin:8px 0 12px;font-size:30px;line-height:1.2}
.verdict{display:inline-block;padding:6px 12px;border-radius:999px;color:#fff;
font-weight:800;letter-spacing:.04em;font-size:13px;background:var(--gray)}
.verdict.valid{background:var(--green)}.verdict.missing_signature{background:var(--amber)}
.verdict.invalid_signature,.verdict.error{background:var(--red)}
.verdict.untrusted{background:var(--violet)}
.reason{margin:16px 0 0;color:var(--red);font-weight:600}
.meta-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(210px,1fr));
gap:12px;margin-top:18px}.meta{background:var(--paper);border-radius:10px;
padding:10px 12px;min-width:0}.meta span{display:block;color:var(--muted);
font-size:12px;text-transform:uppercase;letter-spacing:.05em}
.meta strong{display:block;overflow-wrap:anywhere;font:600 13px/1.45 ui-monospace,
SFMono-Regular,Consolas,monospace}
h2{font-size:19px;margin:34px 0 12px}.checks{display:grid;gap:12px}
.check{background:var(--card);border:1px solid var(--line);border-radius:14px;
padding:16px 18px;border-left:5px solid var(--gray)}
.check.passed{border-left-color:var(--green)}.check.failed{border-left-color:var(--red)}
.check.skipped{border-left-color:var(--gray)}
.check-head{display:flex;align-items:center;justify-content:space-between;gap:12px}
.check h3{font-size:16px;margin:0}.pill{font-size:11px;text-transform:uppercase;
letter-spacing:.06em;font-weight:800;padding:4px 9px;border-radius:999px;
background:#eef2f0;color:var(--gray)}.passed .pill{background:#e5f5ee;color:var(--green)}
.failed .pill{background:#fdeceb;color:var(--red)}.check p{margin:8px 0 0;color:#34423c}
pre{white-space:pre-wrap;overflow-wrap:anywhere;background:#f6f8f7;border:1px solid var(--line);
border-radius:9px;padding:10px 12px;margin:10px 0 0;font:12px/1.5 ui-monospace,
SFMono-Regular,Consolas,monospace}table{width:100%;border-collapse:collapse;
background:var(--card);border:1px solid var(--line);border-radius:12px;overflow:hidden}
th,td{text-align:left;padding:10px 12px;border-bottom:1px solid var(--line);
vertical-align:top}th{font-size:12px;text-transform:uppercase;letter-spacing:.05em;
color:var(--muted);background:#f8faf9}tr:last-child td{border-bottom:0}
td.mono,.mono{font-family:ui-monospace,SFMono-Regular,Consolas,monospace;
font-size:12px;overflow-wrap:anywhere}.signer{background:var(--card);
border:1px solid var(--line);border-radius:14px;padding:18px}
.signer dl{display:grid;grid-template-columns:130px 1fr;gap:8px 14px;margin:0}
.signer dt{color:var(--muted)}.signer dd{margin:0;overflow-wrap:anywhere}
.footer{margin-top:36px;color:var(--muted);font-size:12px}
@media(max-width:640px){main{padding:18px 12px 40px}.hero{padding:22px}
h1{font-size:24px}.signer dl{grid-template-columns:1fr}.signer dd{margin-bottom:8px}}
)CSS";

std::string render_check(const CheckResult& check) {
  std::string html = "<article class=\"check ";
  html += state_class(check.state);
  html += "\"><div class=\"check-head\"><h3>";
  html += escape_html(check.title);
  html += "</h3><span class=\"pill\">";
  html += to_string(check.state);
  html += "</span></div><p>";
  html += escape_html(check.summary);
  html += "</p>";
  for (const auto& detail : check.details) {
    html += "<pre>";
    html += escape_html(detail);
    html += "</pre>";
  }
  html += "</article>";
  return html;
}

}  // namespace

std::string render_html_report(const VerificationReport& report) {
  const auto verdict = std::string(to_string(report.verdict));
  std::string html;
  html.reserve(22000);
  html += "<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\">";
  html += "<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">";
  html += "<title>Firmware signature verification</title><style>";
  html += kStyle;
  html += "</style></head><body><main>";
  html += "<section class=\"hero ";
  html += verdict;
  html += "\"><div class=\"eyebrow\">Firmware release verification</div>";
  html += "<h1>Firmware image signature verification</h1>";
  html += "<span class=\"verdict ";
  html += verdict;
  html += "\">";
  html += escape_html(verdict);
  html += "</span>";
  if (!report.error.empty()) {
    html += "<p class=\"reason\">";
    html += escape_html(report.error);
    html += "</p>";
  }
  html += "<div class=\"meta-grid\">";
  append_metadata(html, "Input", report.input_path);
  append_metadata(html, "Mode", report.mode);
  append_metadata(html, "Product", report.product);
  append_metadata(html, "Version", report.version);
  append_metadata(html, "Signed at", report.signed_at);
  append_metadata(html, "Verified at", report.verified_at);
  append_metadata(html, "Package SHA-256", report.package_sha256);
  append_metadata(html, "Trust store", report.trust_store);
  html += "</div></section>";

  html += "<h2>Verification checks</h2><section class=\"checks\">";
  for (const auto& check : report.checks) {
    html += render_check(check);
  }
  html += "</section>";

  if (!report.files.empty()) {
    html += "<h2>Signed image files</h2><table><thead><tr>";
    html += "<th>Path</th><th>Size</th><th>SHA-256</th></tr></thead><tbody>";
    for (const auto& file : report.files) {
      html += "<tr><td class=\"mono\">";
      html += escape_html(file.path);
      html += "</td><td>";
      html += escape_html(human_size(file.size));
      html += "</td><td class=\"mono\">";
      html += escape_html(file.sha256);
      html += "</td></tr>";
    }
    html += "</tbody></table>";
  }

  if (!report.signer.subject.empty()) {
    html += "<h2>Signer certificate</h2><section class=\"signer\"><dl>";
    const auto item = [&html](const char* name, const std::string& value) {
      if (!value.empty()) {
        html += "<dt>";
        html += name;
        html += "</dt><dd class=\"mono\">";
        html += escape_html(value);
        html += "</dd>";
      }
    };
    item("Subject", report.signer.subject);
    item("Issuer", report.signer.issuer);
    item("Serial", report.signer.serial);
    item("Not before", report.signer.not_before);
    item("Not after", report.signer.not_after);
    item("SHA-256 fingerprint", report.signer.sha256_fingerprint);
    item("Digest algorithm", report.signer.digest_algorithm);
    item("Signature algorithm", report.signer.signature_algorithm);
    html += "</dl></section>";
  }

  if (!report.diagnostics.empty()) {
    html += "<h2>Diagnostics</h2><section class=\"check failed\">";
    for (const auto& diagnostic : report.diagnostics) {
      html += "<pre>";
      html += escape_html(diagnostic);
      html += "</pre>";
    }
    html += "</section>";
  }
  html += "<div class=\"footer\">Generated by firmware-verify. ";
  html += "Exit code ";
  html += std::to_string(exit_code(report.verdict));
  html += ".</div></main></body></html>";
  return html;
}

void write_text_file(const std::filesystem::path& path,
                     const std::string& contents) {
  if (path.has_parent_path() && !path.parent_path().empty()) {
    std::error_code error;
    std::filesystem::create_directories(path.parent_path(), error);
    if (error) {
      throw std::runtime_error("cannot create report directory: " +
                               error.message());
    }
  }
  std::ofstream output(path, std::ios::binary | std::ios::trunc);
  if (!output) {
    throw std::runtime_error("cannot open report for writing: " +
                             path.string());
  }
  output.write(contents.data(), static_cast<std::streamsize>(contents.size()));
  output.flush();
  if (!output) {
    throw std::runtime_error("cannot write report: " + path.string());
  }
}

}  // namespace firmware_verifier
