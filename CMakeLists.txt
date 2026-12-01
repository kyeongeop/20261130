cmake_minimum_required(VERSION 3.20)

project(fuzzlab_result_compare VERSION 1.0.0 LANGUAGES CXX)

option(FUZZLAB_ENABLE_SANITIZERS "Build with AddressSanitizer and UndefinedBehaviorSanitizer" ON)
option(FUZZLAB_BUILD_FUZZER "Build a libFuzzer target or the replay fallback" ON)
option(FUZZLAB_BUILD_TESTS "Build the unit tests" ON)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

add_library(fuzzlab_core
    src/json.cpp
    src/model.cpp
    src/compare.cpp
    src/report.cpp
)
target_include_directories(fuzzlab_core PUBLIC include)

add_executable(fuzzlab-compare src/main.cpp)
target_link_libraries(fuzzlab-compare PRIVATE fuzzlab_core)
target_compile_options(fuzzlab-compare PRIVATE -Wall -Wextra -Wpedantic)

if(MSVC)
    target_compile_options(fuzzlab_core PRIVATE /W4 /permissive-)
else()
    target_compile_options(fuzzlab_core PRIVATE
        -Wall -Wextra -Wpedantic -Wconversion -Wshadow
    )
endif()

if(FUZZLAB_ENABLE_SANITIZERS AND NOT MSVC)
    set(FUZZLAB_SANITIZER_FLAGS -fsanitize=address,undefined -fno-omit-frame-pointer)
    foreach(target fuzzlab_core fuzzlab-compare)
        target_compile_options(${target} PRIVATE ${FUZZLAB_SANITIZER_FLAGS})
        target_link_options(${target} PRIVATE ${FUZZLAB_SANITIZER_FLAGS})
    endforeach()
    message(STATUS "FuzzLab: ASan and UBSan enabled")
endif()

if(FUZZLAB_BUILD_FUZZER)
    if(CMAKE_CXX_COMPILER_ID MATCHES "Clang")
        if(FUZZLAB_ENABLE_SANITIZERS)
            set(FUZZLAB_LIBFUZZER_FLAGS -fsanitize=fuzzer,address,undefined
                -fno-omit-frame-pointer)
        else()
            set(FUZZLAB_LIBFUZZER_FLAGS -fsanitize=fuzzer)
        endif()
        add_executable(fuzzlab-fuzz fuzz/fuzz_target.cpp)
        target_link_libraries(fuzzlab-fuzz PRIVATE fuzzlab_core)
        target_compile_options(fuzzlab-fuzz PRIVATE
            ${FUZZLAB_LIBFUZZER_FLAGS} -Wall -Wextra -Wpedantic
        )
        target_link_options(fuzzlab-fuzz PRIVATE ${FUZZLAB_LIBFUZZER_FLAGS})
        message(STATUS "FuzzLab: libFuzzer target enabled")
    else()
        add_executable(fuzzlab-replay fuzz/fuzz_target.cpp fuzz/replay_main.cpp)
        target_link_libraries(fuzzlab-replay PRIVATE fuzzlab_core)
        target_compile_options(fuzzlab-replay PRIVATE
            ${FUZZLAB_SANITIZER_FLAGS} -Wall -Wextra -Wpedantic
        )
        target_link_options(fuzzlab-replay PRIVATE ${FUZZLAB_SANITIZER_FLAGS})
        if(FUZZLAB_ENABLE_SANITIZERS)
            message(STATUS "FuzzLab: Clang not found; building sanitizer replay harness")
        else()
            message(STATUS "FuzzLab: Clang not found; building replay harness")
        endif()
    endif()
endif()

include(CTest)
if(BUILD_TESTING AND FUZZLAB_BUILD_TESTS)
    add_executable(fuzzlab-tests tests/test_main.cpp)
    target_link_libraries(fuzzlab-tests PRIVATE fuzzlab_core)
    target_compile_options(fuzzlab-tests PRIVATE
        ${FUZZLAB_SANITIZER_FLAGS} -Wall -Wextra -Wpedantic
    )
    target_link_options(fuzzlab-tests PRIVATE ${FUZZLAB_SANITIZER_FLAGS})
    add_test(NAME fuzzlab.unit COMMAND fuzzlab-tests)

    add_test(
        NAME fuzzlab.cli.compare
        COMMAND fuzzlab-compare
                --baseline ${CMAKE_CURRENT_SOURCE_DIR}/examples/results/v1.json
                --current ${CMAKE_CURRENT_SOURCE_DIR}/examples/results/v2.json
                --format json
    )
    set_tests_properties(fuzzlab.cli.compare PROPERTIES
        PASS_REGULAR_EXPRESSION "\"schema\": \"fuzzlab.result-comparison.v1\""
    )

    if(TARGET fuzzlab-replay)
        add_test(
            NAME fuzzlab.fuzz.replay
            COMMAND fuzzlab-replay
                    ${CMAKE_CURRENT_SOURCE_DIR}/fuzz/corpus/two-rounds.txt
        )
    elseif(TARGET fuzzlab-fuzz)
        add_test(
            NAME fuzzlab.fuzz.smoke
            COMMAND fuzzlab-fuzz
                    ${CMAKE_CURRENT_SOURCE_DIR}/fuzz/corpus
                    -runs=20
        )
    endif()
endif()
