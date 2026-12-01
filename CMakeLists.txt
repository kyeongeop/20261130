cmake_minimum_required(VERSION 3.20)

project(fuzz_min_lab LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

if(NOT CMAKE_CXX_COMPILER_ID MATCHES "Clang")
    message(FATAL_ERROR
        "This lab requires Clang because the fuzz target uses libFuzzer. "
        "Configure with -DCMAKE_CXX_COMPILER=<clang++>.")
endif()

set(LAB_SANITIZERS "address,undefined")
set(LAB_SANITIZER_FLAGS
    -fsanitize=${LAB_SANITIZERS}
    -fno-sanitize-recover=all
    -fno-omit-frame-pointer
    -g)

add_library(lab_parser STATIC src/parser.cpp)
target_include_directories(lab_parser PUBLIC ${CMAKE_CURRENT_SOURCE_DIR}/src)
target_compile_options(lab_parser PRIVATE ${LAB_SANITIZER_FLAGS})

add_executable(replay src/replay_main.cpp)
target_link_libraries(replay PRIVATE lab_parser)
target_compile_options(replay PRIVATE ${LAB_SANITIZER_FLAGS})
target_link_options(replay PRIVATE -fsanitize=${LAB_SANITIZERS})

add_executable(fuzz_target src/fuzz_target.cpp)
target_link_libraries(fuzz_target PRIVATE lab_parser)
target_compile_options(fuzz_target PRIVATE
    -fsanitize=fuzzer,${LAB_SANITIZERS}
    -fno-sanitize-recover=all
    -fno-omit-frame-pointer
    -g)
target_link_options(fuzz_target PRIVATE
    -fsanitize=fuzzer,${LAB_SANITIZERS})

add_executable(crash_minimize src/minimizer.cpp)
target_compile_options(crash_minimize PRIVATE -Wall -Wextra -Wpedantic)

enable_testing()
add_test(
    NAME smoke_minimize
    COMMAND ${CMAKE_CURRENT_SOURCE_DIR}/tests/smoke_test.sh
            $<TARGET_FILE:replay>
            $<TARGET_FILE:crash_minimize>
            ${CMAKE_CURRENT_SOURCE_DIR}/tests)
add_test(
    NAME nondeterminism_is_marked
    COMMAND ${CMAKE_CURRENT_SOURCE_DIR}/tests/nondeterminism_test.sh
            $<TARGET_FILE:crash_minimize>
            ${CMAKE_CURRENT_SOURCE_DIR}/tests)
