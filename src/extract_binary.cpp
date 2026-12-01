#include "extract_binary.hpp"

#include "version.hpp"

#include <algorithm>
#include <regex>

namespace fw {

namespace {

// Version banners that unambiguously identify a component and its
// version. Each regex must capture exactly one group: the version.
const struct {
  const char* component;
  std::regex pattern;
} kBanners[] = {
    {"busybox", std::regex(R"(BusyBox v([0-9]+\.[0-9]+(\.[0-9]+)?))")},
    {"openssl", std::regex(R"(OpenSSL ([0-9]+\.[0-9]+\.[0-9]+[a-z]?))")},
    {"linux-kernel", std::regex(R"(Linux version ([0-9]+\.[0-9]+\.[0-9]+([.-][0-9A-Za-z]+)*))")},
    {"dropbear", std::regex(R"(dropbear_([0-9]+\.[0-9]+))")},
    {"u-boot", std::regex(R"(U-Boot ([0-9]{4}\.[0-9]{2}))")},
    {"openssh", std::regex(R"(OpenSSH_([0-9]+\.[0-9]+))")},
    {"dnsmasq", std::regex(R"(dnsmasq version ([0-9]+\.[0-9]+))")},
    {"wpa-supplicant", std::regex(R"(wpa_supplicant v([0-9]+\.[0-9]+))")},
    {"curl", std::regex(R"(curl/([0-9]+\.[0-9]+\.[0-9]+))")},
    {"openvpn", std::regex(R"(OpenVPN ([0-9]+\.[0-9]+\.[0-9]+))")},
};

// Executable basenames that identify a component even when no version
// banner is present; such entries get an empty version on purpose.
const char* kKnownExecutables[] = {
    "busybox", "dropbear", "dropbearkey", "dnsmasq", "udhcpc", "udhcpd",
    "hostapd", "wpa_supplicant", "pppd", "openvpn", "ntpd", "chronyd",
    "lighttpd", "nginx", "uhttpd", "telnetd", "vsftpd",
};

const std::regex kSoname(R"(^(lib[A-Za-z0-9_.+-]+)\.so\.([0-9]+\.[0-9]+(\.[0-9]+)*)$)");

std::string basename_of(const std::string& path) {
  return path.substr(path.find_last_of('/') + 1);
}

bool in_bin_dir(const std::string& path) {
  auto dir = path.substr(0, path.find_last_of('/'));
  auto base = basename_of(dir);
  return base == "bin" || base == "sbin";
}

bool in_lib_dir(const std::string& path) {
  return path.find("/lib/") != std::string::npos || path.starts_with("lib/");
}

bool looks_binary(const VirtualFile& vf) {
  // ELF magic, kernel/compressed images, or anything with NUL bytes.
  if (vf.data.size() >= 4 && vf.data[0] == 0x7f && vf.data[1] == 'E' &&
      vf.data[2] == 'L' && vf.data[3] == 'F')
    return true;
  return std::find(vf.data.begin(), vf.data.end(), 0) != vf.data.end();
}

} // namespace

void extract_binary(const FirmwareImage& image, Inventory& out) {
  for (const auto& vf : image.files()) {
    const std::string base = basename_of(vf.path);

    // SONAME evidence: libfoo.so.1.2.3 -> libfoo 1.2.3 (needs at least
    // two numeric parts; a bare ABI number is not a package version).
    if (in_lib_dir(vf.path)) {
      std::smatch m;
      if (std::regex_match(base, m, kSoname)) {
        Component c;
        c.name = m[1].str();
        c.version = m[2].str();
        c.source = Source::FileName;
        c.evidence = vf.path;
        out.add(std::move(c));
      }
    }

    // Known executables without further evidence: version stays empty.
    if (in_bin_dir(vf.path)) {
      for (const char* known : kKnownExecutables) {
        if (base == known) {
          Component c;
          c.name = known;
          c.source = Source::FileName;
          c.evidence = vf.path;
          out.add(std::move(c));
          break;
        }
      }
    }

    // Banner evidence from file content.
    if (!looks_binary(vf)) continue;
    std::string text(vf.data.begin(), vf.data.end());
    for (const auto& banner : kBanners) {
      std::smatch m;
      if (std::regex_search(text, m, banner.pattern)) {
        std::string version = m[1].str();
        if (!Version::parseable(version)) continue;
        Component c;
        c.name = banner.component;
        c.version = version;
        c.source = Source::BinarySignature;
        c.evidence = vf.path;
        out.add(std::move(c));
      }
    }
  }
}

} // namespace fw
