// bootchain - firmware boot-chain visualizer.
//
// Builds the startup chain of a firmware image from init, rc scripts and
// custom configuration, showing execution order, guard conditions and the
// final service programs. Nodes whose configuration is commented out or
// whose conditions are not satisfied are listed separately.
//
// Usage:
//   bootchain <rootfs-dir|image-archive> [--format text|dot|json]
//             [--runlevel N]
#include "analyze.hpp"
#include "model.hpp"
#include "render.hpp"
#include "rootfs.hpp"

#include <cstring>
#include <iostream>
#include <string>

namespace {

void usage(const char* argv0) {
  std::cerr << "usage: " << argv0
            << " <rootfs-dir|image> [--format text|dot|json]"
               " [--runlevel N]\n";
}

} // namespace

int main(int argc, char** argv) {
  std::string source;
  bootchain::Format fmt = bootchain::Format::Text;
  int runlevel = 3;

  for (int i = 1; i < argc; ++i) {
    std::string a = argv[i];
    if (a == "--format" && i + 1 < argc) {
      std::string f = argv[++i];
      if (f == "text") fmt = bootchain::Format::Text;
      else if (f == "dot") fmt = bootchain::Format::Dot;
      else if (f == "json") fmt = bootchain::Format::Json;
      else {
        std::cerr << "unknown format: " << f << "\n";
        return 2;
      }
    } else if (a == "--runlevel" && i + 1 < argc) {
      runlevel = std::stoi(argv[++i]);
    } else if (a == "--help" || a == "-h") {
      usage(argv[0]);
      return 0;
    } else if (!a.empty() && a[0] == '-') {
      std::cerr << "unknown option: " << a << "\n";
      usage(argv[0]);
      return 2;
    } else if (source.empty()) {
      source = a;
    } else {
      std::cerr << "unexpected argument: " << a << "\n";
      usage(argv[0]);
      return 2;
    }
  }
  if (source.empty()) {
    usage(argv[0]);
    return 2;
  }

  std::string err;
  auto fs = bootchain::Rootfs::open(source, err);
  if (!fs) {
    std::cerr << "bootchain: " << err << "\n";
    return 1;
  }

  bootchain::Chain chain;
  bootchain::ScanContext ctx{*fs, chain};

  // 1. Custom configuration feeds the variable table used to evaluate
  //    conditions in rc scripts and service enable-knobs.
  bootchain::parse_config_files(ctx);

  // 2. /etc/inittab defines the top-level boot order.
  std::vector<std::string> rc_scripts;
  bootchain::parse_inittab(*fs, chain, rc_scripts);

  // 3. Follow each rc script referenced by inittab, in order.
  for (const auto& script : rc_scripts) bootchain::scan_rc_script(ctx, script);

  // 4. Runlevel link directories not reached through rc scripts.
  bootchain::scan_runlevel_dirs(ctx, runlevel);

  bootchain::render(chain, fmt, std::cout);
  return 0;
}
