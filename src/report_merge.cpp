#include "report_internal.hpp"

#include "fwaudit/error.hpp"
#include "image_internal.hpp"

#include <algorithm>
#include <cctype>
#include <string>
#include <string_view>

namespace fwaudit::detail {
namespace {

std::string normalize_conclusion(std::string value) {
    value = lower_ascii(value);
    value.erase(value.begin(), std::find_if(value.begin(), value.end(),
                  [](unsigned char c) { return std::isspace(c) == 0; }));
    value.erase(std::find_if(value.rbegin(), value.rend(),
                              [](unsigned char c) { return std::isspace(c) == 0; })
                    .base(),
                value.end());
    std::replace(value.begin(), value.end(), '-', '_');
    std::replace(value.begin(), value.end(), ' ', '_');
    value.erase(std::unique(value.begin(), value.end(),
                            [](char left, char right) {
                                return left == '_' && right == '_';
                            }),
                value.end());
    if (value == "approved" || value == "approve" || value == "pass" ||
        value == "passed" || value == "ok") {
        return "approved";
    }
    if (value == "rejected" || value == "reject" || value == "fail" ||
        value == "failed" || value == "blocked") {
        return "rejected";
    }
    if (value == "needs_review" || value == "needs-review" ||
        value == "review" || value == "pending" || value == "unknown") {
        return "needs_review";
    }
    if (value == "conditional" || value == "conditionally_approved" ||
        value == "review_required" || value == "manual_review") {
        return "needs_review";
    }
    throw Error("unsupported audit conclusion '" + value +
                "'; use approved, rejected, or needs_review");
}

bool has_severity(const std::vector<RiskPermission>& risks, std::string_view s) {
    return std::any_of(risks.begin(), risks.end(), [&](const RiskPermission& risk) {
        return risk.severity == s;
    });
}

bool has_severity(const std::vector<UnknownItem>& items, std::string_view s) {
    return std::any_of(items.begin(), items.end(), [&](const UnknownItem& item) {
        return item.severity == s;
    });
}

void merge_components(ImageScan& image, const std::vector<Component>& explicit_components) {
    for (const Component& incoming : explicit_components) {
        Component* existing = nullptr;
        for (Component& component : image.components) {
            if (component.path == incoming.path) {
                existing = &component;
                break;
            }
        }
        if (existing == nullptr) {
            image.components.push_back(incoming);
            if (image.components.back().type.empty()) {
                image.components.back().type = "software";
            }
            continue;
        }
        if (!incoming.name.empty()) existing->name = incoming.name;
        if (!incoming.type.empty()) existing->type = incoming.type;
        if (!incoming.sha256.empty()) existing->sha256 = incoming.sha256;
        if (!incoming.target.empty()) existing->target = incoming.target;
        if (!incoming.version.empty()) existing->version = incoming.version;
        if (!incoming.architecture.empty()) existing->architecture = incoming.architecture;
        if (!incoming.vendor.empty()) existing->vendor = incoming.vendor;
        if (!incoming.license.empty()) existing->license = incoming.license;
        if (!incoming.source.empty()) existing->source = incoming.source;
        if (incoming.has_size) {
            existing->size = incoming.size;
            existing->has_size = true;
        }
        if (incoming.has_mode) {
            existing->mode = incoming.mode;
            existing->has_mode = true;
        }
    }
}

void merge_boot_chain(ImageScan& image, const std::vector<BootStep>& explicit_steps) {
    for (const BootStep& incoming : explicit_steps) {
        BootStep* existing = nullptr;
        for (BootStep& step : image.boot_chain) {
            if (step.stage == incoming.stage && step.role == incoming.role &&
                step.artifact == incoming.artifact) {
                existing = &step;
                break;
            }
        }
        if (existing == nullptr) {
            image.boot_chain.push_back(incoming);
            continue;
        }
        if (!incoming.sha256.empty()) existing->sha256 = incoming.sha256;
        if (!incoming.evidence.empty()) existing->evidence = incoming.evidence;
        existing->verified = incoming.verified;
        if (!incoming.source.empty()) existing->source = incoming.source;
    }
}

void merge_risks(ImageScan& image,
                 const std::vector<RiskPermission>& explicit_risks) {
    for (const RiskPermission& incoming : explicit_risks) {
        RiskPermission* existing = nullptr;
        for (RiskPermission& risk : image.high_risk_permissions) {
            if (risk.path == incoming.path && risk.issue == incoming.issue) {
                existing = &risk;
                break;
            }
        }
        if (existing == nullptr) {
            image.high_risk_permissions.push_back(incoming);
        } else {
            *existing = incoming;
        }
    }
}

void merge_unknowns(ImageScan& image,
                    const std::vector<UnknownItem>& explicit_unknowns) {
    for (const UnknownItem& incoming : explicit_unknowns) {
        UnknownItem* existing = nullptr;
        for (UnknownItem& unknown : image.unresolved_unknowns) {
            if (unknown.id == incoming.id && unknown.path == incoming.path) {
                existing = &unknown;
                break;
            }
        }
        if (existing == nullptr) {
            image.unresolved_unknowns.push_back(incoming);
        } else {
            *existing = incoming;
        }
    }
}

} // namespace

MergedReport merge_report(ImageScan image, const AuditInput& audit) {
    merge_components(image, audit.components);
    merge_boot_chain(image, audit.boot_chain);
    merge_risks(image, audit.high_risk_permissions);
    merge_unknowns(image, audit.unresolved_unknowns);
    sort_and_deduplicate(image);

    MergedReport merged;
    merged.image = std::move(image);
    merged.auditor = audit.auditor.value_or("not-supplied");
    merged.completed_at = audit.completed_at.value_or(now_utc());
    merged.note = audit.note.value_or("");
    merged.device_vendor = audit.device_vendor;
    merged.device_model = audit.device_model;
    merged.device_build = audit.device_build;

    if (audit.conclusion && !audit.conclusion->empty()) {
        merged.conclusion = normalize_conclusion(*audit.conclusion);
    } else if (has_severity(merged.image.high_risk_permissions, "critical") ||
               has_severity(merged.image.unresolved_unknowns, "critical")) {
        merged.conclusion = "rejected";
    } else if (!merged.image.high_risk_permissions.empty() ||
               !merged.image.unresolved_unknowns.empty()) {
        merged.conclusion = "needs_review";
    } else {
        merged.conclusion = "approved";
    }

    if (audit.rationale && !audit.rationale->empty()) {
        merged.conclusion_rationale = *audit.rationale;
    } else if (merged.conclusion == "approved") {
        merged.conclusion_rationale =
            "No unresolved unknowns or high-risk permissions were reported.";
    } else if (merged.conclusion == "rejected") {
        merged.conclusion_rationale =
            "At least one critical risk or unresolved unknown blocks approval.";
    } else {
        merged.conclusion_rationale =
            "Unresolved unknowns or high-risk permissions require device-team review.";
    }
    return merged;
}

} // namespace fwaudit::detail
