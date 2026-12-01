# CMake generated Testfile for 
# Source directory: /home/hj/userfeedback3/uid6-0040/tests
# Build directory: /home/hj/userfeedback3/uid6-0040/build-release/tests
# 
# This file includes the relevant testing commands required for 
# testing this directory and lists subdirectories to be tested as well.
add_test([=[sha256_known_answer]=] "/usr/bin/sh" "/home/hj/userfeedback3/uid6-0040/tests/sha256_known_answer.sh" "/home/hj/userfeedback3/uid6-0040/build-release/fwctl" "/home/hj/userfeedback3/uid6-0040/tests")
set_tests_properties([=[sha256_known_answer]=] PROPERTIES  FAIL_REGULAR_EXPRESSION "FAIL:" TIMEOUT "60" _BACKTRACE_TRIPLES "/home/hj/userfeedback3/uid6-0040/tests/CMakeLists.txt;18;add_test;/home/hj/userfeedback3/uid6-0040/tests/CMakeLists.txt;0;")
add_test([=[ingest_known_archive]=] "/usr/bin/sh" "/home/hj/userfeedback3/uid6-0040/tests/ingest_known_archive.sh" "/home/hj/userfeedback3/uid6-0040/build-release/fwctl" "/home/hj/userfeedback3/uid6-0040/tests")
set_tests_properties([=[ingest_known_archive]=] PROPERTIES  FAIL_REGULAR_EXPRESSION "FAIL:" TIMEOUT "60" _BACKTRACE_TRIPLES "/home/hj/userfeedback3/uid6-0040/tests/CMakeLists.txt;18;add_test;/home/hj/userfeedback3/uid6-0040/tests/CMakeLists.txt;0;")
add_test([=[unknown_format_degraded]=] "/usr/bin/sh" "/home/hj/userfeedback3/uid6-0040/tests/unknown_format_degraded.sh" "/home/hj/userfeedback3/uid6-0040/build-release/fwctl" "/home/hj/userfeedback3/uid6-0040/tests")
set_tests_properties([=[unknown_format_degraded]=] PROPERTIES  FAIL_REGULAR_EXPRESSION "FAIL:" TIMEOUT "60" _BACKTRACE_TRIPLES "/home/hj/userfeedback3/uid6-0040/tests/CMakeLists.txt;18;add_test;/home/hj/userfeedback3/uid6-0040/tests/CMakeLists.txt;0;")
add_test([=[manual_retry_offset]=] "/usr/bin/sh" "/home/hj/userfeedback3/uid6-0040/tests/manual_retry_offset.sh" "/home/hj/userfeedback3/uid6-0040/build-release/fwctl" "/home/hj/userfeedback3/uid6-0040/tests")
set_tests_properties([=[manual_retry_offset]=] PROPERTIES  FAIL_REGULAR_EXPRESSION "FAIL:" TIMEOUT "60" _BACKTRACE_TRIPLES "/home/hj/userfeedback3/uid6-0040/tests/CMakeLists.txt;18;add_test;/home/hj/userfeedback3/uid6-0040/tests/CMakeLists.txt;0;")
add_test([=[failed_retry_preserves_evidence]=] "/usr/bin/sh" "/home/hj/userfeedback3/uid6-0040/tests/failed_retry_preserves_evidence.sh" "/home/hj/userfeedback3/uid6-0040/build-release/fwctl" "/home/hj/userfeedback3/uid6-0040/tests")
set_tests_properties([=[failed_retry_preserves_evidence]=] PROPERTIES  FAIL_REGULAR_EXPRESSION "FAIL:" TIMEOUT "60" _BACKTRACE_TRIPLES "/home/hj/userfeedback3/uid6-0040/tests/CMakeLists.txt;18;add_test;/home/hj/userfeedback3/uid6-0040/tests/CMakeLists.txt;0;")
add_test([=[segment_hashes]=] "/usr/bin/sh" "/home/hj/userfeedback3/uid6-0040/tests/segment_hashes.sh" "/home/hj/userfeedback3/uid6-0040/build-release/fwctl" "/home/hj/userfeedback3/uid6-0040/tests")
set_tests_properties([=[segment_hashes]=] PROPERTIES  FAIL_REGULAR_EXPRESSION "FAIL:" TIMEOUT "60" _BACKTRACE_TRIPLES "/home/hj/userfeedback3/uid6-0040/tests/CMakeLists.txt;18;add_test;/home/hj/userfeedback3/uid6-0040/tests/CMakeLists.txt;0;")
add_test([=[list_formats]=] "/usr/bin/sh" "/home/hj/userfeedback3/uid6-0040/tests/list_formats.sh" "/home/hj/userfeedback3/uid6-0040/build-release/fwctl" "/home/hj/userfeedback3/uid6-0040/tests")
set_tests_properties([=[list_formats]=] PROPERTIES  FAIL_REGULAR_EXPRESSION "FAIL:" TIMEOUT "60" _BACKTRACE_TRIPLES "/home/hj/userfeedback3/uid6-0040/tests/CMakeLists.txt;18;add_test;/home/hj/userfeedback3/uid6-0040/tests/CMakeLists.txt;0;")
add_test([=[retry_request_validation]=] "/usr/bin/sh" "/home/hj/userfeedback3/uid6-0040/tests/retry_request_validation.sh" "/home/hj/userfeedback3/uid6-0040/build-release/fwctl" "/home/hj/userfeedback3/uid6-0040/tests")
set_tests_properties([=[retry_request_validation]=] PROPERTIES  FAIL_REGULAR_EXPRESSION "FAIL:" TIMEOUT "60" _BACKTRACE_TRIPLES "/home/hj/userfeedback3/uid6-0040/tests/CMakeLists.txt;18;add_test;/home/hj/userfeedback3/uid6-0040/tests/CMakeLists.txt;0;")
