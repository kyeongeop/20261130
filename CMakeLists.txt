cmake_minimum_required(VERSION 3.20)
project(bootchain CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

if(NOT CMAKE_BUILD_TYPE)
  set(CMAKE_BUILD_TYPE Release)
endif()

add_compile_options(-Wall -Wextra -Wpedantic)

# libarchive: only the system runtime library is required. When the
# development headers are absent we fall back to the in-repo minimal
# declarations in third_party/libarchive_min.h (see src/archive_api.hpp).
find_library(ARCHIVE_LIBRARY
  NAMES archive libarchive.so.13 libarchive.so
  PATHS /usr/lib /usr/lib/x86_64-linux-gnu /lib /lib/x86_64-linux-gnu
)
if(NOT ARCHIVE_LIBRARY)
  message(FATAL_ERROR "libarchive runtime library not found on this system")
endif()
message(STATUS "Using libarchive: ${ARCHIVE_LIBRARY}")

add_executable(bootchain
  src/main.cpp
  src/rootfs.cpp
  src/shell.cpp
  src/inittab.cpp
  src/rcscan.cpp
  src/config.cpp
  src/render.cpp
)
target_include_directories(bootchain PRIVATE src third_party)
target_link_libraries(bootchain PRIVATE ${ARCHIVE_LIBRARY})

enable_testing()
add_test(
  NAME bootchain_fixture
  COMMAND ${CMAKE_COMMAND}
    -DBOOTCHAIN=$<TARGET_FILE:bootchain>
    -DFIXTURE=${CMAKE_SOURCE_DIR}/tests/fixture_rootfs
    -P ${CMAKE_SOURCE_DIR}/tests/run_fixture.cmake
)
