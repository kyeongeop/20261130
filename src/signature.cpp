#include "crashlab/signature.hpp"

#include <algorithm>
#include <array>
#include <cctype>
#include <cstdint>
#include <iomanip>
#include <regex>
#include <sstream>

namespace crashlab {
namespace {

std::string collapseWhitespace(std::string_view text) {
  std::string out;
  out.reserve(text.size());
  bool pendingSpace = false;
  for (const unsigned char c : text) {
    if (std::isspace(c)) {
      pendingSpace = !out.empty();
      continue;
    }
    if (pendingSpace) out.push_back(' ');
    pendingSpace = false;
    out.push_back(static_cast<char>(c));
  }
  return out;
}

std::string basename(std::string_view path) {
  const auto slash = path.find_last_of("/\\");
  return std::string(slash == std::string_view::npos ? path : path.substr(slash + 1));
}

std::string truncate(std::string text, std::size_t limit) {
  if (text.size() <= limit) return text;
  std::size_t end = limit;
  while (end > 0 && end < text.size() &&
         (static_cast<unsigned char>(text[end]) & 0xc0) == 0x80) {
    --end;
  }
  text.resize(end);
  text += "...";
  return text;
}

std::string normalizeFrameText(const std::string& raw) {
  std::string text = trim(raw);
  static const std::regex prefix(
      R"(^#?\d*\s*(?:0x[0-9a-fA-F]+\s+)?(?:in\s+)?)");
  text = std::regex_replace(text, prefix, "");
  static const std::regex offset(R"(\s*\+\s*0x[0-9a-fA-F]+)");
  text = std::regex_replace(text, offset, "");
  static const std::regex absolutePath(
      R"((?:/[\w.\-+]+)+/([\w.\-+]+\.(?:cpp|cc|cxx|c|hpp|hh|h|rs|go)))");
  text = std::regex_replace(text, absolutePath, "$1");
  return collapseWhitespace(text);
}

std::string knownError(std::string_view lowered) {
  static const std::array<std::string_view, 24> types = {
      "heap-buffer-overflow", "stack-buffer-overflow", "global-buffer-overflow",
      "heap-use-after-free", "stack-use-after-return", "stack-use-after-scope",
      "use-after-free", "double-free", "invalid-free", "alloc-dealloc-mismatch",
      "signed-integer-overflow", "unsigned-integer-overflow",
      "integer-overflow", "shift-exponent", "out-of-bounds",
      "null-pointer-dereference", "stack-overflow", "allocation-size-too-big",
      "container-overflow", "dynamic-stack-buffer-overflow", "SEGV",
      "leak", "undefined-behavior", "misaligned-address"};
  for (const auto type : types) {
    std::string needle(type);
    if (needle == "SEGV") {
      if (lowered.find("segv") != std::string::npos) return "SEGV";
    } else if (lowered.find(needle) != std::string::npos) {
      return needle;
    }
  }
  return {};
}

std::uint64_t fnv1a(std::string_view text) {
  std::uint64_t hash = 1469598103934665603ULL;
  for (const unsigned char c : text) {
    hash ^= c;
    hash *= 1099511628211ULL;
  }
  return hash;
}

}  // namespace

std::string trim(std::string_view text) {
  std::size_t begin = 0;
  std::size_t end = text.size();
  while (begin < end && std::isspace(static_cast<unsigned char>(text[begin]))) {
    ++begin;
  }
  while (end > begin && std::isspace(static_cast<unsigned char>(text[end - 1]))) {
    --end;
  }
  return std::string(text.substr(begin, end - begin));
}

std::string lowercase(std::string_view text) {
  std::string out(text);
  std::transform(out.begin(), out.end(), out.begin(), [](unsigned char c) {
    return static_cast<char>(std::tolower(c));
  });
  return out;
}

std::string normalizeErrorType(std::string_view error_type) {
  const std::string lowered = lowercase(collapseWhitespace(error_type));
  if (const std::string known = knownError(lowered); !known.empty()) return known;

  std::string fallback = lowered;
  for (const std::string_view prefix : {
           "error: addresssanitizer:", "addresssanitizer:",
           "error: undefinedbehaviorsanitizer:", "undefinedbehaviorsanitizer:",
           "error: leaksanitizer:", "leaksanitizer:", "runtime error:"}) {
    if (fallback.starts_with(prefix)) {
      fallback.erase(0, prefix.size());
      break;
    }
  }
  fallback = trim(fallback);
  if (fallback.empty()) fallback = "unknown-error";
  return truncate(collapseWhitespace(fallback), 64);
}

std::string normalizeInputSummary(std::string_view summary) {
  std::string value;
  value.reserve(std::min<std::size_t>(summary.size(), 512));
  bool lastSpace = false;
  for (const unsigned char c : summary) {
    if (value.size() >= 240) break;
    if (c == ' ' || c < 0x20 || c == 0x7f) {
      if (!value.empty() && !lastSpace) value.push_back(' ');
      lastSpace = true;
    } else {
      value.push_back(static_cast<char>(c));
      lastSpace = false;
    }
  }
  value = trim(value);
  if (value.empty()) value = "empty-input";
  return truncate(value, 200);
}

std::string summarizeInput(std::string_view input) {
  std::string preview;
  preview.reserve(std::min<std::size_t>(input.size(), 160));
  bool lastSpace = false;
  for (const unsigned char c : input) {
    if (preview.size() >= 140) break;
    if (c == '\n' || c == '\r' || c == '\t') {
      if (!preview.empty() && !lastSpace) preview.push_back(' ');
      lastSpace = true;
    } else if (c >= 0x20 && c != 0x7f) {
      preview.push_back(static_cast<char>(c));
      lastSpace = false;
    } else {
      if (!preview.empty() && !lastSpace) preview.push_back(' ');
      lastSpace = true;
    }
  }
  preview = trim(preview);
  if (preview.empty()) preview = "<binary input>";
  return truncate(preview, 128) + " [" + std::to_string(input.size()) + "B]";
}

StackFrame canonicalizeFrame(std::string_view frame) {
  StackFrame result;
  result.display = collapseWhitespace(trim(frame));
  result.normalized = normalizeFrameText(result.display);

  static const std::regex asanFrame(
      R"(^\s*#?\d*\s+0x[0-9a-fA-F]+\s+in\s+(.+?)\s+((?:/|[A-Za-z]:[\\/])[^ :]+):(\d+)(?::\d+)?\s*$)");
  static const std::regex atFrame(
      R"(^(.*?)\s+(?:at|@)\s+(.+?):(\d+)(?::\d+)?\s*$)");
  static const std::regex compactFrame(
      R"(^(.*?)\s+([\w.\-+]+\.(?:cpp|cc|cxx|c|hpp|hh|h)):(\d+)(?::\d+)?\s*$)");

  std::smatch match;
  const bool matched =
      std::regex_match(result.display, match, asanFrame) ||
      std::regex_match(result.display, match, atFrame) ||
      std::regex_match(result.display, match, compactFrame);
  if (matched) {
    std::string function = trim(match[1].str());
    const auto args = function.find('(');
    if (args != std::string::npos) function.resize(args);
    result.function = trim(function);
    result.file = basename(trim(match[2].str()));
    try {
      result.line = std::stoi(match[3].str());
    } catch (...) {
      result.line = 0;
    }
    if (!result.function.empty()) {
      result.normalized = lowercase(result.function) + "@" +
                          lowercase(result.file) + ":" +
                          std::to_string(result.line);
    }
  }
  return result;
}

std::string frameFingerprint(const std::vector<StackFrame>& frames,
                             std::size_t limit) {
  std::string out;
  const std::size_t count = std::min(frames.size(), limit);
  for (std::size_t i = 0; i < count; ++i) {
    if (i) out.push_back('|');
    out += frames[i].normalized;
  }
  return out;
}

std::string computeSignature(std::string_view error_type,
                             const std::vector<StackFrame>& frames,
                             std::string_view input_summary) {
  const std::string canonical = "crashlab-v1\n" +
                                normalizeErrorType(error_type) + "\n" +
                                frameFingerprint(frames, 6) + "\n" +
                                lowercase(normalizeInputSummary(input_summary));
  std::ostringstream out;
  out << std::hex << std::setw(16) << std::setfill('0') << fnv1a(canonical);
  return out.str();
}

std::string shortSignature(std::string_view signature) {
  if (signature.size() <= 12) return std::string(signature);
  return std::string(signature.substr(0, 4)) + "-" +
         std::string(signature.substr(4, 4)) + "-" +
         std::string(signature.substr(8, 4));
}

std::string formatTimestamp(std::string_view timestamp) {
  return trim(timestamp);
}

}  // namespace crashlab
