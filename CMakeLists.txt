cmake_minimum_required(VERSION 3.20)
project(fwcompare VERSION 1.0.0 LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

if(NOT CMAKE_BUILD_TYPE)
  set(CMAKE_BUILD_TYPE Release)
endif()

add_compile_options(-Wall -Wextra -Wpedantic)

# libarchive: prefer the system dev package; fall back to the runtime
# shared library plus the in-repo minimal declarations in third_party/.
find_path(LIBARCHIVE_INCLUDE_DIR archive.h)
find_library(LIBARCHIVE_LIBRARY NAMES archive libarchive.so.13)

if(NOT LIBARCHIVE_LIBRARY)
  message(FATAL_ERROR "libarchive runtime library not found on this system")
endif()

add_executable(fwcompare
  src/main.cpp
  src/json.cpp
  src/version.cpp
  src/component.cpp
  src/firmware.cpp
  src/archive_reader.cpp
  src/extract_manifest.cpp
  src/extract_packages.cpp
  src/extract_binary.cpp
  src/compare.cpp
)

target_include_directories(fwcompare PRIVATE src)
if(LIBARCHIVE_INCLUDE_DIR)
  target_include_directories(fwcompare SYSTEM PRIVATE ${LIBARCHIVE_INCLUDE_DIR})
  target_compile_definitions(fwcompare PRIVATE FW_HAVE_SYSTEM_ARCHIVE_H=1)
else()
  message(STATUS "archive.h not found; using in-repo minimal declarations")
  target_include_directories(fwcompare SYSTEM PRIVATE third_party)
endif()
target_link_libraries(fwcompare PRIVATE ${LIBARCHIVE_LIBRARY})

enable_testing()
add_executable(version_test tests/version_test.cpp src/version.cpp)
target_include_directories(version_test PRIVATE src)
add_test(NAME version COMMAND version_test)

add_test(
  NAME end_to_end
  COMMAND ${CMAKE_COMMAND}
    -DFWCOMPARE=$<TARGET_FILE:fwcompare>
    -DWORK=${CMAKE_BINARY_DIR}/test-work
    -DSRC=${CMAKE_SOURCE_DIR}/tests
    -P ${CMAKE_SOURCE_DIR}/tests/end_to_end.cmake
)
