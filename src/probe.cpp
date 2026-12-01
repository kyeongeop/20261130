#include "probe.h"

#include <array>
#include <cstring>
#include <fstream>

#include "sha256.h"

namespace fwctl {

namespace {

struct MagicSignature {
  const char* name;
  std::vector<std::uint8_t> bytes;
};

std::vector<MagicSignature> known_signatures() {
  auto bytes = [](std::initializer_list<unsigned char> values) {
    return std::vector<std::uint8_t>(values.begin(), values.end());
  };
  return {
      {"zip (e.g. jar/apk/zipx)", bytes({'P', 'K', 0x03, 0x04})},
      {"zip empty archive", bytes({'P', 'K', 0x05, 0x06})},
      {"zip spanned archive", bytes({'P', 'K', 0x07, 0x08})},
      {"gzip", bytes({0x1F, 0x8B})},
      {"xz", bytes({0xFD, '7', 'z', 'X', 'Z', 0x00})},
      {"zstd", bytes({0x28, 0xB5, 0x2F, 0xFD})},
      {"bzip2", bytes({'B', 'Z', 'h'})},
      {"lzip", bytes({'L', 'Z', 'I', 'P'})},
      {"lz4 frame", bytes({0x04, 0x22, 0x4D, 0x18})},
      {"lzw compress", bytes({0x1F, 0x9D})},
      {"7z", bytes({'7', 'z', 0xBC, 0xAF, 0x27, 0x1C})},
      {"rar v4", bytes({'R', 'a', 'r', '!', 0x1A, 0x07, 0x00})},
      {"rar v5", bytes({'R', 'a', 'r', '!', 0x1A, 0x07, 0x01, 0x00})},
      {"ar", bytes({'!', '<', 'a', 'r', 'c', 'h', '>'})},
      {"cpio newc", bytes({'0', '7', '0', '7', '0', '1'})},
      {"cpio crc", bytes({'0', '7', '0', '7', '0', '2'})},
      {"tar ustar (posix)",
       bytes({'u', 's', 't', 'a', 'r', 0x00, '0', '0'})},
      {"tar ustar (gnu)",
       bytes({'u', 's', 't', 'a', 'r', ' ', ' ', 0x00})},
      {"elf", bytes({0x7F, 'E', 'L', 'F'})},
      {"java class",
       bytes({0xCA, 0xFE, 0xBA, 0xBE})},
      {"mach-o 32be", bytes({0xFE, 0xED, 0xFA, 0xCE})},
      {"mach-o 64be", bytes({0xFE, 0xED, 0xFA, 0xCF})},
      {"mach-o 32le", bytes({0xCE, 0xFA, 0xED, 0xFE})},
      {"mach-o 64le", bytes({0xCF, 0xFA, 0xED, 0xFE})},
      {"u-boot legacy image",
       bytes({0x27, 0x05, 0x19, 0x56})},
      {"fit/flattened device tree",
       bytes({0xD0, 0x0D, 0xFE, 0xED})},
      {"ext filesystem", bytes({0x53, 0xEF})},
      {"squashfs", bytes({'h', 's', 'q', 's'})},
      {"squashfs (big endian)", bytes({'s', 'q', 's', 'h'})},
      {"pdf", bytes({'%', 'P', 'D', 'F'})},
      {"microsoft cabinet",
       bytes({'M', 'S', 'C', 'F', 0x00, 0x00, 0x00, 0x00})},
      {"iso9660", bytes({'C', 'D', '0', '0', '1'})},
      {"windows pe", bytes({'M', 'Z'})},
  };
}

// Rolling-window membership test: reports every absolute offset where a
// known signature starts, capped at kMaxSignatureHits.
void scan_signatures(const std::vector<std::uint8_t>& window,
                     std::uintmax_t window_base,
                     const std::vector<MagicSignature>& table,
                     std::vector<SignatureHit>& hits) {
  for (const auto& magic : table) {
    if (magic.bytes.size() > window.size()) {
      continue;
    }
    for (std::size_t start = 0;
         start + magic.bytes.size() <= window.size(); ++start) {
      if (std::memcmp(window.data() + start, magic.bytes.data(),
                      magic.bytes.size()) == 0) {
        hits.push_back({window_base + start, magic.name});
        if (hits.size() >= kMaxSignatureHits) {
          return;
        }
      }
    }
  }
}

}  // namespace

ProbeReport probe_file(const std::string& path, std::uintmax_t segment_size) {
  ProbeReport report;
  report.path = path;
  if (segment_size == 0) {
    segment_size = kDefaultSegmentSize;
  }
  report.segment_size = segment_size;

  std::error_code ec;
  const auto status = fs::file_size(path, ec);
  if (ec) {
    report.error = "cannot stat file: " + ec.message();
    return report;
  }
  report.size = status;

  std::ifstream in(path, std::ios::binary);
  if (!in) {
    report.error = "cannot open file";
    return report;
  }
  report.readable = true;

  Sha256 whole_hash;
  Sha256 segment_hash;
  std::uintmax_t segment_index = 0;
  std::uintmax_t segment_offset = 0;
  std::uintmax_t segment_filled = 0;

  constexpr std::size_t kChunkSize = 1 << 16;
  std::array<char, kChunkSize> chunk{};

  const auto table = known_signatures();
  // Keep the previous chunk so signatures spanning chunk boundaries are
  // still detected.
  std::vector<std::uint8_t> previous;
  std::uintmax_t stream_offset = 0;

  while (in) {
    in.read(chunk.data(), chunk.size());
    const std::streamsize got = in.gcount();
    if (got <= 0) {
      break;
    }
    const auto* data = reinterpret_cast<const std::uint8_t*>(chunk.data());
    whole_hash.update(data, static_cast<std::size_t>(got));

    std::size_t consumed = 0;
    while (consumed < static_cast<std::size_t>(got)) {
      const std::uintmax_t remaining_segment =
          segment_size - segment_filled;
      const std::size_t take = static_cast<std::size_t>(std::min<std::uintmax_t>(
          remaining_segment,
          static_cast<std::uintmax_t>(got - consumed)));
      segment_hash.update(data + consumed, take);
      consumed += take;
      segment_filled += take;
      if (segment_filled == segment_size) {
        const auto digest = segment_hash.finish();
        report.segments.push_back(
            {segment_index, segment_offset, segment_filled,
             to_hex(digest.data(), digest.size())});
        ++segment_index;
        segment_offset += segment_filled;
        segment_filled = 0;
      }
    }

    std::vector<std::uint8_t> window;
    window.reserve(previous.size() + static_cast<std::size_t>(got));
    window.insert(window.end(), previous.begin(), previous.end());
    window.insert(window.end(), data, data + got);
    const std::uintmax_t window_base =
        stream_offset - previous.size();
    scan_signatures(window, window_base, table, report.signatures);
    if (report.signatures.size() >= kMaxSignatureHits) {
      report.signatures.resize(kMaxSignatureHits);
    }
    const std::size_t keep =
        std::min(previous.max_size(), static_cast<std::size_t>(64));
    previous.assign(data + (got - std::min<std::streamsize>(got, keep)),
                    data + got);
    stream_offset += static_cast<std::uintmax_t>(got);
  }

  if (in.bad()) {
    report.error = "read error while hashing";
    return report;
  }

  if (segment_filled > 0 || report.segments.empty()) {
    const auto digest = segment_hash.finish();
    report.segments.push_back(
        {segment_index, segment_offset, segment_filled,
         to_hex(digest.data(), digest.size())});
  }
  const auto digest = whole_hash.finish();
  report.sha256 = to_hex(digest.data(), digest.size());
  return report;
}

}  // namespace fwctl
