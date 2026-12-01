cmake_minimum_required(VERSION 3.20)

project(fuzzlab_corpus
    VERSION 1.0.0
    DESCRIPTION "Content-addressed corpus manager for local libFuzzer labs"
    LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

option(FUZZLAB_ENABLE_SANITIZERS
    "Build with AddressSanitizer and UndefinedBehaviorSanitizer" ON)
option(FUZZLAB_BUILD_FUZZER "Build the libFuzzer harness" ON)

add_library(fuzzlab_sanitizers INTERFACE)
if(FUZZLAB_ENABLE_SANITIZERS)
    target_compile_options(fuzzlab_sanitizers INTERFACE
        -fsanitize=address,undefined
        -fno-omit-frame-pointer)
    target_link_options(fuzzlab_sanitizers INTERFACE
        -fsanitize=address,undefined)
endif()

add_library(fuzzlab_core
    src/corpus_store.cpp
    src/sha256.cpp
    src/time_utils.cpp)
target_include_directories(fuzzlab_core PUBLIC include)
target_link_libraries(fuzzlab_core PUBLIC fuzzlab_sanitizers)
target_compile_options(fuzzlab_core PRIVATE -Wall -Wextra -Wpedantic)

add_executable(fuzzlab src/main.cpp)
target_link_libraries(fuzzlab PRIVATE fuzzlab_core)
target_compile_options(fuzzlab PRIVATE -Wall -Wextra -Wpedantic)

include(CTest)
if(BUILD_TESTING)
    add_executable(fuzzlab_tests tests/test_corpus.cpp)
    target_link_libraries(fuzzlab_tests PRIVATE fuzzlab_core)
    target_compile_options(fuzzlab_tests PRIVATE -Wall -Wextra -Wpedantic)
    add_test(NAME fuzzlab_tests COMMAND fuzzlab_tests)
    if(UNIX)
        add_test(
            NAME fuzzlab_cli
            COMMAND bash ${CMAKE_CURRENT_SOURCE_DIR}/tests/cli_test.sh
                    $<TARGET_FILE:fuzzlab>)
    endif()
endif()

if(FUZZLAB_BUILD_FUZZER)
    include(CheckCXXCompilerFlag)
    check_cxx_compiler_flag("-fsanitize=fuzzer" FUZZLAB_HAS_LIBFUZZER)

    add_executable(fuzzlab_fuzzer fuzz/corpus_fuzzer.cpp)
    target_link_libraries(fuzzlab_fuzzer PRIVATE fuzzlab_core)
    target_compile_options(fuzzlab_fuzzer PRIVATE -Wall -Wextra -Wpedantic)

    if(FUZZLAB_HAS_LIBFUZZER)
        target_compile_options(fuzzlab_fuzzer PRIVATE
            -fsanitize=fuzzer,address,undefined
            -fno-omit-frame-pointer)
        target_link_options(fuzzlab_fuzzer PRIVATE
            -fsanitize=fuzzer,address,undefined)
    else()
        message(STATUS
            "Compiler has no libFuzzer runtime; building the deterministic "
            "stdin/file harness instead")
        target_compile_definitions(fuzzlab_fuzzer PRIVATE
            FUZZLAB_STANDALONE_FUZZER=1)
    endif()
endif()

install(TARGETS fuzzlab RUNTIME DESTINATION bin)
