#include "report_internal.hpp"

#include "fwaudit/error.hpp"
#include "fwaudit/sha256.hpp"
#include "image_internal.hpp"

#include <algorithm>
#include <cstdint>
#include <string>
#include <utility>

namespace fwaudit::detail {

Json component_to_json(const Component& component) {
    Json value(Json::Object{});
    value["name"] = component.name;
    value["path"] = component.path;
    value["type"] = component.type;
    if (!component.sha256.empty()) value["sha256"] = component.sha256;
    if (!component.target.empty()) value["target"] = component.target;
    if (!component.version.empty()) value["version"] = component.version;
    if (!component.architecture.empty())
        value["architecture"] = component.architecture;
    if (!component.vendor.empty()) value["vendor"] = component.vendor;
    if (!component.license.empty()) value["license"] = component.license;
    if (!component.source.empty()) value["source"] = component.source;
    if (component.has_size) value["size_bytes"] = component.size;
    if (component.has_mode) value["mode"] = mode_string(component.mode);
    return value;
}

Json boot_step_to_json(const BootStep& step) {
    Json value(Json::Object{});
    value["stage"] = step.stage;
    value["role"] = step.role;
    value["artifact"] = step.artifact;
    if (!step.sha256.empty()) value["sha256"] = step.sha256;
    if (!step.evidence.empty()) value["evidence"] = step.evidence;
    value["verified"] = step.verified;
    if (!step.source.empty()) value["source"] = step.source;
    return value;
}

Json risk_to_json(const RiskPermission& risk) {
    Json value(Json::Object{});
    if (!risk.path.empty()) value["path"] = risk.path;
    if (!risk.mode.empty()) value["mode"] = risk.mode;
    value["issue"] = risk.issue;
    value["severity"] = risk.severity;
    if (!risk.detail.empty()) value["detail"] = risk.detail;
    if (!risk.recommendation.empty())
        value["recommendation"] = risk.recommendation;
    if (!risk.source.empty()) value["source"] = risk.source;
    return value;
}

Json unknown_to_json(const UnknownItem& unknown) {
    Json value(Json::Object{});
    value["id"] = unknown.id;
    value["severity"] = unknown.severity;
    value["description"] = unknown.description;
    if (!unknown.source.empty()) value["source"] = unknown.source;
    if (!unknown.path.empty()) value["path"] = unknown.path;
    value["status"] = unknown.status.empty() ? "unresolved" : unknown.status;
    return value;
}

Json conclusion_material(const Json& report) {
    Json material(Json::Object{});
    material["schema"] = report.at("schema");
    material["report_id"] = report.at("report_id");
    material["version"] = report.at("version");
    material["image_sha256"] = report.at("image").at("sha256");
    material["conclusion"] = report.at("conclusion");
    material["conclusion_rationale"] = report.at("conclusion_rationale");
    material["components"] = report.at("components");
    material["boot_chain"] = report.at("boot_chain");
    material["high_risk_permissions"] = report.at("high_risk_permissions");
    material["unresolved_unknowns"] = report.at("unresolved_unknowns");
    return material;
}

std::string conclusion_digest(const Json& report) {
    return Sha256::hex(conclusion_material(report).canonical_dump());
}

BuiltReport build_report(ReportBuildRequest request) {
    MergedReport merged = merge_report(std::move(request.image), request.audit);
    if (request.report_id.empty()) {
        throw Error("report id must not be empty");
    }
    if (request.version == 0) {
        throw Error("report version must be positive");
    }

    Json report(Json::Object{});
    report["schema"] = "fwaudit.report/v1";
    report["kind"] = "firmware-audit-report";
    report["report_id"] = request.report_id;
    report["version"] = request.version;
    report["status"] = "published";
    report["frozen"] = true;
    report["published_at"] = request.published_at;
    if (request.previous_version == 0) {
        report["previous"] = nullptr;
    } else {
        Json previous(Json::Object{});
        previous["version"] = request.previous_version;
        previous["report_sha256"] = request.previous_report_sha256;
        report["previous"] = std::move(previous);
    }

    Json image(Json::Object{});
    image["source"] = merged.image.source;
    image["kind"] = merged.image.kind;
    image["format"] = merged.image.format;
    image["size_bytes"] = merged.image.size;
    image["sha256"] = merged.image.sha256;
    image["digest_algorithm"] = "sha256";
    image["digest_method"] = merged.image.digest_method;
    image["readable"] = merged.image.readable;
    report["image"] = std::move(image);

    Json audit(Json::Object{});
    audit["auditor"] = merged.auditor;
    audit["completed_at"] = merged.completed_at;
    Json device(Json::Object{});
    if (!merged.device_vendor.empty()) device["vendor"] = merged.device_vendor;
    if (!merged.device_model.empty()) device["model"] = merged.device_model;
    if (!merged.device_build.empty()) device["build"] = merged.device_build;
    audit["device"] = std::move(device);
    if (!merged.note.empty()) audit["note"] = merged.note;
    report["audit"] = std::move(audit);

    report["conclusion"] = merged.conclusion;
    report["conclusion_rationale"] = merged.conclusion_rationale;

    Json components(Json::Array{});
    for (const Component& component : merged.image.components) {
        components.push(component_to_json(component));
    }
    report["components"] = std::move(components);

    Json boot_chain(Json::Array{});
    for (const BootStep& step : merged.image.boot_chain) {
        boot_chain.push(boot_step_to_json(step));
    }
    report["boot_chain"] = std::move(boot_chain);

    Json risks(Json::Array{});
    for (const RiskPermission& risk : merged.image.high_risk_permissions) {
        risks.push(risk_to_json(risk));
    }
    report["high_risk_permissions"] = std::move(risks);

    Json unknowns(Json::Array{});
    for (const UnknownItem& unknown : merged.image.unresolved_unknowns) {
        unknowns.push(unknown_to_json(unknown));
    }
    report["unresolved_unknowns"] = std::move(unknowns);

    std::size_t file_count = 0;
    std::size_t package_count = 0;
    std::size_t symlink_count = 0;
    for (const Component& component : merged.image.components) {
        if (component.type == "file") ++file_count;
        if (component.type == "package") ++package_count;
        if (component.type == "symlink") ++symlink_count;
    }
    Json summary(Json::Object{});
    summary["components"] = static_cast<std::uint64_t>(merged.image.components.size());
    summary["file_entries"] = static_cast<std::uint64_t>(file_count);
    summary["software_packages"] = static_cast<std::uint64_t>(package_count);
    summary["symlinks"] = static_cast<std::uint64_t>(symlink_count);
    summary["boot_chain_steps"] =
        static_cast<std::uint64_t>(merged.image.boot_chain.size());
    summary["high_risk_permissions"] =
        static_cast<std::uint64_t>(merged.image.high_risk_permissions.size());
    summary["unresolved_unknowns"] =
        static_cast<std::uint64_t>(merged.image.unresolved_unknowns.size());
    report["summary"] = std::move(summary);

    BuiltReport built;
    built.conclusion_sha256 = ::fwaudit::detail::conclusion_digest(report);
    report["conclusion_sha256"] = built.conclusion_sha256;
    built.json = std::move(report);
    built.json_text = built.json.dump(2);
    built.markdown = render_markdown(built.json);
    return built;
}

} // namespace fwaudit::detail

namespace fwaudit {

BuiltReport build_report(ReportBuildRequest request) {
    return detail::build_report(std::move(request));
}

std::string conclusion_digest(const Json& report) {
    return detail::conclusion_digest(report);
}

} // namespace fwaudit
