cmake_minimum_required(VERSION 3.20)

project(crashlab
  VERSION 0.1.0
  DESCRIPTION "Local fuzzing crash cluster triage"
  LANGUAGES CXX
)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

option(CRASHLAB_BUILD_TESTS "Build crashlab tests" ON)
option(CRASHLAB_ENABLE_FUZZING "Build libFuzzer targets (requires Clang)" ON)
option(CRASHLAB_ENABLE_SANITIZERS "Instrument app and tests with ASan/UBSan" OFF)

find_package(Threads REQUIRED)

add_library(crashlab_core
  src/json.cpp
  src/signature.cpp
  src/crash_store.cpp
  src/demo_data.cpp
)
target_include_directories(crashlab_core PUBLIC include)
target_compile_definitions(crashlab_core PRIVATE
  CRASHLAB_SOURCE_DIR="${CMAKE_CURRENT_SOURCE_DIR}"
)
target_compile_options(crashlab_core PRIVATE -Wall -Wextra -Wpedantic)

add_executable(crashlab-server
  src/main.cpp
  src/http_server.cpp
)
target_link_libraries(crashlab-server PRIVATE crashlab_core Threads::Threads)
target_include_directories(crashlab-server PRIVATE src)
target_compile_definitions(crashlab-server PRIVATE
  CRASHLAB_WEB_ROOT="${CMAKE_CURRENT_SOURCE_DIR}/web"
)
target_compile_options(crashlab-server PRIVATE -Wall -Wextra -Wpedantic)

include(CheckCXXSourceCompiles)
set(CMAKE_REQUIRED_FLAGS "-fsanitize=fuzzer,address,undefined")
check_cxx_source_compiles("
  #include <cstddef>
  #include <cstdint>
  extern \"C\" int LLVMFuzzerTestOneInput(const std::uint8_t*, std::size_t);
  extern \"C\" int LLVMFuzzerTestOneInput(const std::uint8_t*, std::size_t) { return 0; }
  int main() { return 0; }
" CRASHLAB_HAS_LIBFUZZER)
unset(CMAKE_REQUIRED_FLAGS)

if(CRASHLAB_ENABLE_FUZZING AND CRASHLAB_HAS_LIBFUZZER)
  add_executable(crashlab-fuzzer fuzz/crash_target.cpp)
  target_link_libraries(crashlab-fuzzer PRIVATE crashlab_core)
  target_compile_options(crashlab-fuzzer PRIVATE
    -fsanitize=fuzzer,address,undefined
    -fno-omit-frame-pointer
    -g
  )
  target_link_options(crashlab-fuzzer PRIVATE
    -fsanitize=fuzzer,address,undefined
    -fno-omit-frame-pointer
  )
elseif(CRASHLAB_ENABLE_FUZZING)
  message(STATUS "libFuzzer target skipped: ${CMAKE_CXX_COMPILER} has no -fsanitize=fuzzer support")
endif()

if(CRASHLAB_ENABLE_SANITIZERS)
  foreach(target crashlab_core crashlab-server)
    target_compile_options(${target} PRIVATE
      -fsanitize=address,undefined
      -fno-omit-frame-pointer
      -g
    )
    target_link_options(${target} PRIVATE
      -fsanitize=address,undefined
      -fno-omit-frame-pointer
    )
  endforeach()
endif()

if(CRASHLAB_BUILD_TESTS)
  enable_testing()
  add_executable(crashlab-tests tests/crashlab_tests.cpp)
  target_link_libraries(crashlab-tests PRIVATE crashlab_core)
  target_compile_options(crashlab-tests PRIVATE -Wall -Wextra -Wpedantic)
  if(CRASHLAB_ENABLE_SANITIZERS)
    target_compile_options(crashlab-tests PRIVATE
      -fsanitize=address,undefined
      -fno-omit-frame-pointer
      -g
    )
    target_link_options(crashlab-tests PRIVATE
      -fsanitize=address,undefined
      -fno-omit-frame-pointer
    )
  endif()
  add_test(NAME crashlab-tests COMMAND crashlab-tests)
endif()

install(TARGETS crashlab-server RUNTIME DESTINATION bin)
install(DIRECTORY web/ DESTINATION share/crashlab/web)
