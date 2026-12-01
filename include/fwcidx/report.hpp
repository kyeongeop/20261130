#pragma once

#include <string>

#include "fwcidx/types.hpp"

namespace fwcidx {

struct ReportOptions {
    bool pretty = true;
    bool revealValues = false;
};

// Serialize the index to JSON. Full values are only emitted when
// ReportOptions::revealValues is true AND the entry populated fullValue.
std::string toJson(const CredentialIndex& index,
                   const ReportOptions& options = {});

// Human-readable triage report with evidence snippets and all locations.
std::string toText(const CredentialIndex& index,
                   const ReportOptions& options = {});

} // namespace fwcidx
