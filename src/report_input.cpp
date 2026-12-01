#include "fwaudit/report.hpp"

#include "fwaudit/error.hpp"
#include "image_internal.hpp"

#include <algorithm>
#include <cctype>
#include <cstdint>
#include <optional>
#include <string>
#include <string_view>

namespace fwaudit {
namespace {

const Json* object_field(const Json& object, std::string_view key) {
    if (!object.is_object()) {
        return nullptr;
    }
    return object.find(key);
}

std::optional<std::string> string_field(const Json& object, std::string_view key) {
    const Json* value = object_field(object, key);
    if (value == nullptr || value->is_null()) {
        return std::nullopt;
    }
    if (!value->is_string()) {
        throw Error("field '" + std::string(key) + "' must be a string");
    }
    return value->as_string();
}

std::optional<std::string> first_string(const Json& input,
                                        std::string_view key) {
    if (auto value = string_field(input, key)) {
        return value;
    }
    if (const Json* audit = object_field(input, "audit")) {
        return string_field(*audit, key);
    }
    return std::nullopt;
}

std::uint64_t nonnegative_integer(const Json& value, std::string_view field) {
    if (value.is_integer() && value.as_integer() >= 0) {
        return static_cast<std::uint64_t>(value.as_integer());
    }
    if (value.is_number() && value.as_number() >= 0 &&
        value.as_number() <= 9.0e15) {
        return static_cast<std::uint64_t>(value.as_number());
    }
    throw Error("field '" + std::string(field) +
                "' must be a non-negative integer");
}

std::string lowercase(std::string value) {
    std::transform(value.begin(), value.end(), value.begin(), [](unsigned char c) {
        return static_cast<char>(std::tolower(c));
    });
    return value;
}

std::string normalize_severity(std::string value) {
    value = lowercase(std::move(value));
    if (value == "info" || value == "informational") return "low";
    if (value == "warn" || value == "warning") return "medium";
    if (value == "critical" || value == "high" || value == "medium" ||
        value == "low") {
        return value;
    }
    return "medium";
}

std::string field_or_empty(const Json& object, std::string_view key) {
    return string_field(object, key).value_or("");
}

std::uint32_t parse_mode(const Json& value) {
    if (value.is_integer()) {
        const auto mode = value.as_integer();
        if (mode < 0 || mode > 07777) {
            throw Error("permission mode is out of range");
        }
        return static_cast<std::uint32_t>(mode);
    }
    if (!value.is_string()) {
        throw Error("permission mode must be an octal string or an integer");
    }
    const std::string text = value.as_string();
    if (text.empty() || text.size() > 5) {
        throw Error("invalid octal permission mode");
    }
    std::uint32_t mode = 0;
    for (const char c : text) {
        if (c < '0' || c > '7') {
            throw Error("invalid octal permission mode: " + text);
        }
        mode = (mode << 3U) | static_cast<std::uint32_t>(c - '0');
    }
    return mode;
}

Component parse_component(const Json& value) {
    if (!value.is_object()) {
        throw Error("audit components must be objects");
    }
    Component component;
    component.path = field_or_empty(value, "path");
    component.name = field_or_empty(value, "name");
    if (component.path.empty() && component.name.empty()) {
        throw Error("audit component requires a path or name");
    }
    if (component.path.empty()) {
        component.path = "/software/" + component.name;
    } else {
        component.path = detail::normalize_image_path(component.path).path;
    }
    if (component.name.empty()) {
        const std::size_t slash = component.path.find_last_of('/');
        component.name = slash == std::string::npos
                             ? component.path
                             : component.path.substr(slash + 1);
    }
    component.type = string_field(value, "type").value_or("");
    component.sha256 = field_or_empty(value, "sha256");
    component.target = field_or_empty(value, "target");
    component.version = field_or_empty(value, "version");
    component.architecture = field_or_empty(value, "architecture");
    component.vendor = field_or_empty(value, "vendor");
    component.license = field_or_empty(value, "license");
    component.source = string_field(value, "source").value_or("audit");
    if (const Json* size = object_field(value, "size_bytes");
        size != nullptr && !size->is_null()) {
        component.size = nonnegative_integer(*size, "size_bytes");
        component.has_size = true;
    }
    if (const Json* mode = object_field(value, "mode");
        mode != nullptr && !mode->is_null()) {
        component.mode = parse_mode(*mode);
        component.has_mode = true;
    }
    return component;
}

BootStep parse_boot_step(const Json& value) {
    if (!value.is_object()) {
        throw Error("audit boot_chain entries must be objects");
    }
    BootStep step;
    if (const Json* stage = object_field(value, "stage");
        stage != nullptr && !stage->is_null()) {
        step.stage = static_cast<int>(nonnegative_integer(*stage, "stage"));
    } else if (const Json* order = object_field(value, "order");
               order != nullptr && !order->is_null()) {
        step.stage = static_cast<int>(nonnegative_integer(*order, "order"));
    }
    step.role = string_field(value, "role").value_or("");
    step.artifact = string_field(value, "artifact").value_or("");
    if (step.artifact.empty()) {
        step.artifact = string_field(value, "path").value_or("");
    }
    if (step.artifact.empty()) {
        step.artifact = string_field(value, "component").value_or("");
    }
    if (step.artifact.empty()) {
        throw Error("audit boot chain entry requires an artifact");
    }
    step.artifact = detail::normalize_image_path(step.artifact).path;
    step.sha256 = field_or_empty(value, "sha256");
    step.evidence = field_or_empty(value, "evidence");
    step.source = string_field(value, "source").value_or("audit");
    if (const Json* verified = object_field(value, "verified");
        verified != nullptr && !verified->is_null()) {
        if (!verified->is_bool()) {
            throw Error("boot chain 'verified' must be a boolean");
        }
        step.verified = verified->as_bool();
    }
    if (step.role.empty()) {
        step.role = "stage-" + std::to_string(step.stage);
    }
    return step;
}

RiskPermission parse_risk(const Json& value) {
    if (!value.is_object()) {
        throw Error("audit high_risk_permissions entries must be objects");
    }
    RiskPermission risk;
    risk.path = string_field(value, "path").value_or("");
    if (!risk.path.empty()) {
        risk.path = detail::normalize_image_path(risk.path).path;
    }
    risk.issue = string_field(value, "issue").value_or("");
    if (risk.issue.empty()) {
        risk.issue = string_field(value, "reason").value_or("");
    }
    if (risk.issue.empty()) {
        risk.issue = string_field(value, "permission").value_or("");
    }
    if (risk.path.empty() && risk.issue.empty()) {
        throw Error("audit risk entry requires a path or issue");
    }
    risk.severity = normalize_severity(
        string_field(value, "severity").value_or("high"));
    risk.detail = string_field(value, "detail").value_or("");
    risk.recommendation =
        string_field(value, "recommendation").value_or("");
    risk.source = string_field(value, "source").value_or("audit");
    if (const Json* mode = object_field(value, "mode");
        mode != nullptr && !mode->is_null()) {
        const std::uint32_t parsed = parse_mode(*mode);
        risk.mode = detail::mode_string(parsed);
    } else {
        risk.mode = string_field(value, "mode_string").value_or("");
    }
    if (risk.issue.empty()) {
        risk.issue = "audit-finding";
    }
    return risk;
}

std::optional<UnknownItem> parse_unknown(const Json& value, std::size_t index) {
    if (!value.is_object()) {
        throw Error("audit unresolved_unknowns entries must be objects");
    }
    const std::string status =
        lowercase(string_field(value, "status").value_or("unresolved"));
    if (status == "resolved" || status == "closed") {
        return std::nullopt;
    }
    const Json* resolved = object_field(value, "resolved");
    if (resolved != nullptr && resolved->is_bool() && resolved->as_bool()) {
        return std::nullopt;
    }
    UnknownItem unknown;
    unknown.description = string_field(value, "description").value_or("");
    if (unknown.description.empty()) {
        unknown.description = string_field(value, "detail").value_or("");
    }
    if (unknown.description.empty()) {
        unknown.description = string_field(value, "title").value_or("");
    }
    if (unknown.description.empty()) {
        unknown.description = string_field(value, "summary").value_or("");
    }
    if (unknown.description.empty()) {
        throw Error("audit unknown entry requires a description");
    }
    unknown.id = string_field(value, "id").value_or(
        "audit-unknown-" + std::to_string(index + 1));
    unknown.severity = normalize_severity(
        string_field(value, "severity").value_or("medium"));
    unknown.source = string_field(value, "source").value_or("audit");
    unknown.path = string_field(value, "path").value_or("");
    if (!unknown.path.empty()) {
        unknown.path = detail::normalize_image_path(unknown.path).path;
    }
    unknown.status = "unresolved";
    return unknown;
}

void parse_array(const Json& input, std::string_view key, std::string_view alias,
                 auto&& parser) {
    const Json* array = object_field(input, key);
    if (array == nullptr && !alias.empty()) {
        array = object_field(input, alias);
    }
    if (array == nullptr) {
        if (const Json* audit = object_field(input, "audit")) {
            array = object_field(*audit, key);
            if (array == nullptr && !alias.empty()) {
                array = object_field(*audit, alias);
            }
        }
    }
    if (array == nullptr || array->is_null()) {
        return;
    }
    if (!array->is_array()) {
        throw Error("field '" + std::string(key) + "' must be an array");
    }
    std::size_t index = 0;
    for (const Json& item : array->as_array()) {
        parser(item, index++);
    }
}

} // namespace

AuditInput parse_audit_input(const Json& input) {
    if (!input.is_object()) {
        throw Error("audit input must be a JSON object");
    }
    AuditInput result;
    result.auditor = first_string(input, "auditor");
    result.completed_at = first_string(input, "completed_at");
    result.note = first_string(input, "note");

    const Json* conclusion_value = object_field(input, "conclusion");
    if (conclusion_value == nullptr || conclusion_value->is_null()) {
        if (const Json* audit = object_field(input, "audit");
            audit != nullptr && audit->is_object()) {
            conclusion_value = object_field(*audit, "conclusion");
        }
    }
    if (conclusion_value != nullptr && conclusion_value->is_string()) {
        result.conclusion = conclusion_value->as_string();
    } else if (conclusion_value != nullptr && conclusion_value->is_object()) {
        const Json& conclusion_object = *conclusion_value;
        if (!result.conclusion) {
            result.conclusion =
                string_field(conclusion_object, "status").value_or(
                    string_field(conclusion_object, "result").value_or(""));
        }
        if (!result.rationale) {
            result.rationale = string_field(conclusion_object, "rationale");
        }
    } else if (conclusion_value != nullptr && !conclusion_value->is_null()) {
        throw Error("audit conclusion must be a string or object");
    }
    if (!result.conclusion) {
        result.conclusion = first_string(input, "result");
    }
    if (!result.rationale) {
        result.rationale = first_string(input, "rationale");
    }

    const Json* device = object_field(input, "device");
    if ((device == nullptr || device->is_null())) {
        if (const Json* audit = object_field(input, "audit");
            audit != nullptr && audit->is_object()) {
            device = object_field(*audit, "device");
        }
    }
    if (device != nullptr && !device->is_null()) {
        if (device->is_string()) {
            result.device_model = device->as_string();
        } else if (device->is_object()) {
            result.device_vendor = field_or_empty(*device, "vendor");
            result.device_model = string_field(*device, "model").value_or(
                string_field(*device, "name").value_or(""));
            result.device_build =
                string_field(*device, "build").value_or(
                    string_field(*device, "firmware_build").value_or(""));
        } else {
            throw Error("audit device must be a string or object");
        }
    }

    parse_array(input, "components", "", [&](const Json& item, std::size_t) {
        result.components.push_back(parse_component(item));
    });
    parse_array(input, "boot_chain", "", [&](const Json& item, std::size_t) {
        result.boot_chain.push_back(parse_boot_step(item));
    });
    parse_array(input, "high_risk_permissions", "permissions",
                [&](const Json& item, std::size_t) {
        result.high_risk_permissions.push_back(parse_risk(item));
    });
    parse_array(input, "unresolved_unknowns", "unknowns",
                [&](const Json& item, std::size_t index) {
        if (auto unknown = parse_unknown(item, index)) {
            result.unresolved_unknowns.push_back(std::move(*unknown));
        }
    });
    if (result.unresolved_unknowns.empty()) {
        parse_array(input, "unknown_items", "",
                    [&](const Json& item, std::size_t index) {
            if (auto unknown = parse_unknown(item, index)) {
                result.unresolved_unknowns.push_back(std::move(*unknown));
            }
        });
    }
    return result;
}

} // namespace fwaudit
