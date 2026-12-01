// Deterministic stand-in for a libFuzzer binary. It accepts libFuzzer-style
// flags, writes into its current working directory, and can be driven to
// pause, crash or exit so the queue can be tested without clang.
#include <atomic>
#include <chrono>
#include <csignal>
#include <cstdio>
#include <cstdlib>
#include <filesystem>
#include <fstream>
#include <string>
#include <thread>

namespace {

std::atomic<bool> g_keepRunning{true};

void handleTerm(int) { g_keepRunning = false; }

std::string flagValue(int argc, char** argv, const std::string& flag,
                      const std::string& fallback) {
  const std::string prefix = flag + "=";
  for (int i = 1; i < argc; ++i) {
    const std::string arg = argv[i];
    if (arg.rfind(prefix, 0) == 0) return arg.substr(prefix.size());
    if (arg == flag && i + 1 < argc) return argv[++i];
  }
  return fallback;
}

}  // namespace

int main(int argc, char** argv) {
  std::signal(SIGTERM, handleTerm);
  std::signal(SIGINT, handleTerm);

  const int runs = std::stoi(flagValue(argc, argv, "-runs", "0"));
  const int duration = std::stoi(flagValue(argc, argv, "-max_total_time", "30"));
  const std::string crashAt = flagValue(argc, argv, "-mock_crash_at", "");

  std::puts("mock_fuzzer: starting");
  std::filesystem::create_directories("artifacts");
  std::ofstream heartbeat("heartbeat.txt", std::ios::app);

  const auto started = std::chrono::steady_clock::now();
  int iteration = 0;
  while (g_keepRunning) {
    heartbeat << "iter=" << iteration << "\n";
    heartbeat.flush();

    if (!crashAt.empty() && iteration == std::stoi(crashAt)) {
      std::ofstream crash("artifacts/crash-" +
                          std::to_string(iteration));
      std::fputs("mock_fuzzer: simulated crash\n", stderr);
      std::abort();
    }
    ++iteration;
    if (runs > 0 && iteration >= runs) break;
    if (duration > 0 &&
        std::chrono::duration_cast<std::chrono::seconds>(
            std::chrono::steady_clock::now() - started)
                .count() >= duration) {
      break;
    }
    std::this_thread::sleep_for(std::chrono::milliseconds(50));
  }
  std::puts("mock_fuzzer: done");
  return g_keepRunning ? 0 : 2;
}
