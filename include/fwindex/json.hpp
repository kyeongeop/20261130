#pragma once

#include "fwindex/types.hpp"

#include <string>

namespace fwindex {

[[nodiscard]] std::string render_json(const IndexDocument& document, bool pretty);

} // namespace fwindex
