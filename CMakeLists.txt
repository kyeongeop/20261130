cmake_minimum_required(VERSION 3.20)

project(fuzzlab VERSION 0.1.0 LANGUAGES CXX)

find_package(Threads REQUIRED)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

option(FUZZLAB_BUILD_TESTS "Build recovery and integration tests" ON)
option(FUZZLAB_ENABLE_SANITIZERS "Build service and tests with ASan/UBSan" ON)

add_library(fuzzlab_core
  src/common.cpp
  src/sha256.cpp
  src/store.cpp
  src/recovery.cpp
  src/runner.cpp
)

target_include_directories(fuzzlab_core PUBLIC include)
target_compile_features(fuzzlab_core PUBLIC cxx_std_20)
target_link_libraries(fuzzlab_core PUBLIC Threads::Threads)
target_compile_options(fuzzlab_core PRIVATE
  -Wall -Wextra -Wpedantic -Wconversion -Wshadow
)

if(FUZZLAB_ENABLE_SANITIZERS AND CMAKE_CXX_COMPILER_ID MATCHES "GNU|Clang")
  target_compile_options(fuzzlab_core PUBLIC
    -fsanitize=address,undefined -fno-omit-frame-pointer
  )
  target_link_options(fuzzlab_core PUBLIC
    -fsanitize=address,undefined -fno-omit-frame-pointer
  )
endif()

add_executable(fuzzlab src/main.cpp)
target_link_libraries(fuzzlab PRIVATE fuzzlab_core)

if(CMAKE_CXX_COMPILER_ID MATCHES "Clang")
  add_executable(fuzz_target fuzz/fuzz_target.cpp)
  target_compile_options(fuzz_target PRIVATE
    -fsanitize=fuzzer,address,undefined
    -fno-omit-frame-pointer
    -Wall -Wextra -Wpedantic -Wconversion -Wshadow
  )
  target_link_options(fuzz_target PRIVATE
    -fsanitize=fuzzer,address,undefined
    -fno-omit-frame-pointer
  )
  target_compile_definitions(fuzz_target PRIVATE FUZZLAB_VERSION="${PROJECT_VERSION}")
  target_compile_definitions(fuzzlab PRIVATE
    FUZZLAB_DEFAULT_FUZZER="$<TARGET_FILE:fuzz_target>"
  )
else()
  message(WARNING
    "fuzz_target requires Clang with -fsanitize=fuzzer; "
    "the service still builds with GCC using ASan/UBSan")
endif()

include(CTest)
if(BUILD_TESTING AND FUZZLAB_BUILD_TESTS)
  add_executable(recovery_test tests/recovery_test.cpp)
  target_link_libraries(recovery_test PRIVATE fuzzlab_core)
  add_test(NAME recovery_test COMMAND recovery_test)

  add_executable(integration_test tests/integration_test.cpp)
  target_link_libraries(integration_test PRIVATE fuzzlab_core)
  target_compile_definitions(integration_test PRIVATE
    FUZZLAB_BIN="$<TARGET_FILE:fuzzlab>"
    FUZZLAB_TEST_BIN="$<TARGET_FILE:integration_test>"
  )
  add_test(NAME integration_test COMMAND integration_test)

  if(TARGET fuzz_target)
    add_test(NAME fuzz_target_smoke
      COMMAND fuzz_target -runs=100 fuzz/corpus/seed
    )
    set_tests_properties(fuzz_target_smoke PROPERTIES
      WORKING_DIRECTORY "${CMAKE_SOURCE_DIR}"
    )
  endif()
endif()
