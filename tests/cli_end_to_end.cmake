# End-to-end driver exercised through CTest. It builds a tar archive from the
# fixture tree using CMake's built-in tar command (no extra dependencies),
# runs the CLI against both the directory and the archive, and validates the
# masking, merging and scoring behavior of the JSON report.

if(NOT TEST_BINARY OR NOT FIXTURE_DIR OR NOT WORK_DIR)
    message(FATAL_ERROR "Required variables TEST_BINARY/FIXTURE_DIR/WORK_DIR")
endif()

file(REMOVE_RECURSE "${WORK_DIR}")
file(MAKE_DIRECTORY "${WORK_DIR}")

file(COPY "${FIXTURE_DIR}/" DESTINATION "${WORK_DIR}/fixture")

set(archive "${WORK_DIR}/firmware.tar.gz")
execute_process(
    COMMAND ${CMAKE_COMMAND} -E tar "czf" "${archive}"
            "factory" "cloud" "tests" "keys"
    WORKING_DIRECTORY "${WORK_DIR}/fixture"
    RESULT_VARIABLE tar_result)
if(NOT tar_result EQUAL 0)
    message(FATAL_ERROR "Failed to create fixture archive")
endif()

# Nested archive: wrap the tar in another tar to exercise recursive members.
set(nested "${WORK_DIR}/nested.tar")
execute_process(
    COMMAND ${CMAKE_COMMAND} -E tar "cf" "${nested}" "${archive}"
    RESULT_VARIABLE tar_result)
if(NOT tar_result EQUAL 0)
    message(FATAL_ERROR "Failed to create nested archive")
endif()

execute_process(
    COMMAND "${TEST_BINARY}" --format json -o
            "${WORK_DIR}/dir_report.json" "${WORK_DIR}/fixture"
    RESULT_VARIABLE result)
if(NOT result EQUAL 0)
    message(FATAL_ERROR "CLI failed on directory input")
endif()

execute_process(
    COMMAND "${TEST_BINARY}" --format json -o
            "${WORK_DIR}/archive_report.json" "${archive}"
    RESULT_VARIABLE result)
if(NOT result EQUAL 0)
    message(FATAL_ERROR "CLI failed on archive input")
endif()

execute_process(
    COMMAND "${TEST_BINARY}" --format text -o
            "${WORK_DIR}/nested_report.txt" "${nested}"
    RESULT_VARIABLE result)
if(NOT result EQUAL 0)
    message(FATAL_ERROR "CLI failed on nested archive input")
endif()

file(READ "${WORK_DIR}/dir_report.json" dir_json)
file(READ "${WORK_DIR}/archive_report.json" archive_json)
file(READ "${WORK_DIR}/nested_report.txt" nested_text)

function(expect_contains haystack needle)
    string(FIND "${haystack}" "${needle}" position)
    if(position EQUAL -1)
        message(FATAL_ERROR "Expected output to contain: ${needle}")
    endif()
endfunction()

function(expect_absent haystack needle)
    string(FIND "${haystack}" "${needle}" position)
    if(NOT position EQUAL -1)
        message(FATAL_ERROR "Secret leaked into report: ${needle}")
    endif()
endfunction()

expect_contains("${dir_json}" "\"masked_value\"")
expect_contains("${dir_json}" "\"factors\"")
expect_contains("${dir_json}" "\"evidence\"")
expect_contains("${dir_json}" "Sh**")
expect_contains("${archive_json}" "AK****************00")
expect_contains("${nested_text}" "Embedded Credential Index")

# Full secrets must never appear while masking is enabled (the default).
expect_absent("${dir_json}" "ShippedDefaultPwd2026")
expect_absent("${dir_json}" "Pr1vat3DBPwd")
expect_absent("${dir_json}" "AKIAIOSFODNN7FAKE0001")
expect_absent("${archive_json}" "wJalrXUtnFEMIK7MDENGbPxRfiCY0000000000ab")

# With --reveal the full value is emitted explicitly.
execute_process(
    COMMAND "${TEST_BINARY}" --reveal --format json -o
            "${WORK_DIR}/revealed.json" "${WORK_DIR}/fixture"
    RESULT_VARIABLE result)
if(NOT result EQUAL 0)
    message(FATAL_ERROR "CLI failed with --reveal")
endif()
file(READ "${WORK_DIR}/revealed.json" revealed_json)
expect_contains("${revealed_json}" "ShippedDefaultPwd2026")
expect_contains("${revealed_json}" "\"masked\": false")

message(STATUS "CLI end-to-end checks passed")
