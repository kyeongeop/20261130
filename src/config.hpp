#pragma once

#include <string>
#include <vector>

#include "budget.hpp"

namespace covbudget {

// Static configuration for one fuzzing campaign, typically loaded from a
// JSON file. Runtime state lives in the checkpoint, never here.
struct LabConfig {
    // Path to the libFuzzer executable built with sanitizers.
    std::string fuzzer_binary;
    // Working corpus: new coverage-bearing samples are written here and the
    // same directory is replayed on every resume.
    std::string corpus_dir = "corpus";
    // Directory for crash-/oom-/timeout-reproducer artifacts.
    std::string artifacts_dir = "artifacts-fuzz";
    // Directory holding checkpoints and run logs.
    std::string checkpoint_dir = "checkpoints";
    // Optional seed corpus, merged into corpus_dir before fuzzing starts.
    std::string seed_corpus_dir;
    // Per-round budgets.
    Budget budget;
    // Extra flags forwarded verbatim to libFuzzer (e.g. -dict=...).
    std::vector<std::string> extra_fuzzer_args;

    // Load from a JSON document. Relative paths are resolved against
    // base_dir (normally the directory containing the config file).
    static LabConfig load(const std::string& json_text,
                          const std::string& base_dir);
    // Validate internal consistency; throws std::invalid_argument otherwise.
    void validate() const;
};

}  // namespace covbudget
