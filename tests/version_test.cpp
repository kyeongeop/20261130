#include "version.hpp"

#include <cstdlib>
#include <iostream>

namespace {

int failures = 0;

void expect_cmp(const std::string& a, const std::string& b, int want) {
  int got = fw::Version(a).compare(fw::Version(b));
  int sign = (got > 0) - (got < 0);
  if (sign != want) {
    std::cerr << "FAIL: compare(" << a << ", " << b << ") = " << got
              << ", want sign " << want << "\n";
    ++failures;
  }
}

} // namespace

int main() {
  expect_cmp("1.36.1", "1.36.1", 0);
  expect_cmp("1.36.1", "1.35.0", 1);
  expect_cmp("3.0.11", "3.0.13", -1);
  expect_cmp("1.2.13", "1.2.9", 1);   // numeric, not lexicographic
  expect_cmp("2022.83", "2022.83", 0);
  expect_cmp("4.2.8p17", "4.2.8p16", 1);
  expect_cmp("1.0", "1.0.0", 0);      // trailing zeros are neutral
  expect_cmp("1.0.1", "1.0", 1);
  expect_cmp("1.0a", "1.0", 1);       // alpha suffix after numbers
  expect_cmp("1.0", "1.0a", -1);
  if (failures) {
    std::cerr << failures << " failure(s)\n";
    return EXIT_FAILURE;
  }
  std::cout << "version tests passed\n";
  return EXIT_SUCCESS;
}
