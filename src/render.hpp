#pragma once
// Render the boot chain as text, Graphviz dot, or JSON.
#include "model.hpp"

#include <iosfwd>
#include <string>

namespace bootchain {

enum class Format { Text, Dot, Json };

void render(const Chain& chain, Format fmt, std::ostream& out);

} // namespace bootchain
