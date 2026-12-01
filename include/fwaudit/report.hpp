#pragma once

#include "fwaudit/image_scan.hpp"
#include "fwaudit/json.hpp"

#include <cstdint>
#include <optional>
#include <string>
#include <vector>

namespace fwaudit {

struct AuditInput {
    std::optional<std::string> conclusion;
    std::optional<std::string> rationale;
    std::optional<std::string> auditor;
    std::optional<std::string> completed_at;
    std::optional<std::string> note;
    std::string device_vendor;
    std::string device_model;
    std::string device_build;
    std::vector<Component> components;
    std::vector<BootStep> boot_chain;
    std::vector<RiskPermission> high_risk_permissions;
    std::vector<UnknownItem> unresolved_unknowns;
};

struct ReportBuildRequest {
    ImageScan image;
    AuditInput audit;
    std::string report_id;
    std::uint64_t version = 1;
    std::string published_at;
    std::uint64_t previous_version = 0;
    std::string previous_report_sha256;
};

struct BuiltReport {
    Json json;
    std::string json_text;
    std::string markdown;
    std::string conclusion_sha256;
};

AuditInput parse_audit_input(const Json& input);
BuiltReport build_report(ReportBuildRequest request);
std::string conclusion_digest(const Json& report);

} // namespace fwaudit
