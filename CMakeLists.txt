cmake_minimum_required(VERSION 3.20)
project(fwperm LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

if(NOT CMAKE_BUILD_TYPE)
    set(CMAKE_BUILD_TYPE Release)
endif()

option(FWPERM_WERROR "Treat compiler warnings as errors" OFF)

find_package(PkgConfig QUIET)
set(LibArchive_FOUND FALSE)

if(PkgConfig_FOUND)
    pkg_check_modules(LIBARCHIVE IMPORTED_TARGET libarchive)
    if(LIBARCHIVE_FOUND)
        set(LibArchive_FOUND TRUE)
    endif()
endif()

if(NOT LibArchive_FOUND)
    find_path(LibArchive_INCLUDE_DIR archive.h)
    find_library(LibArchive_LIBRARY NAMES archive libarchive)
    if(LibArchive_INCLUDE_DIR AND LibArchive_LIBRARY)
        set(LibArchive_FOUND TRUE)
    endif()
endif()

if(NOT LibArchive_FOUND)
    if(NOT FWPERM_LIBARCHIVE_ROOT AND DEFINED ENV{FWPERM_LIBARCHIVE_ROOT})
        set(FWPERM_LIBARCHIVE_ROOT "$ENV{FWPERM_LIBARCHIVE_ROOT}")
    endif()
endif()

if(NOT LibArchive_FOUND AND FWPERM_LIBARCHIVE_ROOT)
    message(STATUS "Falling back to FWPERM_LIBARCHIVE_ROOT=${FWPERM_LIBARCHIVE_ROOT}")
    unset(LibArchive_INCLUDE_DIR CACHE)
    unset(LibArchive_LIBRARY CACHE)
    set(LibArchive_INCLUDE_DIR "${FWPERM_LIBARCHIVE_ROOT}/include"
        CACHE PATH "libarchive include directory")
    find_library(LibArchive_LIBRARY
        NAMES archive libarchive
        PATHS "${FWPERM_LIBARCHIVE_ROOT}/lib"
              "${FWPERM_LIBARCHIVE_ROOT}/lib/x86_64-linux-gnu"
        NO_DEFAULT_PATH)
    if(LibArchive_INCLUDE_DIR AND LibArchive_LIBRARY)
        set(LibArchive_FOUND TRUE)
    endif()
endif()

if(NOT LibArchive_FOUND)
    message(FATAL_ERROR
        "libarchive not found. Install libarchive-dev, or export "
        "FWPERM_LIBARCHIVE_ROOT pointing at a prefix containing include/archive.h")
endif()

message(STATUS "libarchive include: ${LibArchive_INCLUDE_DIR}")
message(STATUS "libarchive library: ${LibArchive_LIBRARY}")

add_library(fwperm_core STATIC
    src/types.cpp
    src/json.cpp
    src/string_util.cpp
    src/store.cpp
    src/scanner.cpp
    src/filter.cpp
    src/offset.cpp
    src/cli.cpp
)
target_include_directories(fwperm_core PUBLIC
    ${CMAKE_CURRENT_SOURCE_DIR}/include
    ${LibArchive_INCLUDE_DIR})
target_compile_options(fwperm_core PRIVATE -Wall -Wextra)
if(FWPERM_WERROR)
    target_compile_options(fwperm_core PRIVATE -Werror)
endif()

if(TARGET PkgConfig::LIBARCHIVE)
    target_link_libraries(fwperm_core PUBLIC PkgConfig::LIBARCHIVE)
else()
    target_link_libraries(fwperm_core PUBLIC ${LibArchive_LIBRARY})
endif()

add_executable(fwperm src/main.cpp)
target_link_libraries(fwperm PRIVATE fwperm_core)

enable_testing()
add_subdirectory(tests)
