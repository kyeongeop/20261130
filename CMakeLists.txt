cmake_minimum_required(VERSION 3.20)

project(fuzz_evidence LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

option(FUZZ_EVIDENCE_ENABLE_SANITIZERS
       "Build with AddressSanitizer and UndefinedBehaviorSanitizer" ON)
option(FUZZ_EVIDENCE_BUILD_TESTING "Build the unit tests" ON)

add_library(fuzz_evidence_core STATIC
    src/evidence.cpp
    src/sha256.cpp
)
target_include_directories(fuzz_evidence_core
    PUBLIC ${CMAKE_CURRENT_SOURCE_DIR}/include
)
target_compile_options(fuzz_evidence_core
    PRIVATE -Wall -Wextra -Wpedantic -Wconversion
)

add_executable(fuzz-evidence src/main.cpp)
target_link_libraries(fuzz-evidence PRIVATE fuzz_evidence_core)
target_compile_options(fuzz-evidence
    PRIVATE -Wall -Wextra -Wpedantic -Wconversion
)

# libFuzzer ships with Clang. With other compilers the same harness is
# built as a single-input replay program so sanitizer coverage still works.
add_executable(fuzz_target fuzz/fuzz_target.cpp)
target_compile_options(fuzz_target
    PRIVATE -Wall -Wextra -Wpedantic -Wconversion
)
if(CMAKE_CXX_COMPILER_ID MATCHES "Clang")
    target_compile_definitions(fuzz_target
        PRIVATE FUZZ_TARGET_LIBFUZZER=1
    )
    target_compile_options(fuzz_target
        PRIVATE -fsanitize=fuzzer,address,undefined -fno-omit-frame-pointer
    )
    target_link_options(fuzz_target
        PRIVATE -fsanitize=fuzzer,address,undefined
    )
else()
    target_compile_options(fuzz_target
        PRIVATE -fsanitize=address,undefined -fno-omit-frame-pointer
    )
    target_link_options(fuzz_target
        PRIVATE -fsanitize=address,undefined
    )
endif()

if(FUZZ_EVIDENCE_ENABLE_SANITIZERS)
    foreach(sanitized_target fuzz_evidence_core fuzz-evidence)
        target_compile_options(${sanitized_target}
            PRIVATE -fsanitize=address,undefined -fno-omit-frame-pointer
        )
        target_link_options(${sanitized_target}
            PRIVATE -fsanitize=address,undefined
        )
    endforeach()
    # Objects in the static archive are instrumented; propagate the
    # sanitizer runtime to every consumer that links the archive.
    target_compile_options(fuzz_evidence_core
        INTERFACE -fsanitize=address,undefined
    )
    target_link_options(fuzz_evidence_core
        INTERFACE -fsanitize=address,undefined
    )
endif()

if(FUZZ_EVIDENCE_BUILD_TESTING)
    enable_testing()
    add_subdirectory(tests)
endif()
