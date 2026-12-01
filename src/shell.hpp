#pragma once
// Small helpers to statically read shell-style lines: comment stripping,
// tokenization with quote and $VAR handling, assignments, and evaluation of
// simple `[ ... ]` test guards against the image and a variable table.
#include "model.hpp"
#include "rootfs.hpp"

#include <optional>
#include <string>
#include <vector>

namespace bootchain::sh {

// Remove trailing comment (respecting quotes). Returns false when the whole
// line is a comment or blank; `code` receives the executable part.
bool strip_comment(const std::string& line, std::string& code);

// Split into tokens, honoring single/double quotes and expanding $VAR and
// ${VAR} from vars.
std::vector<std::string> tokenize(const std::string& code, const VarTable& vars);

// Parse "NAME=value" (optionally with leading whitespace/export). Returns
// nullopt when the line is not a plain assignment.
std::optional<std::pair<std::string, std::string>>
parse_assignment(const std::string& code);

// Extract a leading guard from a command line, e.g.
//   [ -x /sbin/foo ] && /sbin/foo --flag
//   if [ "$ENABLE_X" = "yes" ]; then /sbin/x; fi
// Returns the test expression text (without brackets) or nullopt.
std::optional<std::string> extract_guard(const std::string& code);

// Evaluate a simple test expression: supports !, -e/-f/-d/-x PATH, -z/-n STR,
// A = B, A != B, and -a/-o between two operands. Returns nullopt when the
// expression cannot be evaluated statically.
std::optional<bool> evaluate_test(const std::string& expr, const VarTable& vars,
                                  const Rootfs& fs);

// First token of a command line, with a leading "exec", "nice", "start-stop
// daemon" style wrappers stripped where possible. Empty when none.
std::string first_program(const std::string& code, const VarTable& vars);

} // namespace bootchain::sh
