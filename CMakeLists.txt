cmake_minimum_required(VERSION 3.20)

project(firmware_credential_index
    VERSION 0.1.0
    DESCRIPTION "Embedded credential index for the firmware inventory and release system"
    LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

if(NOT CMAKE_BUILD_TYPE AND NOT CMAKE_CONFIGURATION_TYPES)
    set(CMAKE_BUILD_TYPE Release CACHE STRING "Build type" FORCE)
endif()

add_compile_options(-Wall -Wextra -Wpedantic)

# ---------------------------------------------------------------------------
# libarchive: prefer pkg-config, then explicit search (LIBARCHIVE_ROOT cache
# variable or environment variable allows a locally extracted development
# prefix without installing system packages).
# ---------------------------------------------------------------------------
find_package(PkgConfig QUIET)
if(PkgConfig_FOUND)
    pkg_check_modules(PC_LIBARCHIVE QUIET libarchive)
endif()

find_path(LIBARCHIVE_INCLUDE_DIR
    NAMES archive.h
    HINTS
        ${LIBARCHIVE_ROOT}
        $ENV{LIBARCHIVE_ROOT}
        ${PC_LIBARCHIVE_INCLUDE_DIRS}
    PATH_SUFFIXES include)

find_library(LIBARCHIVE_LIBRARY
    NAMES archive libarchive
    HINTS
        ${LIBARCHIVE_ROOT}
        $ENV{LIBARCHIVE_ROOT}
        ${PC_LIBARCHIVE_LIBRARY_DIRS}
    PATH_SUFFIXES lib lib64 lib/x86_64-linux-gnu)

if(NOT LIBARCHIVE_INCLUDE_DIR OR NOT LIBARCHIVE_LIBRARY)
    message(FATAL_ERROR
        "libarchive not found. Install libarchive-dev or point LIBARCHIVE_ROOT "
        "to a prefix containing include/archive.h and lib/libarchive.")
endif()

add_library(LibArchive::LibArchive UNKNOWN IMPORTED)
set_target_properties(LibArchive::LibArchive PROPERTIES
    IMPORTED_LOCATION "${LIBARCHIVE_LIBRARY}"
    INTERFACE_INCLUDE_DIRECTORIES "${LIBARCHIVE_INCLUDE_DIR}")
message(STATUS "Using libarchive headers: ${LIBARCHIVE_INCLUDE_DIR}")
message(STATUS "Using libarchive library: ${LIBARCHIVE_LIBRARY}")

# ---------------------------------------------------------------------------
# Core library
# ---------------------------------------------------------------------------
add_library(fwcidx_core STATIC
    src/hashing.cpp
    src/masking.cpp
    src/scoring.cpp
    src/detector.cpp
    src/archive_reader.cpp
    src/scanner.cpp
    src/report.cpp)

target_include_directories(fwcidx_core PUBLIC
    $<BUILD_INTERFACE:${CMAKE_CURRENT_SOURCE_DIR}/include>)
target_link_libraries(fwcidx_core PUBLIC LibArchive::LibArchive)

add_executable(firmware-credential-index src/main.cpp)
target_link_libraries(firmware-credential-index PRIVATE fwcidx_core)

include(CTest)
if(BUILD_TESTING)
    add_subdirectory(tests)
endif()
