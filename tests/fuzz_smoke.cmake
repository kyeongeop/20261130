if(NOT DEFINED FUZZ_TARGET OR NOT EXISTS "${FUZZ_TARGET}")
  message(FATAL_ERROR "fuzz target is missing")
endif()
if(NOT DEFINED SOURCE_CORPUS OR NOT IS_DIRECTORY "${SOURCE_CORPUS}")
  message(FATAL_ERROR "source corpus is missing")
endif()
if(NOT DEFINED WORK_DIR)
  message(FATAL_ERROR "WORK_DIR is required")
endif()

file(REMOVE_RECURSE "${WORK_DIR}")
file(MAKE_DIRECTORY "${WORK_DIR}/corpus")
file(COPY "${SOURCE_CORPUS}/" DESTINATION "${WORK_DIR}/corpus")

execute_process(
  COMMAND "${FUZZ_TARGET}" -runs=64 -seed=7 "${WORK_DIR}/corpus"
  RESULT_VARIABLE smoke_status
  OUTPUT_VARIABLE smoke_output
  ERROR_VARIABLE smoke_error)
if(NOT smoke_status EQUAL 0)
  message(FATAL_ERROR
    "libFuzzer smoke run failed (${smoke_status}):\n"
    "${smoke_output}${smoke_error}")
endif()
