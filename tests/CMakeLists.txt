add_executable(unit_tests unit_tests.cpp)
target_link_libraries(unit_tests PRIVATE fwperm_core)
add_test(NAME unit_tests COMMAND unit_tests)

add_test(
    NAME integration
    COMMAND ${CMAKE_CURRENT_SOURCE_DIR}/integration.sh
            $<TARGET_FILE:fwperm>
            ${CMAKE_CURRENT_SOURCE_DIR}
            ${CMAKE_CURRENT_BINARY_DIR})
set_tests_properties(integration PROPERTIES
    ENVIRONMENT "PATH=$ENV{PATH}")
