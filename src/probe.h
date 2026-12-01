#pragma once

#include <cstdint>
#include <string>
#include <vector>

#include "common.h"

namespace fwctl {

inline constexpr std::uintmax_t kDefaultSegmentSize = 1024ULL * 1024ULL;  // 1 MiB
inline constexpr std::size_t kMaxSignatureHits = 64;

struct SegmentInfo {
  std::uintmax_t index = 0;
  std::uintmax_t offset = 0;
  std::uintmax_t length = 0;
  std::string sha256;
};

struct SignatureHit {
  std::uintmax_t offset = 0;
  std::string signature;  // Human-readable magic name.
};

struct ProbeReport {
  std::string path;
  std::uintmax_t size = 0;
  std::string sha256;
  std::uintmax_t segment_size = kDefaultSegmentSize;
  std::vector<SegmentInfo> segments;
  std::vector<SignatureHit> signatures;

  bool readable = false;
  std::string error;
};

// Streams the file once to compute the full hash, per-segment hashes and
// every known magic-byte signature. Nothing about the file is modified.
ProbeReport probe_file(const std::string& path,
                       std::uintmax_t segment_size = kDefaultSegmentSize);

}  // namespace fwctl
