cmake_minimum_required(VERSION 3.20)

project(fw_audit_report
    VERSION 1.0.0
    DESCRIPTION "Firmware inventory audit report publisher"
    LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

option(FWAUDIT_BUILD_TESTS "Build the fw-audit-report tests" ON)

# libarchive is the only external library.  Some distributions ship only the
# runtime package; prefer the development discovery result, then fall back to
# the shared object and the small ABI declarations in src/archive_compat.hpp.
find_package(LibArchive QUIET)
if(TARGET LibArchive::LibArchive)
    set(FWAUDIT_ARCHIVE_TARGET LibArchive::LibArchive)
    set(FWAUDIT_HAVE_ARCHIVE_HEADER TRUE)
else()
    find_path(FWAUDIT_ARCHIVE_INCLUDE_DIR
        NAMES archive.h
        PATHS /usr/include /usr/local/include)
    find_file(FWAUDIT_ARCHIVE_LIBRARY
        NAMES libarchive.so libarchive.so.13 libarchive.dylib libarchive.a
        PATHS /usr/lib /usr/local/lib /usr/lib64 /lib /lib64
              /usr/lib/x86_64-linux-gnu /lib/x86_64-linux-gnu
              /usr/lib/aarch64-linux-gnu /lib/aarch64-linux-gnu)
    if(NOT FWAUDIT_ARCHIVE_LIBRARY)
        find_library(FWAUDIT_ARCHIVE_LIBRARY NAMES archive libarchive)
    endif()
    if(NOT FWAUDIT_ARCHIVE_LIBRARY)
        message(FATAL_ERROR "libarchive runtime library was not found")
    endif()
endif()

add_library(fwaudit
    src/json.cpp
    src/json_parse.cpp
    src/json_write.cpp
    src/sha256.cpp
    src/image_utils.cpp
    src/archive_scan.cpp
    src/inventory.cpp
    src/image_scan.cpp
    src/report_input.cpp
    src/report_merge.cpp
    src/report_json.cpp
    src/report_markdown.cpp
    src/publisher_io.cpp
    src/publisher.cpp
    src/publisher_query.cpp)
add_library(fwaudit::fwaudit ALIAS fwaudit)

target_include_directories(fwaudit
    PUBLIC
        ${CMAKE_CURRENT_SOURCE_DIR}/include
    PRIVATE
        ${CMAKE_CURRENT_SOURCE_DIR}/src)

if(FWAUDIT_ARCHIVE_TARGET)
    target_link_libraries(fwaudit PRIVATE ${FWAUDIT_ARCHIVE_TARGET})
    if(FWAUDIT_HAVE_ARCHIVE_HEADER)
        target_compile_definitions(fwaudit PRIVATE FWAUDIT_SYSTEM_ARCHIVE_HEADER)
    endif()
else()
    if(FWAUDIT_ARCHIVE_INCLUDE_DIR)
        target_include_directories(fwaudit PRIVATE ${FWAUDIT_ARCHIVE_INCLUDE_DIR})
        target_compile_definitions(fwaudit PRIVATE FWAUDIT_SYSTEM_ARCHIVE_HEADER)
    endif()
    target_link_libraries(fwaudit PRIVATE ${FWAUDIT_ARCHIVE_LIBRARY})
endif()

if(CMAKE_CXX_COMPILER_ID MATCHES "GNU|Clang")
    target_compile_options(fwaudit PRIVATE -Wall -Wextra -Wpedantic)
endif()

add_executable(fw-audit-report src/main.cpp)
target_link_libraries(fw-audit-report PRIVATE fwaudit::fwaudit)

install(TARGETS fw-audit-report RUNTIME DESTINATION bin)

if(FWAUDIT_BUILD_TESTS)
    enable_testing()
    add_executable(fwaudit_unit_tests tests/unit_tests.cpp)
    target_link_libraries(fwaudit_unit_tests PRIVATE fwaudit::fwaudit)
    add_test(NAME fwaudit-unit COMMAND fwaudit_unit_tests)

    add_test(NAME fwaudit-integration
        COMMAND ${CMAKE_CURRENT_SOURCE_DIR}/tests/integration.sh
                $<TARGET_FILE:fw-audit-report>
                ${CMAKE_CURRENT_BINARY_DIR}/integration-work)
endif()
