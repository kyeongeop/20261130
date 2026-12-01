#pragma once

#include "fwaudit/report.hpp"

#include <string>

namespace fwaudit::detail {

struct MergedReport {
    ImageScan image;
    std::string conclusion;
    std::string conclusion_rationale;
    std::string auditor;
    std::string completed_at;
    std::string note;
    std::string device_vendor;
    std::string device_model;
    std::string device_build;
};

MergedReport merge_report(ImageScan image, const AuditInput& audit);
BuiltReport build_report(ReportBuildRequest request);

Json component_to_json(const Component& component);
Json boot_step_to_json(const BootStep& step);
Json risk_to_json(const RiskPermission& risk);
Json unknown_to_json(const UnknownItem& unknown);

Json conclusion_material(const Json& report);
std::string render_markdown(const Json& report);

} // namespace fwaudit::detail
