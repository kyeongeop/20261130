cmake_minimum_required(VERSION 3.20)

project(firmware_diff VERSION 1.0.0 LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

find_package(LibArchive REQUIRED)

add_library(firmware_diff_core STATIC
    src/diff.cpp
    src/image.cpp
    src/json.cpp
    src/sha256.cpp
)
target_include_directories(firmware_diff_core
    PUBLIC include
    PRIVATE src
)
target_link_libraries(firmware_diff_core PUBLIC LibArchive::LibArchive)
target_compile_options(firmware_diff_core PRIVATE
    $<$<CXX_COMPILER_ID:GNU,Clang>:-Wall;-Wextra;-Wpedantic>
)

add_executable(firmware-diff src/main.cpp)
target_link_libraries(firmware-diff PRIVATE firmware_diff_core)
target_compile_options(firmware-diff PRIVATE
    $<$<CXX_COMPILER_ID:GNU,Clang>:-Wall;-Wextra;-Wpedantic>
)

include(GNUInstallDirs)
install(TARGETS firmware-diff firmware_diff_core
    RUNTIME DESTINATION ${CMAKE_INSTALL_BINDIR}
    ARCHIVE DESTINATION ${CMAKE_INSTALL_LIBDIR}
)
install(DIRECTORY include/ DESTINATION ${CMAKE_INSTALL_INCLUDEDIR})

option(FIRMWARE_DIFF_BUILD_TESTS "Build firmware-diff tests" ON)
if(FIRMWARE_DIFF_BUILD_TESTS)
    enable_testing()
    add_executable(firmware_diff_tests tests/test_diff.cpp)
    target_link_libraries(firmware_diff_tests PRIVATE firmware_diff_core)
    target_compile_options(firmware_diff_tests PRIVATE
        $<$<CXX_COMPILER_ID:GNU,Clang>:-Wall;-Wextra;-Wpedantic>
    )
    add_test(NAME firmware_diff_tests COMMAND firmware_diff_tests)
endif()
