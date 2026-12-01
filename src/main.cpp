#include "compare.hpp"
#include "extract_binary.hpp"
#include "extract_manifest.hpp"
#include "extract_packages.hpp"
#include "firmware.hpp"

#include <cstdint>
#include <fstream>
#include <iostream>
#include <string>

namespace {

void usage(const char* argv0) {
  std::cerr <<
      "Usage: " << argv0 << " <firmware> --baseline <baseline.json> [options]\n"
      "\n"
      "  <firmware>            rootfs directory or firmware archive\n"
      "                        (tar/tar.gz/cpio/zip/... via libarchive)\n"
      "  --baseline <file>     JSON baseline: {\"components\":[{\"name\",\"version\"}]}\n"
      "  --json <file>         also write the report as JSON\n"
      "  --max-file-size <n>   skip files larger than n bytes (default 64MiB,\n"
      "                        0 = unlimited)\n"
      "  -h, --help            show this help\n"
      "\n"
      "Exit status: 0 ok, 1 error, 2 downgraded/missing/unknown findings.\n";
}

} // namespace

int main(int argc, char** argv) {
  std::string firmware_path, baseline_path, json_path;
  std::uintmax_t max_file_bytes = 64ull << 20;

  for (int i = 1; i < argc; ++i) {
    std::string arg = argv[i];
    auto need_value = [&](const char* name) -> std::string {
      if (i + 1 >= argc) {
        std::cerr << "missing value for " << name << "\n";
        std::exit(1);
      }
      return argv[++i];
    };
    if (arg == "--baseline") baseline_path = need_value("--baseline");
    else if (arg == "--json") json_path = need_value("--json");
    else if (arg == "--max-file-size")
      max_file_bytes = std::stoull(need_value("--max-file-size"));
    else if (arg == "-h" || arg == "--help") { usage(argv[0]); return 0; }
    else if (!arg.empty() && arg[0] == '-') {
      std::cerr << "unknown option: " << arg << "\n";
      usage(argv[0]);
      return 1;
    } else if (firmware_path.empty()) {
      firmware_path = arg;
    } else {
      std::cerr << "unexpected argument: " << arg << "\n";
      usage(argv[0]);
      return 1;
    }
  }

  if (firmware_path.empty() || baseline_path.empty()) {
    usage(argv[0]);
    return 1;
  }

  try {
    fw::FirmwareImage image = fw::load_firmware(firmware_path, max_file_bytes);

    fw::Inventory inventory;
    fw::extract_binary(image, inventory);      // lowest trust first
    fw::extract_packages(image, inventory);
    fw::extract_manifests(image, inventory);   // highest trust last

    std::vector<fw::Component> baseline = fw::load_baseline(baseline_path);
    fw::Report report = fw::compare(inventory, baseline);

    std::cout << report.to_text();
    if (!json_path.empty()) {
      std::ofstream out(json_path);
      if (!out) {
        std::cerr << "cannot write JSON report: " << json_path << "\n";
        return 1;
      }
      out << report.to_json().dump();
    }

    bool attention = !report.with_status(fw::Status::Downgraded).empty() ||
                     !report.with_status(fw::Status::Missing).empty() ||
                     !report.with_status(fw::Status::Unknown).empty();
    return attention ? 2 : 0;
  } catch (const std::exception& e) {
    std::cerr << "error: " << e.what() << "\n";
    return 1;
  }
}
