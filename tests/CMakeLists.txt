# End-to-end tests drive the fwctl CLI through real firmware fixtures. They
# need no framework beyond POSIX shell and the tools already used to build.

find_program(SH_PROGRAM sh REQUIRED)

set(FWCTL_TESTS
  sha256_known_answer
  ingest_known_archive
  unknown_format_degraded
  manual_retry_offset
  failed_retry_preserves_evidence
  segment_hashes
  list_formats
  retry_request_validation
)

foreach(test_name IN LISTS FWCTL_TESTS)
  add_test(
    NAME ${test_name}
    COMMAND ${SH_PROGRAM}
            ${CMAKE_CURRENT_SOURCE_DIR}/${test_name}.sh
            $<TARGET_FILE:fwctl>
            ${CMAKE_CURRENT_SOURCE_DIR}
  )
  set_tests_properties(${test_name} PROPERTIES
    TIMEOUT 60
    FAIL_REGULAR_EXPRESSION "FAIL:")
endforeach()
