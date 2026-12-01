#include "crashlab/crash_store.hpp"
#include "http_server.hpp"

#include <csignal>
#include <cstdlib>
#include <exception>
#include <iostream>
#include <string>

#ifndef CRASHLAB_WEB_ROOT
#define CRASHLAB_WEB_ROOT "web"
#endif

namespace {

crashlab::HttpServer* active_server = nullptr;

void stopServer(int) {
  if (active_server) active_server->requestStop();
}

void printUsage() {
  std::cout
      << "Usage: crashlab-server [options]\n\n"
      << "Options:\n"
      << "  --host <IPv4>      Bind address (default: 127.0.0.1)\n"
      << "  --port <number>    HTTP port (default: 8080, 0 picks a free port)\n"
      << "  --data <path>      State file (default: crashlab-data/state.json)\n"
      << "  --web-root <path>  Directory containing the web assets\n"
      << "  --help             Show this help\n";
}

}  // namespace

int main(int argc, char** argv) {
  std::string host = "127.0.0.1";
  int port = 8080;
  std::string data_path = "crashlab-data/state.json";
  std::string web_root = CRASHLAB_WEB_ROOT;

  for (int i = 1; i < argc; ++i) {
    const std::string argument = argv[i];
    const auto next = [&](const char* option) -> std::string {
      if (i + 1 >= argc) {
        std::cerr << "crashlab: missing value for " << option << '\n';
        std::exit(2);
      }
      return argv[++i];
    };
    if (argument == "--host") {
      host = next("--host");
    } else if (argument == "--port") {
      try {
        port = std::stoi(next("--port"));
      } catch (...) {
        std::cerr << "crashlab: invalid port\n";
        return 2;
      }
      if (port < 0 || port > 65535) {
        std::cerr << "crashlab: port must be between 0 and 65535\n";
        return 2;
      }
    } else if (argument == "--data") {
      data_path = next("--data");
    } else if (argument == "--web-root") {
      web_root = next("--web-root");
    } else if (argument == "--help" || argument == "-h") {
      printUsage();
      return 0;
    } else {
      std::cerr << "crashlab: unknown option: " << argument << "\n\n";
      printUsage();
      return 2;
    }
  }

  std::signal(SIGPIPE, SIG_IGN);
  try {
    crashlab::CrashStore store(data_path);
    store.loadOrSeed();
    crashlab::HttpServer server(store, host, port, web_root);
    active_server = &server;
    struct sigaction action {};
    action.sa_handler = stopServer;
    sigemptyset(&action.sa_mask);
    sigaction(SIGINT, &action, nullptr);
    sigaction(SIGTERM, &action, nullptr);
    return server.run();
  } catch (const std::exception& error) {
    std::cerr << "crashlab: " << error.what() << '\n';
    return 1;
  }
}
