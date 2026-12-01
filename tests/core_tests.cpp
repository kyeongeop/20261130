#include "fuzzlab/process.hpp"
#include "fuzzlab/sha256.hpp"
#include "fuzzlab/snapshot.hpp"

#include <filesystem>
#include <fstream>
#include <iostream>
#include <stdexcept>
#include <string>
#include <unistd.h>
#include <vector>

namespace {

void expect(bool condition, const std::string& message) {
  if (!condition) {
    throw std::runtime_error(message);
  }
}

void write_text(const std::filesystem::path& path, const std::string& text) {
  std::filesystem::create_directories(path.parent_path());
  std::ofstream output(path, std::ios::binary | std::ios::trunc);
  output << text;
  if (!output) {
    throw std::runtime_error("cannot write test file: " + path.string());
  }
}

void test_sha256() {
  const std::string empty;
  const std::string abc = "abc";
  expect(fuzzlab::sha256_hex(std::span(
             reinterpret_cast<const std::uint8_t*>(empty.data()),
             empty.size())) ==
             "e3b0c44298fc1c149afbf4c8996fb924"
             "27ae41e4649b934ca495991b7852b855",
         "SHA-256 empty vector failed");
  expect(fuzzlab::sha256_hex(std::span(
             reinterpret_cast<const std::uint8_t*>(abc.data()), abc.size())) ==
             "ba7816bf8f01cfea414140de5dae2223"
             "b00361a396177a9cb410ff61f20015ad",
         "SHA-256 abc vector failed");
  const std::string padding =
      "abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq";
  expect(fuzzlab::sha256_hex(std::span(
             reinterpret_cast<const std::uint8_t*>(padding.data()),
             padding.size())) ==
             "248d6a61d20638b8e5c026930c3e6039"
             "a33ce45964ff2167f6ecedd419db06c1",
         "SHA-256 padding vector failed");
}

void test_snapshot_round_trip(const std::filesystem::path& root) {
  const auto directory = root / "round-trip";
  write_text(directory / "binary", "binary payload");
  write_text(directory / "inputs/root-0000-value.txt", "input payload");

  fuzzlab::RunSnapshot snapshot;
  snapshot.seed = 18446744073709551615ULL;
  snapshot.cwd = std::filesystem::current_path();
  snapshot.binary_path = directory / "binary";
  snapshot.binary_sha256 = fuzzlab::sha256_file(snapshot.binary_path);
  snapshot.argv = {"/tmp/target", "-seed=18446744073709551615",
                   "argument with space", "line\nbreak"};
  snapshot.environment = {{"A", "1"},
                          {"MULTILINE", "first\nsecond"},
                          {"PERCENT", "100% complete"}};
  snapshot.roots = {{"/source/input", "inputs/root-0000-input", false}};
  snapshot.inputs = {{"/source/input", "input", "inputs/root-0000-input",
                      fuzzlab::sha256_file(directory /
                                           "inputs/root-0000-value.txt"),
                      13, 0}};
  snapshot.result = fuzzlab::RunResult::signaled(6);

  fuzzlab::write_snapshot(directory, snapshot);
  const auto loaded = fuzzlab::read_snapshot(directory);
  expect(loaded.seed == snapshot.seed, "seed did not round-trip");
  expect(loaded.argv == snapshot.argv, "argv did not round-trip");
  expect(loaded.environment == snapshot.environment,
         "environment did not round-trip");
  expect(loaded.roots.size() == 1 && loaded.inputs.size() == 1,
         "input metadata did not round-trip");
  expect(loaded.result.kind == fuzzlab::ResultKind::Signaled &&
             loaded.result.code == 6,
         "result did not round-trip");
}

void test_comparison(const std::filesystem::path& root) {
  const auto directory = root / "comparison";
  const auto source = directory / "source.bin";
  write_text(source, "recorded input");
  write_text(directory / "inputs/root-0000-source.bin", "recorded input");

  fuzzlab::RunSnapshot snapshot;
  snapshot.seed = 7;
  snapshot.cwd = std::filesystem::current_path();
  snapshot.binary_path = "/bin/sh";
  snapshot.binary_sha256 = fuzzlab::sha256_file(snapshot.binary_path);
  snapshot.argv = {"/bin/sh", "-c", "exit 0"};
  snapshot.environment = fuzzlab::current_environment();
  snapshot.environment["FUZZLAB_TEST_ONLY"] = "recorded";
  snapshot.environment["FUZZLAB_SEED"] = "7";
  snapshot.roots = {{source.string(), "inputs/root-0000-source.bin", false}};
  snapshot.inputs = {{source.string(), "source.bin",
                      "inputs/root-0000-source.bin",
                      fuzzlab::sha256_file(source),
                      static_cast<std::uint64_t>(
                          std::filesystem::file_size(source)),
                      0}};
  fuzzlab::write_snapshot(directory, snapshot);

  write_text(source, "changed input");
  fuzzlab::ReplayOptions options;
  options.seed = 8;
  options.env_overrides["FUZZLAB_TEST_ONLY"] = "changed";
  const auto comparison =
      fuzzlab::compare_snapshot(snapshot, directory, options);
  bool saw_seed = false;
  bool saw_environment = false;
  bool saw_input = false;
  for (const auto& difference : comparison.differences) {
    saw_seed = saw_seed || difference.condition == "seed";
    saw_environment =
        saw_environment ||
        difference.condition == "environment.FUZZLAB_TEST_ONLY";
    saw_input = saw_input || difference.condition.rfind("input[", 0) == 0;
  }
  expect(saw_seed, "seed difference was not reported");
  expect(saw_environment, "environment difference was not reported");
  expect(saw_input, "input difference was not reported");
}

void test_process(const std::filesystem::path& root) {
  const auto result =
      fuzzlab::execute_process("/bin/sh", {"/bin/sh", "-c", "exit 7"},
                               {{"PATH", "/usr/bin:/bin"}}, root);
  expect(result.kind == fuzzlab::ResultKind::Exited && result.code == 7,
         "child exit status was not captured");
}

}  // namespace

int main() {
  const auto root = std::filesystem::temp_directory_path() /
                    ("fuzzlab-core-tests-" + std::to_string(::getpid()));
  try {
    std::filesystem::remove_all(root);
    std::filesystem::create_directories(root);
    test_sha256();
    test_snapshot_round_trip(root);
    test_comparison(root);
    test_process(root);
    std::filesystem::remove_all(root);
    std::cout << "core tests passed\n";
    return 0;
  } catch (const std::exception& error) {
    std::filesystem::remove_all(root);
    std::cerr << "core test failure: " << error.what() << '\n';
    return 1;
  }
}

