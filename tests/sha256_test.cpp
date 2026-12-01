#include "sha256.hpp"

#include <iostream>
#include <stdexcept>
#include <string>

namespace {

void expect_digest(const std::string& input, const std::string& expected) {
  const auto actual = firmware_verifier::sha256_hex(std::span(
      reinterpret_cast<const unsigned char*>(input.data()), input.size()));
  if (actual != expected) {
    throw std::runtime_error("SHA-256 mismatch for input of " +
                             std::to_string(input.size()) + " bytes: " +
                             actual);
  }
}

}  // namespace

int main() {
  try {
    expect_digest("", "e3b0c44298fc1c149afbf4c8996fb924"
                      "27ae41e4649b934ca495991b7852b855");
    expect_digest("abc", "ba7816bf8f01cfea414140de5dae2223"
                         "b00361a396177a9cb410ff61f20015ad");
    expect_digest("abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq",
                  "248d6a61d20638b8e5c026930c3e6039"
                  "a33ce45964ff2167f6ecedd419db06c1");
    expect_digest(std::string(1000000, 'a'),
                  "cdc76e5c9914fb9281a1c7e284d73e67"
                  "f1809a48a497200e046d39ccc7112cd0");
    std::cout << "SHA-256 vectors passed\n";
    return 0;
  } catch (const std::exception& error) {
    std::cerr << error.what() << "\n";
    return 1;
  }
}
