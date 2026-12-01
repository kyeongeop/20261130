#include "firmware_verifier/report.hpp"
#include "firmware_verifier/verifier.hpp"

#include <cerrno>
#include <cstdlib>
#include <filesystem>
#include <iostream>
#include <optional>
#include <stdexcept>
#include <string>
#include <string_view>
#include <vector>

#ifndef FW_VERSION
#define FW_VERSION "dev"
#endif

namespace {

struct CommandLine {
  std::optional<std::filesystem::path> input;
  std::optional<std::filesystem::path> signature;
  std::optional<std::filesystem::path> trust_store;
  std::optional<std::time_t> verification_time;
  std::uint32_t clock_skew = 300;
  std::optional<std::filesystem::path> json_output;
  std::optional<std::filesystem::path> html_output;
  bool show_help = false;
  bool show_version = false;
};

void print_usage(std::ostream& output) {
  output
      << "firmware-verify " FW_VERSION
      << " - verify signed firmware images\n\n"
         "Usage:\n"
         "  firmware-verify <firmware> --trust <ca-bundle.pem> [options]\n"
         "  firmware-verify --input <firmware> --signature <sig.p7s> "
         "--trust <ca.pem> [options]\n\n"
         "Inputs:\n"
         "  <firmware>              Signed manifest archive (.tar/.tar.gz/"
         ".zip/.fw), or a raw image\n"
         "  -s, --signature <file>  Detached CMS signature for a raw image\n"
         "  -t, --trust <path>      PEM CA bundle or hashed CA directory\n\n"
         "Options:\n"
         "  -i, --input <file>      Firmware image or archive\n"
         "      --image <file>      Alias for --input\n"
         "      --at <timestamp>    Evaluation time, RFC 3339 UTC "
         "(YYYY-MM-DDTHH:MM:SSZ)\n"
         "      --skew <seconds>    Allowed future clock skew (default: 300)\n"
         "      --json <file>       Export a JSON report; '-' writes to stdout\n"
         "      --html <file>       Export a visual HTML report; '-' writes to "
         "stdout\n"
         "  -h, --help              Show this help\n"
         "      --version           Show version\n\n"
         "Archive layout:\n"
         "  manifest.json           Signed JSON manifest\n"
         "  signature.p7s           Detached CMS signature over manifest.json\n"
         "  <payload files>          Every non-special regular archive member\n\n"
         "Exit codes: 0 valid, 2 missing signature, 3 invalid signature, "
         "4 untrusted, 1 error\n";
}

std::string take_option_value(int& index, int argc, char** argv,
                              std::string_view argument,
                              std::string_view option_name) {
  const auto equals = argument.find('=');
  if (equals != std::string_view::npos) {
    return std::string(argument.substr(equals + 1));
  }
  if (index + 1 >= argc) {
    throw std::runtime_error("missing value for " + std::string(option_name));
  }
  ++index;
  return argv[index];
}

std::uint32_t parse_skew(const std::string& text) {
  if (text.empty() || text.front() == '-') {
    throw std::runtime_error("clock skew must be a non-negative integer");
  }
  errno = 0;
  char* end = nullptr;
  const auto value = std::strtoull(text.c_str(), &end, 10);
  if (errno != 0 || end == text.c_str() || *end != '\0' ||
      value > 86400U * 365U) {
    throw std::runtime_error("invalid clock skew: " + text);
  }
  return static_cast<std::uint32_t>(value);
}

CommandLine parse_arguments(int argc, char** argv) {
  CommandLine command;
  std::vector<std::string> positional;
  bool end_of_options = false;
  for (int index = 1; index < argc; ++index) {
    const std::string_view argument = argv[index];
    if (!end_of_options && argument == "--") {
      end_of_options = true;
      continue;
    }
    if (!end_of_options && (argument == "-h" || argument == "--help")) {
      command.show_help = true;
      continue;
    }
    if (!end_of_options && argument == "--version") {
      command.show_version = true;
      continue;
    }
    if (!end_of_options &&
        (argument == "-i" || argument == "--input" ||
         argument == "--image" || argument == "--package" ||
         argument.starts_with("--input=") ||
         argument.starts_with("--image=") ||
         argument.starts_with("--package="))) {
      command.input = take_option_value(index, argc, argv, argument,
                                        "--input");
      continue;
    }
    if (!end_of_options &&
        (argument == "-s" || argument == "--signature" ||
         argument.starts_with("--signature="))) {
      command.signature = take_option_value(index, argc, argv, argument,
                                            "--signature");
      continue;
    }
    if (!end_of_options &&
        (argument == "-t" || argument == "--trust" ||
         argument == "--ca" || argument.starts_with("--trust=") ||
         argument.starts_with("--ca="))) {
      command.trust_store = take_option_value(index, argc, argv, argument,
                                              "--trust");
      continue;
    }
    if (!end_of_options &&
        (argument == "--at" || argument.starts_with("--at="))) {
      const auto value =
          take_option_value(index, argc, argv, argument, "--at");
      command.verification_time =
          firmware_verifier::parse_rfc3339_utc(value);
      if (!command.verification_time) {
        throw std::runtime_error("invalid RFC 3339 UTC time: " + value);
      }
      continue;
    }
    if (!end_of_options &&
        (argument == "--skew" || argument.starts_with("--skew="))) {
      command.clock_skew = parse_skew(
          take_option_value(index, argc, argv, argument, "--skew"));
      continue;
    }
    if (!end_of_options &&
        (argument == "--json" || argument.starts_with("--json="))) {
      command.json_output =
          take_option_value(index, argc, argv, argument, "--json");
      continue;
    }
    if (!end_of_options &&
        (argument == "--html" || argument.starts_with("--html="))) {
      command.html_output =
          take_option_value(index, argc, argv, argument, "--html");
      continue;
    }
    if (!end_of_options && argument.starts_with('-')) {
      throw std::runtime_error("unknown option: " + std::string(argument));
    }
    positional.emplace_back(argument);
  }

  if (!positional.empty() && positional.front() == "verify") {
    positional.erase(positional.begin());
  }
  if (!positional.empty()) {
    if (command.input) {
      throw std::runtime_error("input was specified more than once");
    }
    command.input = positional.front();
    positional.erase(positional.begin());
  }
  if (!positional.empty()) {
    throw std::runtime_error("unexpected argument: " + positional.front());
  }
  return command;
}

}  // namespace

int main(int argc, char** argv) {
  try {
    const auto command = parse_arguments(argc, argv);
    if (command.show_help) {
      print_usage(std::cout);
      return 0;
    }
    if (command.show_version) {
      std::cout << "firmware-verify " FW_VERSION << "\n";
      return 0;
    }
    if (!command.input) {
      print_usage(std::cerr);
      throw std::runtime_error("firmware input is required");
    }
    if (!command.trust_store) {
      print_usage(std::cerr);
      throw std::runtime_error("--trust is required");
    }
    if (command.json_output && command.html_output &&
        command.json_output->string() == "-" &&
        command.html_output->string() == "-") {
      throw std::runtime_error(
          "only one report format can be written to stdout");
    }

    firmware_verifier::VerifyOptions options;
    options.input = *command.input;
    options.signature = command.signature;
    options.trust_store = *command.trust_store;
    options.verification_time = command.verification_time;
    options.clock_skew_seconds = command.clock_skew;

    const auto report = firmware_verifier::verify_firmware(options);
    const bool report_to_stdout =
        (command.json_output && command.json_output->string() == "-") ||
        (command.html_output && command.html_output->string() == "-");
    if (!report_to_stdout) {
      std::cout << firmware_verifier::render_terminal_report(report);
    }
    if (command.json_output) {
      const auto json = firmware_verifier::render_json_report(report);
      if (command.json_output->string() == "-") {
        std::cout << json;
      } else {
        firmware_verifier::write_text_file(*command.json_output, json);
      }
    }
    if (command.html_output) {
      const auto html = firmware_verifier::render_html_report(report);
      if (command.html_output->string() == "-") {
        std::cout << html;
      } else {
        firmware_verifier::write_text_file(*command.html_output, html);
      }
    }
    return firmware_verifier::exit_code(report.verdict);
  } catch (const std::exception& error) {
    std::cerr << "firmware-verify: " << error.what() << "\n";
    return 1;
  }
}
