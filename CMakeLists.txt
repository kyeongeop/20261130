cmake_minimum_required(VERSION 3.20)

project(fuzzlab
  VERSION 0.1.0
  DESCRIPTION "Deterministic libFuzzer replay laboratory"
  LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

option(FUZZLAB_BUILD_FUZZER "Build the libFuzzer target when Clang is available" ON)
option(FUZZLAB_ENABLE_SANITIZERS "Build project targets with ASan and UBSan" ON)

add_library(fuzzlab_core STATIC
  src/process.cpp
  src/record.cpp
  src/replay.cpp
  src/sha256.cpp
  src/snapshot.cpp)
target_include_directories(fuzzlab_core PUBLIC include)

add_executable(fuzzlab src/main.cpp)
target_link_libraries(fuzzlab PRIVATE fuzzlab_core)

if(FUZZLAB_ENABLE_SANITIZERS)
  set(FUZZLAB_SANITIZER_FLAGS
    -fsanitize=address,undefined
    -fno-sanitize-recover=all
    -fno-omit-frame-pointer)
  target_compile_options(fuzzlab_core PRIVATE ${FUZZLAB_SANITIZER_FLAGS})
  target_link_options(fuzzlab_core PUBLIC ${FUZZLAB_SANITIZER_FLAGS})
endif()

set(FUZZLAB_FUZZER_AVAILABLE OFF)
if(FUZZLAB_BUILD_FUZZER)
  if(CMAKE_CXX_COMPILER_ID MATCHES "Clang")
    include(CheckCXXSourceCompiles)
    set(CMAKE_REQUIRED_FLAGS "-fsanitize=fuzzer,address,undefined")
    check_cxx_source_compiles(
      "#include <cstddef>
       extern \"C\" int LLVMFuzzerTestOneInput(const unsigned char*, std::size_t)
       { return 0; }"
      FUZZLAB_HAS_LIBFUZZER)
    unset(CMAKE_REQUIRED_FLAGS)
    if(FUZZLAB_HAS_LIBFUZZER)
      set(FUZZLAB_FUZZER_AVAILABLE ON)
    endif()
  endif()
  if(NOT FUZZLAB_FUZZER_AVAILABLE)
    message(WARNING
      "libFuzzer target disabled: configure with CMAKE_CXX_COMPILER=clang++ "
      "and make sure -fsanitize=fuzzer,address,undefined is available.")
  endif()
endif()

if(FUZZLAB_FUZZER_AVAILABLE)
  add_executable(fuzz_target fuzz/target.cpp)
  target_compile_options(fuzz_target PRIVATE
    -fsanitize=fuzzer,address,undefined
    -fno-sanitize-recover=all
    -fno-omit-frame-pointer
    -g)
  target_link_options(fuzz_target PRIVATE
    -fsanitize=fuzzer,address,undefined)
endif()

include(CTest)
if(BUILD_TESTING)
  add_executable(fuzzlab_core_tests tests/core_tests.cpp)
  target_link_libraries(fuzzlab_core_tests PRIVATE fuzzlab_core)
  add_test(NAME fuzzlab_core_tests COMMAND fuzzlab_core_tests)

  if(FUZZLAB_FUZZER_AVAILABLE)
    add_test(NAME fuzzlab_cli_tests
      COMMAND ${CMAKE_COMMAND}
        -DFUZZLAB=$<TARGET_FILE:fuzzlab>
        -DWORK_ROOT=${CMAKE_CURRENT_BINARY_DIR}/cli-tests
        -DFUZZ_TARGET=$<TARGET_FILE:fuzz_target>
        -DFUZZER_AVAILABLE=ON
        -P ${CMAKE_CURRENT_SOURCE_DIR}/tests/cli_tests.cmake)
    add_test(NAME fuzz_target_smoke
      COMMAND ${CMAKE_COMMAND}
        -DFUZZ_TARGET=$<TARGET_FILE:fuzz_target>
        -DSOURCE_CORPUS=${CMAKE_CURRENT_SOURCE_DIR}/fuzz/corpus
        -DWORK_DIR=${CMAKE_CURRENT_BINARY_DIR}/fuzz-smoke
        -P ${CMAKE_CURRENT_SOURCE_DIR}/tests/fuzz_smoke.cmake)
  else()
    add_test(NAME fuzzlab_cli_tests
      COMMAND ${CMAKE_COMMAND}
        -DFUZZLAB=$<TARGET_FILE:fuzzlab>
        -DWORK_ROOT=${CMAKE_CURRENT_BINARY_DIR}/cli-tests
        -DFUZZER_AVAILABLE=OFF
        -P ${CMAKE_CURRENT_SOURCE_DIR}/tests/cli_tests.cmake)
  endif()
endif()

