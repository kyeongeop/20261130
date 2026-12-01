#pragma once

#include <cstdint>
#include <filesystem>
#include <string>
#include <vector>

namespace fwaudit {

struct Component {
    std::string name;
    std::string path;
    std::string type = "file";
    std::string sha256;
    std::string target;
    std::string version;
    std::string architecture;
    std::string vendor;
    std::string license;
    std::string source;
    std::uint64_t size = 0;
    std::uint32_t mode = 0;
    bool has_size = false;
    bool has_mode = false;
};

struct BootStep {
    int stage = 0;
    std::string role;
    std::string artifact;
    std::string sha256;
    std::string evidence;
    std::string source;
    bool verified = false;
};

struct RiskPermission {
    std::string path;
    std::string mode;
    std::string issue;
    std::string severity = "high";
    std::string detail;
    std::string recommendation;
    std::string source;
};

struct UnknownItem {
    std::string id;
    std::string severity = "medium";
    std::string description;
    std::string source;
    std::string path;
    std::string status = "unresolved";
};

struct ImageScan {
    std::string source;
    std::string kind;
    std::string format;
    std::string sha256;
    std::string digest_method = "sha256";
    std::uint64_t size = 0;
    bool readable = true;
    std::vector<Component> components;
    std::vector<BootStep> boot_chain;
    std::vector<RiskPermission> high_risk_permissions;
    std::vector<UnknownItem> unresolved_unknowns;
};

ImageScan scan_image(const std::filesystem::path& image);

std::string display_path(const std::filesystem::path& path);

} // namespace fwaudit
