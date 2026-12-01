#pragma once

#include "crashlab/model.hpp"

#include <cstddef>
#include <string>
#include <string_view>
#include <vector>

namespace crashlab {

std::string trim(std::string_view text);
std::string lowercase(std::string_view text);
std::string normalizeErrorType(std::string_view error_type);
std::string normalizeInputSummary(std::string_view summary);
std::string summarizeInput(std::string_view input);
StackFrame canonicalizeFrame(std::string_view frame);
std::string frameFingerprint(const std::vector<StackFrame>& frames,
                             std::size_t limit = 6);
std::string computeSignature(std::string_view error_type,
                             const std::vector<StackFrame>& frames,
                             std::string_view input_summary);
std::string shortSignature(std::string_view signature);
std::string formatTimestamp(std::string_view timestamp);

}  // namespace crashlab
