cmake_minimum_required(VERSION 3.20)

project(firmware_signature_verifier VERSION 1.0.0 LANGUAGES CXX)

include(GNUInstallDirs)
include(CTest)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

find_program(OPENSSL_EXECUTABLE NAMES openssl REQUIRED)
message(STATUS "OpenSSL CLI: ${OPENSSL_EXECUTABLE}")

# Prefer the installed libarchive development package. Some minimal images only
# ship the runtime; a small declaration-only compatibility header keeps the
# verifier buildable there without bundling third-party implementation code.
find_path(LIBARCHIVE_INCLUDE_DIR NAMES archive.h)
find_library(LIBARCHIVE_LIBRARY NAMES archive)

if(NOT LIBARCHIVE_INCLUDE_DIR)
  set(LIBARCHIVE_INCLUDE_DIR "${CMAKE_CURRENT_SOURCE_DIR}/src/compat")
  message(STATUS "libarchive headers not found; using ABI compatibility headers")
endif()

if(NOT LIBARCHIVE_LIBRARY)
  find_file(LIBARCHIVE_LIBRARY
    NAMES libarchive.so.13 libarchive.so.19 libarchive.dylib
    PATHS /usr/lib/x86_64-linux-gnu /usr/lib/aarch64-linux-gnu
          /lib/x86_64-linux-gnu /lib/aarch64-linux-gnu
          /usr/lib /usr/lib64 /lib /lib64 /usr/local/lib
          /usr/local/lib64 /opt/homebrew/lib
  )
endif()

if(NOT LIBARCHIVE_LIBRARY)
  message(FATAL_ERROR "libarchive runtime library was not found")
endif()
message(STATUS "libarchive: ${LIBARCHIVE_LIBRARY}")

add_library(firmware_verifier
  src/archive_reader.cpp
  src/cms.cpp
  src/cms_parse.cpp
  src/json.cpp
  src/manifest.cpp
  src/process.cpp
  src/report_html.cpp
  src/report_json.cpp
  src/report_terminal.cpp
  src/sha256.cpp
  src/time_utils.cpp
  src/verifier.cpp
)
add_library(firmware_verifier::firmware_verifier ALIAS firmware_verifier)

target_include_directories(firmware_verifier
  PUBLIC
    $<BUILD_INTERFACE:${CMAKE_CURRENT_SOURCE_DIR}/include>
    $<INSTALL_INTERFACE:${CMAKE_INSTALL_INCLUDEDIR}>
  PRIVATE
    ${CMAKE_CURRENT_SOURCE_DIR}/src
    ${LIBARCHIVE_INCLUDE_DIR}
)

target_link_libraries(firmware_verifier PRIVATE "${LIBARCHIVE_LIBRARY}")
target_compile_definitions(firmware_verifier PRIVATE
  FW_OPENSSL_EXECUTABLE="${OPENSSL_EXECUTABLE}"
)
target_compile_options(firmware_verifier PRIVATE
  $<$<CXX_COMPILER_ID:GNU,Clang>:-Wall -Wextra -Wpedantic -Wconversion>
)

add_executable(firmware-verify src/main.cpp)
target_link_libraries(firmware-verify PRIVATE firmware_verifier)
target_compile_definitions(firmware-verify PRIVATE
  FW_VERSION="${PROJECT_VERSION}"
)
target_compile_options(firmware-verify PRIVATE
  $<$<CXX_COMPILER_ID:GNU,Clang>:-Wall -Wextra -Wpedantic>
)

install(TARGETS firmware_verifier firmware-verify
  RUNTIME DESTINATION ${CMAKE_INSTALL_BINDIR}
  ARCHIVE DESTINATION ${CMAKE_INSTALL_LIBDIR}
)
install(DIRECTORY include/ DESTINATION ${CMAKE_INSTALL_INCLUDEDIR})

if(BUILD_TESTING)
  add_executable(sha256_test tests/sha256_test.cpp)
  target_include_directories(sha256_test PRIVATE src)
  target_link_libraries(sha256_test PRIVATE firmware_verifier)
  add_test(NAME sha256_vectors COMMAND sha256_test)

  add_test(
    NAME firmware_verifier_integration
    COMMAND bash "${CMAKE_CURRENT_SOURCE_DIR}/tests/integration.sh"
            "$<TARGET_FILE:firmware-verify>"
            "${CMAKE_CURRENT_BINARY_DIR}/integration-work"
  )
endif()
