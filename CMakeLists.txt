cmake_minimum_required(VERSION 3.20)

project(coverage_budget_lab
        VERSION 1.0.0
        LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

if(NOT CMAKE_BUILD_TYPE)
  set(CMAKE_BUILD_TYPE RelWithDebInfo CACHE STRING "Build type" FORCE)
endif()

option(COVBUDGET_ASAN "Build fuzz targets with AddressSanitizer" ON)
option(COVBUDGET_UBSAN "Build fuzz targets with UndefinedBehaviorSanitizer" ON)
option(COVBUDGET_BUILD_TESTS "Build unit tests" ON)

# libFuzzer ships with clang. GCC does not provide the runtime on this image,
# so fail early with an actionable message instead of a confusing link error.
if(NOT CMAKE_CXX_COMPILER_ID MATCHES "Clang")
  message(FATAL_ERROR
    "This lab requires clang/libFuzzer. Configure with the bundled "
    "toolchain, e.g. cmake --preset clang or "
    "CC=clang CXX=clang++ cmake -S . -B build")
endif()

add_library(covbudget_core STATIC
  src/json.cpp
  src/budget.cpp
  src/config.cpp
  src/checkpoint.cpp
  src/log_parser.cpp
  src/subprocess.cpp
  src/supervisor.cpp
)
target_include_directories(covbudget_core PUBLIC src)
target_compile_options(covbudget_core PRIVATE -Wall -Wextra -Wpedantic)

add_executable(coverage-budget-supervisor src/main.cpp)
target_link_libraries(coverage-budget-supervisor PRIVATE covbudget_core)
target_compile_options(coverage-budget-supervisor
  PRIVATE -Wall -Wextra -Wpedantic)

if(COVBUDGET_BUILD_TESTS)
  enable_testing()
  add_executable(unit_tests tests/unit_tests.cpp)
  target_link_libraries(unit_tests PRIVATE covbudget_core)
  target_compile_options(unit_tests PRIVATE -Wall -Wextra -Wpedantic)
  add_test(NAME unit_tests COMMAND unit_tests)

  find_package(Python3 COMPONENTS Interpreter)
  if(Python3_Interpreter_FOUND)
    add_test(
      NAME e2e_budgets
      COMMAND bash ${CMAKE_CURRENT_SOURCE_DIR}/tests/run_e2e.sh
      WORKING_DIRECTORY ${CMAKE_CURRENT_SOURCE_DIR})
    set_tests_properties(e2e_budgets PROPERTIES
      TIMEOUT 180
      ENVIRONMENT "ROOT_DIR=${CMAKE_CURRENT_SOURCE_DIR}")
  endif()
endif()

# Fuzzer target build rules. -fsanitize=fuzzer supplies the libFuzzer main
# and coverage instrumentation; ASan/UBSan are enabled independently so the
# flags composing the requested runtime stay explicit.
set(fuzzer_sanitizers fuzzer)
if(COVBUDGET_ASAN)
  list(APPEND fuzzer_sanitizers address)
endif()
if(COVBUDGET_UBSAN)
  list(APPEND fuzzer_sanitizers undefined)
endif()
list(JOIN fuzzer_sanitizers "," fuzzer_sanitizer_flag)

set(fuzzer_targets message_parser state_machine oom_allocator)
foreach(fuzzer_target IN LISTS fuzzer_targets)
  add_executable(${fuzzer_target} fuzzers/${fuzzer_target}.cpp)
  target_compile_options(${fuzzer_target}
    PRIVATE -fsanitize=${fuzzer_sanitizer_flag} -g -O1)
  target_link_options(${fuzzer_target}
    PRIVATE -fsanitize=${fuzzer_sanitizer_flag})
endforeach()
