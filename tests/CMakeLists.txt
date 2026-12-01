add_executable(fwcidx_tests
    test_framework.cpp
    test_masking.cpp
    test_scoring.cpp
    test_detector.cpp
    test_report.cpp
    test_scanner.cpp)

target_include_directories(fwcidx_tests PRIVATE
    ${CMAKE_CURRENT_SOURCE_DIR})
target_link_libraries(fwcidx_tests PRIVATE fwcidx_core)

add_test(NAME fwcidx_unit_tests COMMAND fwcidx_tests)

add_test(
    NAME fwcidx_cli_end_to_end
    COMMAND ${CMAKE_COMMAND}
        -DTEST_BINARY=$<TARGET_FILE:firmware-credential-index>
        -DFIXTURE_DIR=${CMAKE_CURRENT_SOURCE_DIR}/fixtures
        -DWORK_DIR=${CMAKE_CURRENT_BINARY_DIR}/e2e
        -P ${CMAKE_CURRENT_SOURCE_DIR}/cli_end_to_end.cmake)
