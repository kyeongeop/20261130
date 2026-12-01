# libFuzzer targets. Only configured when a clang++ driver is available,
# because GCC does not ship libFuzzer on this platform.
add_library(fuzzlab_sanitizers INTERFACE)
target_compile_options(fuzzlab_sanitizers INTERFACE
  -fsanitize=fuzzer-no-link,address,undefined
  -fno-omit-frame-pointer
  -O1
  -g
)
target_link_options(fuzzlab_sanitizers INTERFACE
  -fsanitize=address,undefined
)

add_executable(json_token_fuzzer json_token_fuzzer.cpp)
target_compile_options(json_token_fuzzer PRIVATE -fsanitize=fuzzer)
target_link_libraries(json_token_fuzzer PRIVATE fuzzlab_sanitizers)

add_executable(parse_int_fuzzer parse_int_fuzzer.cpp)
target_compile_options(parse_int_fuzzer PRIVATE -fsanitize=fuzzer)
target_link_libraries(parse_int_fuzzer PRIVATE fuzzlab_sanitizers)
