# CTest driver: run bootchain against the fixture rootfs (directory and
# packed archive) and assert the expected chain structure in the output.
if(NOT BOOTCHAIN OR NOT FIXTURE)
  message(FATAL_ERROR "BOOTCHAIN and FIXTURE must be defined")
endif()

set(ARCHIVE "${CMAKE_CURRENT_BINARY_DIR}/fixture_rootfs.tar.gz")
file(MAKE_DIRECTORY "${CMAKE_CURRENT_BINARY_DIR}")
execute_process(
  COMMAND ${CMAKE_COMMAND} -E tar czf ${ARCHIVE} .
  WORKING_DIRECTORY ${FIXTURE}
  RESULT_VARIABLE tar_rc
)
if(NOT tar_rc EQUAL 0)
  message(FATAL_ERROR "failed to pack fixture archive")
endif()

set(expected_markers
  "inittab  sysinit"
  "service  network"
  "program: /sbin/netd"
  "service  sshd"
  "program: /usr/sbin/sshd"
  "disabled(commented)"
  "condition-unmet"
  "missing-target"
  "service  vpn"
  "service  cron"
  "service  broken"
  "ENABLE_CRON = yes"
  "/sbin/debug-shell"
  "/etc/init.d/S99telnetd start"
)

foreach(input ${FIXTURE} ${ARCHIVE})
  execute_process(
    COMMAND ${BOOTCHAIN} ${input}
    OUTPUT_VARIABLE out
    RESULT_VARIABLE rc
  )
  if(NOT rc EQUAL 0)
    message(FATAL_ERROR "bootchain failed on ${input} (rc=${rc})")
  endif()
  foreach(marker ${expected_markers})
    string(FIND "${out}" "${marker}" pos)
    if(pos EQUAL -1)
      message(FATAL_ERROR
        "marker not found for input ${input}: ${marker}\n--- output ---\n${out}")
    endif()
  endforeach()
endforeach()

execute_process(
  COMMAND ${BOOTCHAIN} ${FIXTURE} --format json
  OUTPUT_VARIABLE json_out
  RESULT_VARIABLE json_rc
)
if(NOT json_rc EQUAL 0)
  message(FATAL_ERROR "bootchain --format json failed")
endif()
foreach(marker "\"active\"" "\"excluded\"" "\"condition-unmet\"")
  string(FIND "${json_out}" "${marker}" pos)
  if(pos EQUAL -1)
    message(FATAL_ERROR "json marker missing: ${marker}")
  endif()
endforeach()

message(STATUS "bootchain fixture test passed")
