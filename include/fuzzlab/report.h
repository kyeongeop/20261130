#pragma once

#include "fuzzlab/compare.h"

#include <string>

namespace fuzzlab {

[[nodiscard]] std::string render_json(const Comparison& comparison);
[[nodiscard]] std::string render_text(const Comparison& comparison);

}  // namespace fuzzlab
