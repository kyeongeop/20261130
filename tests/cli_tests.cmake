if(NOT DEFINED FUZZLAB OR NOT EXISTS "${FUZZLAB}")
  message(FATAL_ERROR "fuzzlab executable is missing")
endif()
if(NOT DEFINED WORK_ROOT)
  message(FATAL_ERROR "WORK_ROOT is required")
endif()

function(require_contains content needle label)
  string(FIND "${content}" "${needle}" found)
  if(found EQUAL -1)
    message(FATAL_ERROR "${label}: expected '${needle}' in output:\n${content}")
  endif()
endfunction()

file(REMOVE_RECURSE "${WORK_ROOT}")
file(MAKE_DIRECTORY "${WORK_ROOT}")
file(WRITE "${WORK_ROOT}/input.txt" "recorded input\n")

set(record_command
  "${FUZZLAB}" record
  --snapshot "${WORK_ROOT}/stable-snapshot"
  --seed 42
  --input "${WORK_ROOT}/input.txt"
  --env FUZZLAB_TEST_MODE=recorded
  -- "${CMAKE_COMMAND}" -E echo replay-ok)
execute_process(
  COMMAND ${record_command}
  RESULT_VARIABLE record_status
  OUTPUT_VARIABLE record_output
  ERROR_VARIABLE record_error)
set(record_all "${record_output}${record_error}")
if(NOT record_status EQUAL 0)
  message(FATAL_ERROR "record failed (${record_status}):\n${record_all}")
endif()
require_contains("${record_all}" "Binary SHA-256:" "record")
require_contains("${record_all}" "Random seed: 42" "record")
require_contains("${record_all}" "Input files: 1" "record")

file(READ "${WORK_ROOT}/stable-snapshot/snapshot.manifest" manifest)
require_contains("${manifest}" "binary.sha256=" "manifest")
require_contains("${manifest}" "argv.count=" "manifest")
require_contains("${manifest}" "env.count=" "manifest")
require_contains("${manifest}" "seed=42" "manifest")
require_contains("${manifest}" "input.0.sha256=" "manifest")

execute_process(
  COMMAND "${FUZZLAB}" replay "${WORK_ROOT}/stable-snapshot"
          --env FUZZLAB_TEST_MODE=recorded
  RESULT_VARIABLE replay_status
  OUTPUT_VARIABLE replay_output
  ERROR_VARIABLE replay_error)
set(replay_all "${replay_output}${replay_error}")
if(NOT replay_status EQUAL 0)
  message(FATAL_ERROR "matching replay failed (${replay_status}):\n${replay_all}")
endif()
require_contains("${replay_all}" "All recorded conditions match." "replay")
require_contains("${replay_all}" "Replay result matches the recorded result."
  "replay")

file(MAKE_DIRECTORY "${WORK_ROOT}/corpus/nested")
file(WRITE "${WORK_ROOT}/corpus/nested/value.txt" "snapshot-dir-value")
execute_process(
  COMMAND "${FUZZLAB}" record
          --snapshot "${WORK_ROOT}/directory-snapshot"
          --seed 5
          --input "${WORK_ROOT}/corpus"
          -- "${CMAKE_COMMAND}" -E cat
             "${WORK_ROOT}/corpus/nested/value.txt"
  RESULT_VARIABLE directory_record_status
  OUTPUT_VARIABLE directory_record_output
  ERROR_VARIABLE directory_record_error)
set(directory_record_all
  "${directory_record_output}${directory_record_error}")
if(NOT directory_record_status EQUAL 0)
  message(FATAL_ERROR
    "directory input record failed:\n${directory_record_all}")
endif()
file(WRITE "${WORK_ROOT}/corpus/nested/value.txt" "changed-dir-value")
execute_process(
  COMMAND "${FUZZLAB}" replay "${WORK_ROOT}/directory-snapshot"
  RESULT_VARIABLE directory_replay_status
  OUTPUT_VARIABLE directory_replay_output
  ERROR_VARIABLE directory_replay_error)
set(directory_replay_all
  "${directory_replay_output}${directory_replay_error}")
if(NOT directory_replay_status EQUAL 2)
  message(FATAL_ERROR
    "directory input mismatch should exit 2:\n${directory_replay_all}")
endif()
require_contains("${directory_replay_all}" "[DIFFERENT] input["
  "directory input mismatch")
require_contains("${directory_replay_all}" "snapshot-dir-value"
  "directory input replay copy")
string(FIND "${directory_replay_all}" "changed-dir-value" changed_position)
if(NOT changed_position EQUAL -1)
  message(FATAL_ERROR
    "replay read the changed original instead of the stored copy:\n${directory_replay_all}")
endif()

execute_process(
  COMMAND "${FUZZLAB}" replay "${WORK_ROOT}/stable-snapshot"
          --seed 43
          --env FUZZLAB_TEST_MODE=changed
  RESULT_VARIABLE mismatch_status
  OUTPUT_VARIABLE mismatch_output
  ERROR_VARIABLE mismatch_error)
set(mismatch_all "${mismatch_output}${mismatch_error}")
if(NOT mismatch_status EQUAL 2)
  message(FATAL_ERROR
    "condition mismatch should exit 2 after replay (${mismatch_status}):\n${mismatch_all}")
endif()
require_contains("${mismatch_all}" "[DIFFERENT] seed" "mismatch")
require_contains("${mismatch_all}"
  "[DIFFERENT] environment.FUZZLAB_TEST_MODE" "mismatch")
require_contains("${mismatch_all}"
  "Conditions differ; replay continues" "mismatch")
require_contains("${mismatch_all}" "Replay result: exit 0" "mismatch")
require_contains("${mismatch_all}" "replay-ok" "mismatch")

file(WRITE "${WORK_ROOT}/input.txt" "changed input\n")
execute_process(
  COMMAND "${FUZZLAB}" replay "${WORK_ROOT}/stable-snapshot"
          --env FUZZLAB_TEST_MODE=recorded
  RESULT_VARIABLE input_status
  OUTPUT_VARIABLE input_output
  ERROR_VARIABLE input_error)
set(input_all "${input_output}${input_error}")
if(NOT input_status EQUAL 2)
  message(FATAL_ERROR
    "input mismatch should exit 2 (${input_status}):\n${input_all}")
endif()
require_contains("${input_all}" "[DIFFERENT] input[" "input mismatch")
require_contains("${input_all}" "replay-ok" "input mismatch")

execute_process(
  COMMAND "${FUZZLAB}" replay "${WORK_ROOT}/stable-snapshot"
          --seed 43
          --check-only
          --no-env-check
  RESULT_VARIABLE check_status
  OUTPUT_VARIABLE check_output
  ERROR_VARIABLE check_error)
set(check_all "${check_output}${check_error}")
if(NOT check_status EQUAL 2)
  message(FATAL_ERROR "check-only mismatch should exit 2:\n${check_all}")
endif()
require_contains("${check_all}" "Check only: replay was not executed."
  "check-only")

execute_process(
  COMMAND "${FUZZLAB}" replay "${WORK_ROOT}/stable-snapshot"
          --check-only
          --no-env-check
          --binary /bin/sh
  RESULT_VARIABLE binary_status
  OUTPUT_VARIABLE binary_output
  ERROR_VARIABLE binary_error)
set(binary_all "${binary_output}${binary_error}")
if(NOT binary_status EQUAL 2)
  message(FATAL_ERROR "binary mismatch should exit 2:\n${binary_all}")
endif()
require_contains("${binary_all}" "[DIFFERENT] binary.path" "binary mismatch")
require_contains("${binary_all}" "[DIFFERENT] binary.sha256"
  "binary mismatch")

execute_process(
  COMMAND "${FUZZLAB}" replay "${WORK_ROOT}/stable-snapshot"
          --check-only
          --no-env-check
          -- /bin/echo different-command
  RESULT_VARIABLE command_status
  OUTPUT_VARIABLE command_output
  ERROR_VARIABLE command_error)
set(command_all "${command_output}${command_error}")
if(NOT command_status EQUAL 2)
  message(FATAL_ERROR "command mismatch should exit 2:\n${command_all}")
endif()
require_contains("${command_all}" "[DIFFERENT] command line"
  "command mismatch")

execute_process(
  COMMAND "${FUZZLAB}" inspect "${WORK_ROOT}/stable-snapshot"
  RESULT_VARIABLE inspect_status
  OUTPUT_VARIABLE inspect_output
  ERROR_VARIABLE inspect_error)
set(inspect_all "${inspect_output}${inspect_error}")
if(NOT inspect_status EQUAL 0)
  message(FATAL_ERROR "inspect failed:\n${inspect_all}")
endif()
require_contains("${inspect_all}" "Binary SHA-256:" "inspect")
require_contains("${inspect_all}" "Input files: 1" "inspect")

if(FUZZER_AVAILABLE AND EXISTS "${FUZZ_TARGET}")
  file(WRITE "${WORK_ROOT}/crash.bin" "BOOM")
  execute_process(
    COMMAND "${FUZZLAB}" record
            --snapshot "${WORK_ROOT}/crash-snapshot"
            --seed 99
            --input "${WORK_ROOT}/crash.bin"
            -- "${FUZZ_TARGET}" -runs=1 -seed=99 "${WORK_ROOT}/crash.bin"
    RESULT_VARIABLE crash_record_status
    OUTPUT_VARIABLE crash_record_output
    ERROR_VARIABLE crash_record_error)
  set(crash_record_all "${crash_record_output}${crash_record_error}")
  if(crash_record_status EQUAL 0)
    message(FATAL_ERROR "the crash input did not crash:\n${crash_record_all}")
  endif()
  execute_process(
    COMMAND "${FUZZLAB}" replay "${WORK_ROOT}/crash-snapshot"
    RESULT_VARIABLE crash_replay_status
    OUTPUT_VARIABLE crash_replay_output
    ERROR_VARIABLE crash_replay_error)
  set(crash_replay_all "${crash_replay_output}${crash_replay_error}")
  if(NOT crash_replay_status EQUAL 0)
    message(FATAL_ERROR
      "crash replay failed (${crash_replay_status}):\n${crash_replay_all}")
  endif()
  require_contains("${crash_replay_all}" "Replay result matches the recorded result."
    "crash replay")
endif()

message(STATUS "fuzzlab CLI tests passed")
