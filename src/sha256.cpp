#include "sha256.hpp"

#include <algorithm>
#include <array>
#include <cstring>
#include <fstream>
#include <stdexcept>

namespace firmware_verifier {
namespace {

constexpr std::array<std::uint32_t, 64> kRoundConstants = {
    0x428a2f98U, 0x71374491U, 0xb5c0fbcfU, 0xe9b5dba5U, 0x3956c25bU,
    0x59f111f1U, 0x923f82a4U, 0xab1c5ed5U, 0xd807aa98U, 0x12835b01U,
    0x243185beU, 0x550c7dc3U, 0x72be5d74U, 0x80deb1feU, 0x9bdc06a7U,
    0xc19bf174U, 0xe49b69c1U, 0xefbe4786U, 0x0fc19dc6U, 0x240ca1ccU,
    0x2de92c6fU, 0x4a7484aaU, 0x5cb0a9dcU, 0x76f988daU, 0x983e5152U,
    0xa831c66dU, 0xb00327c8U, 0xbf597fc7U, 0xc6e00bf3U, 0xd5a79147U,
    0x06ca6351U, 0x14292967U, 0x27b70a85U, 0x2e1b2138U, 0x4d2c6dfcU,
    0x53380d13U, 0x650a7354U, 0x766a0abbU, 0x81c2c92eU, 0x92722c85U,
    0xa2bfe8a1U, 0xa81a664bU, 0xc24b8b70U, 0xc76c51a3U, 0xd192e819U,
    0xd6990624U, 0xf40e3585U, 0x106aa070U, 0x19a4c116U, 0x1e376c08U,
    0x2748774cU, 0x34b0bcb5U, 0x391c0cb3U, 0x4ed8aa4aU, 0x5b9cca4fU,
    0x682e6ff3U, 0x748f82eeU, 0x78a5636fU, 0x84c87814U, 0x8cc70208U,
    0x90befffaU, 0xa4506cebU, 0xbef9a3f7U, 0xc67178f2U};

constexpr std::uint32_t rotr(std::uint32_t value, unsigned count) {
  return (value >> count) | (value << (32U - count));
}

std::string to_hex(const std::uint8_t* bytes, std::size_t size) {
  static constexpr char kHex[] = "0123456789abcdef";
  std::string result;
  result.resize(size * 2);
  for (std::size_t i = 0; i < size; ++i) {
    result[i * 2] = kHex[bytes[i] >> 4U];
    result[i * 2 + 1] = kHex[bytes[i] & 0x0fU];
  }
  return result;
}

}  // namespace

Sha256::Sha256()
    : state_{0x6a09e667U, 0xbb67ae85U, 0x3c6ef372U, 0xa54ff53aU,
             0x510e527fU, 0x9b05688cU, 0x1f83d9abU, 0x5be0cd19U} {}

void Sha256::transform(const std::uint8_t* block) {
  std::array<std::uint32_t, 64> words{};
  for (std::size_t i = 0; i < 16; ++i) {
    words[i] = (static_cast<std::uint32_t>(block[i * 4]) << 24U) |
               (static_cast<std::uint32_t>(block[i * 4 + 1]) << 16U) |
               (static_cast<std::uint32_t>(block[i * 4 + 2]) << 8U) |
               static_cast<std::uint32_t>(block[i * 4 + 3]);
  }
  for (std::size_t i = 16; i < words.size(); ++i) {
    const auto s0 = rotr(words[i - 15], 7) ^ rotr(words[i - 15], 18) ^
                    (words[i - 15] >> 3U);
    const auto s1 = rotr(words[i - 2], 17) ^ rotr(words[i - 2], 19) ^
                    (words[i - 2] >> 10U);
    words[i] = words[i - 16] + s0 + words[i - 7] + s1;
  }

  auto a = state_[0];
  auto b = state_[1];
  auto c = state_[2];
  auto d = state_[3];
  auto e = state_[4];
  auto f = state_[5];
  auto g = state_[6];
  auto h = state_[7];

  for (std::size_t i = 0; i < words.size(); ++i) {
    const auto sum1 = rotr(e, 6) ^ rotr(e, 11) ^ rotr(e, 25);
    const auto choice = (e & f) ^ (~e & g);
    const auto temp1 = h + sum1 + choice + kRoundConstants[i] + words[i];
    const auto sum0 = rotr(a, 2) ^ rotr(a, 13) ^ rotr(a, 22);
    const auto majority = (a & b) ^ (a & c) ^ (b & c);
    const auto temp2 = sum0 + majority;
    h = g;
    g = f;
    f = e;
    e = d + temp1;
    d = c;
    c = b;
    b = a;
    a = temp1 + temp2;
  }

  state_[0] += a;
  state_[1] += b;
  state_[2] += c;
  state_[3] += d;
  state_[4] += e;
  state_[5] += f;
  state_[6] += g;
  state_[7] += h;
}

void Sha256::update(std::span<const std::uint8_t> data) {
  if (finished_) {
    throw std::logic_error("SHA-256 context already finalized");
  }
  const auto* cursor = data.data();
  auto remaining = data.size();
  bit_count_ += static_cast<std::uint64_t>(remaining) * 8U;

  if (buffer_size_ != 0) {
    const auto take = std::min(remaining, buffer_.size() - buffer_size_);
    std::memcpy(buffer_.data() + buffer_size_, cursor, take);
    buffer_size_ += take;
    cursor += take;
    remaining -= take;
    if (buffer_size_ == buffer_.size()) {
      transform(buffer_.data());
      buffer_size_ = 0;
    }
  }

  while (remaining >= buffer_.size()) {
    transform(cursor);
    cursor += buffer_.size();
    remaining -= buffer_.size();
  }
  if (remaining != 0) {
    std::memcpy(buffer_.data(), cursor, remaining);
    buffer_size_ = remaining;
  }
}

void Sha256::update(const void* data, std::size_t size) {
  update(std::span<const std::uint8_t>(
      static_cast<const std::uint8_t*>(data), size));
}

std::array<std::uint8_t, 32> Sha256::finish() {
  if (finished_) {
    throw std::logic_error("SHA-256 context already finalized");
  }
  finished_ = true;

  const std::uint64_t original_bit_count = bit_count_;
  buffer_[buffer_size_++] = 0x80U;
  if (buffer_size_ > 56) {
    std::fill(buffer_.begin() + static_cast<std::ptrdiff_t>(buffer_size_),
              buffer_.end(), 0);
    transform(buffer_.data());
    buffer_size_ = 0;
  }
  std::fill(buffer_.begin() + static_cast<std::ptrdiff_t>(buffer_size_),
            buffer_.begin() + 56, 0);
  for (std::size_t i = 0; i < 8; ++i) {
    buffer_[56 + i] = static_cast<std::uint8_t>(
        original_bit_count >> static_cast<unsigned>((7 - i) * 8));
  }
  transform(buffer_.data());

  std::array<std::uint8_t, 32> digest{};
  for (std::size_t i = 0; i < state_.size(); ++i) {
    digest[i * 4] = static_cast<std::uint8_t>(state_[i] >> 24U);
    digest[i * 4 + 1] = static_cast<std::uint8_t>(state_[i] >> 16U);
    digest[i * 4 + 2] = static_cast<std::uint8_t>(state_[i] >> 8U);
    digest[i * 4 + 3] = static_cast<std::uint8_t>(state_[i]);
  }
  return digest;
}

std::string Sha256::finish_hex() {
  const auto digest = finish();
  return to_hex(digest.data(), digest.size());
}

std::string sha256_hex(std::span<const std::uint8_t> data) {
  Sha256 hash;
  hash.update(data);
  return hash.finish_hex();
}

std::string sha256_file_hex(const std::filesystem::path& path) {
  std::ifstream input(path, std::ios::binary);
  if (!input) {
    throw std::runtime_error("cannot open file for SHA-256: " + path.string());
  }
  Sha256 hash;
  std::array<char, 64 * 1024> buffer{};
  while (input) {
    input.read(buffer.data(), static_cast<std::streamsize>(buffer.size()));
    const auto count = input.gcount();
    if (count > 0) {
      hash.update(buffer.data(), static_cast<std::size_t>(count));
    }
  }
  if (!input.eof()) {
    throw std::runtime_error("failed while reading file: " + path.string());
  }
  return hash.finish_hex();
}

}  // namespace firmware_verifier
