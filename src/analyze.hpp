#pragma once
// Parsers that turn image configuration into boot-chain nodes.
#include "model.hpp"
#include "rootfs.hpp"

#include <set>

namespace bootchain {

// Shared state threaded through all parsers.
struct ScanContext {
  const Rootfs& fs;
  Chain& chain;
  VarTable vars;                       // config + rc assignments
  int order = 0;                       // boot-order counter
  std::set<std::string> scanned_dirs;  // link dirs already expanded
  std::set<std::string> scanned_scripts; // rc recursion guard

  ScanContext(const Rootfs& f, Chain& c) : fs(f), chain(c) {}
};

// Parse /etc/inittab. Active entries are appended to chain.active in boot
// order (sysinit -> boot/wait -> once -> respawn/askfirst); commented-out
// entries go to chain.excluded. Absolute script paths referenced by active
// entries are appended to rc_scripts for follow-up scanning.
void parse_inittab(const Rootfs& fs, Chain& chain,
                   std::vector<std::string>& rc_scripts);

// Parse custom key=value configuration from well-known locations
// (/etc/bootchain.conf, /etc/bootchain.d/*.conf, /etc/default/*,
// /etc/sysconfig/*). Active settings extend vars and become Config nodes;
// commented-out settings become excluded Config nodes.
void parse_config_files(ScanContext& ctx);

// Statically scan an rc script: assignments extend vars, invocations become
// nodes (services get their final daemon program resolved), commented-out
// invocations and commands under unsatisfied guards go to chain.excluded.
void scan_rc_script(ScanContext& ctx, const std::string& path);

// Scan SysV runlevel directories (/etc/rc<N>.d, /etc/rc.d/rc<N>.d,
// /etc/init.d/rc<N>.d) for S##/K## links in numeric order.
void scan_runlevel_dirs(ScanContext& ctx, int runlevel);

} // namespace bootchain
