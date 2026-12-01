#pragma once

#include "firmware_verifier/verifier.hpp"

#include <filesystem>
#include <string>

namespace firmware_verifier {

std::string render_json_report(const VerificationReport& report);
std::string render_html_report(const VerificationReport& report);
std::string render_terminal_report(const VerificationReport& report);

void write_text_file(const std::filesystem::path& path,
                     const std::string& contents);

}  // namespace firmware_verifier
