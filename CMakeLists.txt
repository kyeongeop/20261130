cmake_minimum_required(VERSION 3.20)

project(fwimage_index VERSION 1.0.0 LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

find_package(LibArchive REQUIRED)

add_library(fwindex_core
    src/bytes.cpp
    src/formats.cpp
    src/indexer.cpp
    src/json.cpp
)

target_include_directories(fwindex_core
    PUBLIC
        ${CMAKE_CURRENT_SOURCE_DIR}/include
)

if(TARGET LibArchive::LibArchive)
    target_link_libraries(fwindex_core PUBLIC LibArchive::LibArchive)
else()
    target_link_libraries(fwindex_core PUBLIC ${LibArchive_LIBRARIES})
    target_include_directories(fwindex_core PRIVATE ${LibArchive_INCLUDE_DIRS})
endif()

target_compile_options(fwindex_core PRIVATE -Wall -Wextra -Wpedantic)

add_executable(fwimage-index src/main.cpp)
target_link_libraries(fwimage-index PRIVATE fwindex_core)

add_executable(fwindex src/main.cpp)
target_link_libraries(fwindex PRIVATE fwindex_core)

enable_testing()

add_executable(fwindex_tests
    tests/test_main.cpp
)
target_link_libraries(fwindex_tests PRIVATE fwindex_core)
target_include_directories(fwindex_tests PRIVATE ${CMAKE_CURRENT_SOURCE_DIR}/include)

add_test(NAME fwindex_tests COMMAND fwindex_tests)
