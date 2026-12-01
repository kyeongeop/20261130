#include "image_internal.hpp"

#include "fwaudit/error.hpp"

#include <algorithm>
#include <map>
#include <sstream>
#include <string_view>

namespace fwaudit::detail {
namespace {

std::string trim(std::string_view text) {
    std::size_t begin = 0;
    while (begin < text.size() &&
           (text[begin] == ' ' || text[begin] == '\t' || text[begin] == '\r')) {
        ++begin;
    }
    std::size_t end = text.size();
    while (end > begin &&
           (text[end - 1] == ' ' || text[end - 1] == '\t' ||
            text[end - 1] == '\r')) {
        --end;
    }
    return std::string(text.substr(begin, end - begin));
}

std::vector<std::pair<std::string, std::string>>
parse_fields(std::string_view contents, bool stop_at_blank) {
    std::vector<std::pair<std::string, std::string>> fields;
    std::string current_key;
    std::string current_value;
    std::istringstream input{std::string(contents)};
    std::string line;
    auto commit = [&]() {
        if (!current_key.empty()) {
            fields.emplace_back(current_key, current_value);
        }
        current_key.clear();
        current_value.clear();
    };
    while (std::getline(input, line)) {
        if (!line.empty() && line.back() == '\r') {
            line.pop_back();
        }
        if (line.empty()) {
            if (stop_at_blank) {
                break;
            }
            continue;
        }
        if (line.front() == ' ' || line.front() == '\t') {
            if (!current_value.empty()) {
                current_value.push_back('\n');
            }
            current_value += trim(line);
            continue;
        }
        const std::size_t colon = line.find(':');
        if (colon == std::string::npos) {
            continue;
        }
        commit();
        current_key = trim(line.substr(0, colon));
        current_value = trim(line.substr(colon + 1));
    }
    commit();
    return fields;
}

const std::string* find_field(
    const std::vector<std::pair<std::string, std::string>>& fields,
    std::string_view key) {
    for (const auto& [name, value] : fields) {
        if (name == key) {
            return &value;
        }
    }
    return nullptr;
}

void parse_package_status(const std::string& manifest_path,
                          std::string_view contents,
                          std::vector<Component>& components) {
    std::size_t start = 0;
    while (start < contents.size()) {
        const std::size_t end = contents.find("\n\n", start);
        const std::string_view paragraph = contents.substr(
            start, end == std::string_view::npos ? contents.size() - start
                                                 : end - start);
        if (!paragraph.empty()) {
            const auto fields = parse_fields(paragraph, true);
            const std::string* package = find_field(fields, "Package");
            const std::string* version = find_field(fields, "Version");
            if (package != nullptr && version != nullptr) {
                Component component;
                component.name = *package;
                component.path = "/software/" + *package;
                component.type = "package";
                component.version = *version;
                if (const std::string* architecture =
                        find_field(fields, "Architecture")) {
                    component.architecture = *architecture;
                }
                if (const std::string* vendor =
                        find_field(fields, "Maintainer")) {
                    component.vendor = *vendor;
                }
                if (const std::string* license = find_field(fields, "License")) {
                    component.license = *license;
                }
                component.source = "image-scan:" + manifest_path;
                components.push_back(std::move(component));
            }
        }
        if (end == std::string_view::npos) {
            break;
        }
        start = end + 2;
    }
}

void parse_os_release(const std::string& manifest_path,
                      std::string_view contents,
                      std::vector<Component>& components) {
    std::vector<std::pair<std::string, std::string>> fields;
    std::istringstream input{std::string(contents)};
    std::string line;
    while (std::getline(input, line)) {
        if (!line.empty() && line.back() == '\r') {
            line.pop_back();
        }
        const std::size_t equals = line.find('=');
        if (equals == std::string::npos) {
            continue;
        }
        std::string key = trim(std::string_view(line).substr(0, equals));
        std::string value = trim(std::string_view(line).substr(equals + 1));
        if (value.size() >= 2 &&
            ((value.front() == '"' && value.back() == '"') ||
             (value.front() == '\'' && value.back() == '\''))) {
            value = value.substr(1, value.size() - 2);
        }
        fields.emplace_back(std::move(key), std::move(value));
    }
    const std::string* id = find_field(fields, "ID");
    const std::string* version = find_field(fields, "VERSION_ID");
    const std::string* pretty = find_field(fields, "PRETTY_NAME");
    if (id == nullptr && version == nullptr) {
        return;
    }
    Component component;
    component.name = id != nullptr ? *id : "os";
    component.path = "/software/os";
    component.type = "os";
    component.version = version != nullptr ? *version : "";
    component.vendor = pretty != nullptr ? *pretty : "";
    component.source = "image-scan:" + manifest_path;
    const bool already_present =
        std::any_of(components.begin(), components.end(),
                    [](const Component& existing) {
                        return existing.type == "os" &&
                               existing.path == "/software/os";
                    });
    if (already_present) {
        return;
    }
    components.push_back(std::move(component));
}

void add_boot_step(std::vector<BootStep>& chain, int stage, std::string role,
                   const Component& component, std::string evidence) {
    chain.push_back(BootStep{stage, std::move(role), component.path,
                             component.sha256, std::move(evidence), "image-scan",
                             false});
}

} // namespace

void parse_software_inventory(const std::string& path, std::string_view contents,
                              std::vector<Component>& components) {
    if (path == "/etc/os-release" || path == "/usr/lib/os-release") {
        parse_os_release(path, contents, components);
    } else {
        parse_package_status(path, contents, components);
    }
}

void add_auto_boot_chain(std::vector<Component>& components,
                         std::vector<BootStep>& boot_chain) {
    for (const Component& component : components) {
        if (component.type != "file" && component.type != "symlink") {
            continue;
        }
        const std::string lowered = lower_ascii(component.path);
        const std::string base = lower_ascii(component.name);
        const bool bootloader =
            lowered == "/boot/extlinux/extlinux.conf" ||
            lowered == "/boot/grub/grub.cfg" ||
            lowered == "/etc/extlinux.conf" ||
            lowered == "/boot/uenv.txt" ||
            lowered == "/boot/uboot.env" ||
            lowered == "/u-boot.img" ||
            lowered == "/u-boot.bin" ||
            lowered == "/boot/boot.scr" ||
            base.find("u-boot") != std::string::npos ||
            base.find("uboot") != std::string::npos ||
            base.find("grub") != std::string::npos;
        const bool kernel =
            starts_with(base, "vmlinuz") || starts_with(base, "bzimage") ||
            starts_with(base, "zimage") || starts_with(base, "uimage") ||
            base == "kernel" || base == "fit.itb" || base == "fitimage" ||
            ((base == "image" || starts_with(base, "image.")) &&
             (lowered == "/image" || starts_with(lowered, "/boot/")));
        const bool initramfs =
            starts_with(base, "initrd") || starts_with(base, "initramfs") ||
            starts_with(base, "uinitrd");
        const bool init =
            lowered == "/sbin/init" || lowered == "/init" ||
            lowered == "/usr/lib/systemd/systemd" ||
            lowered == "/etc/inittab" || lowered == "/etc/init.d/rcs";

        if (bootloader) {
            add_boot_step(boot_chain, 10, "bootloader", component,
                          "bootloader artifact or configuration path");
        }
        if (kernel) {
            add_boot_step(boot_chain, 20, "kernel", component,
                          "kernel image naming pattern");
        }
        if (initramfs) {
            add_boot_step(boot_chain, 30, "initramfs", component,
                          "initramfs image naming pattern");
        }
        if (lowered == "/etc/os-release" || lowered == "/usr/lib/os-release") {
            add_boot_step(boot_chain, 40, "rootfs", component,
                          "operating-system release metadata");
        }
        if (init) {
            add_boot_step(boot_chain, 50, "init", component,
                          "init or service-manager entry point");
        }
    }
}

void sort_and_deduplicate(ImageScan& scan) {
    auto severity_rank = [](const std::string& severity) {
        if (severity == "critical") return 0;
        if (severity == "high") return 1;
        if (severity == "medium") return 2;
        if (severity == "low") return 3;
        return 4;
    };

    std::sort(scan.components.begin(), scan.components.end(),
              [](const Component& left, const Component& right) {
                  if (left.path != right.path) return left.path < right.path;
                  if (left.type != right.type) return left.type < right.type;
                  if (left.name != right.name) return left.name < right.name;
                  return left.version < right.version;
              });
    scan.components.erase(
        std::unique(scan.components.begin(), scan.components.end(),
                    [](const Component& left, const Component& right) {
                        return left.path == right.path && left.type == right.type &&
                               left.name == right.name &&
                               left.version == right.version &&
                               left.sha256 == right.sha256;
                    }),
        scan.components.end());

    std::sort(scan.boot_chain.begin(), scan.boot_chain.end(),
              [](const BootStep& left, const BootStep& right) {
                  if (left.stage != right.stage) return left.stage < right.stage;
                  if (left.role != right.role) return left.role < right.role;
                  return left.artifact < right.artifact;
              });
    scan.boot_chain.erase(
        std::unique(scan.boot_chain.begin(), scan.boot_chain.end(),
                    [](const BootStep& left, const BootStep& right) {
                        return left.stage == right.stage && left.role == right.role &&
                               left.artifact == right.artifact;
                    }),
        scan.boot_chain.end());

    std::sort(scan.high_risk_permissions.begin(),
              scan.high_risk_permissions.end(),
              [&](const RiskPermission& left, const RiskPermission& right) {
                  const int left_rank = severity_rank(left.severity);
                  const int right_rank = severity_rank(right.severity);
                  if (left_rank != right_rank) return left_rank < right_rank;
                  if (left.path != right.path) return left.path < right.path;
                  return left.issue < right.issue;
              });
    scan.high_risk_permissions.erase(
        std::unique(scan.high_risk_permissions.begin(),
                    scan.high_risk_permissions.end(),
                    [](const RiskPermission& left, const RiskPermission& right) {
                        return left.path == right.path && left.issue == right.issue;
                    }),
        scan.high_risk_permissions.end());

    std::sort(scan.unresolved_unknowns.begin(), scan.unresolved_unknowns.end(),
              [&](const UnknownItem& left, const UnknownItem& right) {
                  const int left_rank = severity_rank(left.severity);
                  const int right_rank = severity_rank(right.severity);
                  if (left_rank != right_rank) return left_rank < right_rank;
                  if (left.id != right.id) return left.id < right.id;
                  return left.path < right.path;
              });
    scan.unresolved_unknowns.erase(
        std::unique(scan.unresolved_unknowns.begin(),
                    scan.unresolved_unknowns.end(),
                    [](const UnknownItem& left, const UnknownItem& right) {
                        return left.id == right.id && left.path == right.path &&
                               left.description == right.description;
                    }),
        scan.unresolved_unknowns.end());
}

} // namespace fwaudit::detail
