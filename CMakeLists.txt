cmake_minimum_required(VERSION 3.20)

project(fuzzlab LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

if(NOT CMAKE_BUILD_TYPE)
  set(CMAKE_BUILD_TYPE Release)
endif()

add_compile_options(-Wall -Wextra -Wpedantic -Wshadow -Wconversion -Wsign-conversion)

option(FUZZLAB_BUILD_TESTS "Build fuzzlab unit tests" ON)
option(FUZZLAB_BUILD_FUZZERS "Build sample libFuzzer targets (needs clang)" OFF)

find_program(CLANGXX_PROG clang++)
if(CLANGXX_PROG)
  set(FUZZLAB_BUILD_FUZZERS ON)
endif()

set(FUZZLAB_COMMON_SOURCES
  src/common/types.cpp
  src/common/log.cpp
  src/common/base64.cpp
  src/common/proto.cpp
  src/common/ipc.cpp
  src/common/store.cpp
  src/common/priority_queue.cpp
  src/common/cgroup.cpp
  src/common/util.cpp
)

add_library(fuzzlab_common STATIC ${FUZZLAB_COMMON_SOURCES})
target_include_directories(fuzzlab_common PUBLIC include)

add_executable(fuzzlabd
  src/daemon/main.cpp
  src/daemon/scheduler.cpp
  src/daemon/handlers.cpp
  src/daemon/launch.cpp
  src/daemon/control.cpp
)
target_link_libraries(fuzzlabd PRIVATE fuzzlab_common)

add_executable(fuzzlab src/cli/main.cpp)
target_link_libraries(fuzzlab PRIVATE fuzzlab_common)

add_executable(mock_fuzzer tests/mock_fuzzer.cpp)

if(FUZZLAB_BUILD_TESTS)
  enable_testing()
  add_executable(test_units tests/test_units.cpp)
  target_link_libraries(test_units PRIVATE fuzzlab_common)
  add_test(NAME units COMMAND test_units)

  find_program(BASH_PROG bash)
  if(BASH_PROG)
    add_test(NAME integration
      COMMAND ${BASH_PROG} ${CMAKE_SOURCE_DIR}/tests/integration/run_integration.sh
      $<TARGET_FILE:fuzzlabd> $<TARGET_FILE:fuzzlab> $<TARGET_FILE:mock_fuzzer>
      WORKING_DIRECTORY ${CMAKE_BINARY_DIR})
  endif()
endif()

if(FUZZLAB_BUILD_FUZZERS)
  add_subdirectory(fuzz)
endif()
