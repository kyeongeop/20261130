cmake_minimum_required(VERSION 3.20)

project(firmware_inventory LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

if(NOT CMAKE_BUILD_TYPE AND NOT CMAKE_CONFIGURATION_TYPES)
  set(CMAKE_BUILD_TYPE Release CACHE STRING "Build type" FORCE)
endif()

option(FWCTL_USE_STATIC_LIBARCHIVE "Link libarchive statically if available" OFF)

# --- libarchive -------------------------------------------------------------
# Only libarchive is required beyond the system C++ runtime. A non-system
# prefix (e.g. a locally unpacked -dev package) can be supplied through
# LIBARCHIVE_PREFIX or the standard CMAKE_PREFIX_PATH.
find_library(LIBARCHIVE_LIBRARY
  NAMES archive libarchive
  HINTS ${LIBARCHIVE_PREFIX} ENV LIBARCHIVE_PREFIX
  PATH_SUFFIXES lib lib/x86_64-linux-gnu
)
find_path(LIBARCHIVE_INCLUDE_DIR
  NAMES archive.h
  HINTS ${LIBARCHIVE_PREFIX} ENV LIBARCHIVE_PREFIX
  PATH_SUFFIXES include
)
if(NOT LIBARCHIVE_LIBRARY OR NOT LIBARCHIVE_INCLUDE_DIR)
  message(FATAL_ERROR
    "libarchive not found. Install libarchive-dev, or pass "
    "-DLIBARCHIVE_PREFIX=/path/to/prefix (containing include/ and lib/).")
endif()

add_library(libarchive::libarchive UNKNOWN IMPORTED)
set_target_properties(libarchive::libarchive PROPERTIES
  IMPORTED_LOCATION "${LIBARCHIVE_LIBRARY}"
  INTERFACE_INCLUDE_DIRECTORIES "${LIBARCHIVE_INCLUDE_DIR}"
)

# --- core library -----------------------------------------------------------
add_library(fwctl_core STATIC
  src/common.cpp
  src/log.cpp
  src/sha256.cpp
  src/json.cpp
  src/probe.cpp
  src/archive_reader.cpp
  src/evidence.cpp
  src/ingest.cpp
)
target_include_directories(fwctl_core PUBLIC ${CMAKE_CURRENT_SOURCE_DIR}/src)
target_link_libraries(fwctl_core PUBLIC libarchive::libarchive)
target_compile_options(fwctl_core PRIVATE -Wall -Wextra -Wpedantic)

# --- CLI --------------------------------------------------------------------
add_executable(fwctl src/main.cpp)
target_link_libraries(fwctl PRIVATE fwctl_core)
target_compile_options(fwctl PRIVATE -Wall -Wextra -Wpedantic)

enable_testing()
add_subdirectory(tests)
