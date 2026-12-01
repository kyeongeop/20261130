add_executable(fuzz-evidence-tests evidence_tests.cc)
target_link_libraries(fuzz-evidence-tests PRIVATE fuzz_evidence_core)
target_compile_options(fuzz-evidence-tests
    PRIVATE -Wall -Wextra -Wpedantic -Wconversion
)
add_test(NAME fuzz-evidence-tests COMMAND fuzz-evidence-tests)
