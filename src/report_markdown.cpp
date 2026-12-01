#include "report_internal.hpp"

#include "fwaudit/error.hpp"

#include <algorithm>
#include <cstdint>
#include <string>
#include <string_view>

namespace fwaudit::detail {
namespace {

std::string cell(std::string_view text) {
    std::string output;
    output.reserve(text.size() + 8);
    for (const char c : text) {
        switch (c) {
        case '|': output += "\\|"; break;
        case '\n': output += "<br>"; break;
        case '\r': break;
        default: output.push_back(c); break;
        }
    }
    if (output.empty()) {
        output = "-";
    }
    return output;
}

std::string text_field(const Json& object, std::string_view key) {
    const Json* value = object.find(key);
    if (value == nullptr || value->is_null()) {
        return "";
    }
    return value->is_string() ? value->as_string() : "";
}

std::uint64_t integer_field(const Json& object, std::string_view key) {
    const Json* value = object.find(key);
    if (value == nullptr || !value->is_integer()) {
        return 0;
    }
    return static_cast<std::uint64_t>(value->as_integer());
}

bool bool_field(const Json& object, std::string_view key) {
    const Json* value = object.find(key);
    return value != nullptr && value->is_bool() && value->as_bool();
}

std::string conclusion_label(const std::string& conclusion) {
    if (conclusion == "approved") return "APPROVED";
    if (conclusion == "rejected") return "REJECTED";
    return "NEEDS REVIEW";
}

} // namespace

std::string render_markdown(const Json& report) {
    const Json& image = report.at("image");
    const Json& audit = report.at("audit");
    const Json& summary = report.at("summary");
    const std::string report_id = text_field(report, "report_id");
    const std::string conclusion = text_field(report, "conclusion");

    std::string output;
    output += "# Firmware Audit Report\n\n";
    output += "- Report ID: `" + report_id + "`\n";
    output += "- Version: " + std::to_string(integer_field(report, "version")) + "\n";
    output += "- Published (UTC): " + text_field(report, "published_at") + "\n";
    output += "- Frozen: yes\n";
    output += "- Result: **" + conclusion_label(conclusion) + "**\n";
    output += "- Rationale: " + cell(text_field(report, "conclusion_rationale")) +
              "\n\n";

    output += "## Image Digest\n\n";
    output += "| Field | Value |\n|---|---|\n";
    output += "| Source | `" + cell(text_field(image, "source")) + "` |\n";
    output += "| Format | " + cell(text_field(image, "format")) + " |\n";
    output += "| Size | " + std::to_string(integer_field(image, "size_bytes")) +
              " bytes |\n";
    output += "| SHA-256 | `" + cell(text_field(image, "sha256")) + "` |\n";
    output += "| Digest method | " + cell(text_field(image, "digest_method")) +
              " |\n\n";

    output += "## Audit Handoff\n\n";
    const Json& device = audit.at("device");
    output += "- Auditor: " + cell(text_field(audit, "auditor")) + "\n";
    output += "- Audit completed (UTC): " + text_field(audit, "completed_at") + "\n";
    output += "- Device vendor: " + cell(text_field(device, "vendor")) + "\n";
    output += "- Device model: " + cell(text_field(device, "model")) + "\n";
    output += "- Device build: " + cell(text_field(device, "build")) + "\n";
    if (const Json* note = audit.find("note"); note != nullptr && note->is_string()) {
        output += "- Note: " + cell(note->as_string()) + "\n";
    }
    output += "\n";

    output += "## Inventory Summary\n\n";
    output += "| Components | Files | Packages | Symlinks | Boot steps | High-risk permissions | Unresolved unknowns |\n";
    output += "|---:|---:|---:|---:|---:|---:|---:|\n";
    output += "| " + std::to_string(integer_field(summary, "components")) +
              " | " + std::to_string(integer_field(summary, "file_entries")) +
              " | " + std::to_string(integer_field(summary, "software_packages")) +
              " | " + std::to_string(integer_field(summary, "symlinks")) +
              " | " + std::to_string(integer_field(summary, "boot_chain_steps")) +
              " | " + std::to_string(integer_field(summary, "high_risk_permissions")) +
              " | " + std::to_string(integer_field(summary, "unresolved_unknowns")) +
              " |\n\n";

    output += "## Component Inventory\n\n";
    const Json::Array& components = report.at("components").as_array();
    if (components.empty()) {
        output += "No components were discovered.\n\n";
    } else {
        output += "| Path | Type | Name | Version | Mode | SHA-256 |\n";
        output += "|---|---|---|---|---|---|\n";
        for (const Json& component : components) {
            output += "| `" + cell(text_field(component, "path")) + "` | " +
                      cell(text_field(component, "type")) + " | " +
                      cell(text_field(component, "name")) + " | " +
                      cell(text_field(component, "version")) + " | " +
                      cell(text_field(component, "mode")) + " | `" +
                      cell(text_field(component, "sha256")) + "` |\n";
        }
        output += "\n";
    }

    output += "## Boot Chain\n\n";
    const Json::Array& boot_chain = report.at("boot_chain").as_array();
    if (boot_chain.empty()) {
        output += "No boot-chain artifacts were identified. Review the unresolved unknown items.\n\n";
    } else {
        output += "| Stage | Role | Artifact | Verified | SHA-256 |\n";
        output += "|---:|---|---|---|---|\n";
        for (const Json& step : boot_chain) {
            output += "| " + std::to_string(integer_field(step, "stage")) + " | " +
                      cell(text_field(step, "role")) + " | `" +
                      cell(text_field(step, "artifact")) + "` | " +
                      (bool_field(step, "verified") ? "yes" : "no") + " | `" +
                      cell(text_field(step, "sha256")) + "` |\n";
        }
        output += "\n";
    }

    output += "## High-Risk Permissions\n\n";
    const Json::Array& risks = report.at("high_risk_permissions").as_array();
    if (risks.empty()) {
        output += "No high-risk permissions were reported.\n\n";
    } else {
        output += "| Severity | Path | Mode | Issue | Detail |\n";
        output += "|---|---|---|---|---|\n";
        for (const Json& risk : risks) {
            output += "| " + cell(text_field(risk, "severity")) + " | `" +
                      cell(text_field(risk, "path")) + "` | " +
                      cell(text_field(risk, "mode")) + " | " +
                      cell(text_field(risk, "issue")) + " | " +
                      cell(text_field(risk, "detail")) + " |\n";
        }
        output += "\n";
    }

    output += "## Unresolved Unknowns\n\n";
    const Json::Array& unknowns = report.at("unresolved_unknowns").as_array();
    if (unknowns.empty()) {
        output += "No unresolved unknown items were reported.\n\n";
    } else {
        output += "| ID | Severity | Path | Description |\n";
        output += "|---|---|---|---|\n";
        for (const Json& unknown : unknowns) {
            output += "| `" + cell(text_field(unknown, "id")) + "` | " +
                      cell(text_field(unknown, "severity")) + " | `" +
                      cell(text_field(unknown, "path")) + "` | " +
                      cell(text_field(unknown, "description")) + " |\n";
        }
        output += "\n";
    }

    output += "The publication directory also contains `publication.json` with "
              "the SHA-256 of this report. Published versions are immutable; "
              "a re-audit creates a new version.\n";
    return output;
}

} // namespace fwaudit::detail
