#include "fuzzlab/base64.hpp"

#include <cstdint>
#include <array>

namespace fuzzlab::base64 {
namespace {

constexpr std::string_view kAlphabet =
    "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";

std::int32_t valueOf(char ch) {
  if (ch >= 'A' && ch <= 'Z') return ch - 'A';
  if (ch >= 'a' && ch <= 'z') return ch - 'a' + 26;
  if (ch >= '0' && ch <= '9') return ch - '0' + 52;
  if (ch == '+') return 62;
  if (ch == '/') return 63;
  return -1;
}

}  // namespace

std::string encode(std::string_view data) {
  std::string out;
  out.reserve(((data.size() + 2) / 3) * 4);

  std::size_t i = 0;
  for (; i + 3 <= data.size(); i += 3) {
    const auto b0 = static_cast<unsigned char>(data[i]);
    const auto b1 = static_cast<unsigned char>(data[i + 1]);
    const auto b2 = static_cast<unsigned char>(data[i + 2]);
    out.push_back(kAlphabet[b0 >> 2]);
    out.push_back(kAlphabet[((b0 & 0x03) << 4) | (b1 >> 4)]);
    out.push_back(kAlphabet[((b1 & 0x0f) << 2) | (b2 >> 6)]);
    out.push_back(kAlphabet[b2 & 0x3f]);
  }

  const std::size_t remaining = data.size() - i;
  if (remaining == 1) {
    const auto b0 = static_cast<unsigned char>(data[i]);
    out.push_back(kAlphabet[b0 >> 2]);
    out.push_back(kAlphabet[(b0 & 0x03) << 4]);
    out.push_back('=');
    out.push_back('=');
  } else if (remaining == 2) {
    const auto b0 = static_cast<unsigned char>(data[i]);
    const auto b1 = static_cast<unsigned char>(data[i + 1]);
    out.push_back(kAlphabet[b0 >> 2]);
    out.push_back(kAlphabet[((b0 & 0x03) << 4) | (b1 >> 4)]);
    out.push_back(kAlphabet[(b1 & 0x0f) << 2]);
    out.push_back('=');
  }
  return out;
}

bool decode(std::string_view text, std::string& out) {
  out.clear();
  int buffer = 0;
  int bits = -8;
  for (char ch : text) {
    if (ch == '=') break;
    if (ch == '\n' || ch == '\r' || ch == ' ') continue;
    const int value = valueOf(ch);
    if (value < 0) return false;
    buffer = (buffer << 6) | value;
    bits += 6;
    if (bits >= 0) {
      out.push_back(static_cast<char>((buffer >> bits) & 0xff));
      bits -= 8;
    }
  }
  return true;
}

}  // namespace fuzzlab::base64
