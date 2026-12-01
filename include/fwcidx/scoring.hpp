#pragma once

#include <string>

#include "fwcidx/types.hpp"

namespace fwcidx {

struct ScoreBreakdown {
    int score = 0;
    std::map<std::string, int> factors;
};

// Compute the 0-100 weighted risk score from the credential type, the
// variable/key name, the source path, the inferred purpose and the value
// itself. Every component contributes a documented sub-score so the report
// can explain why an entry ranked the way it did.
ScoreBreakdown scoreFinding(const CredentialFinding& finding);

// Name-based sub-scores, exposed for unit testing.
int scoreVariableName(const std::string& variable, CredentialType type);
int scorePath(const std::string& path);
int scorePurpose(Purpose purpose);
int scoreValueType(CredentialType type);
int scoreValueStrength(const std::string& value);

} // namespace fwcidx
