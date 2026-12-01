# End-to-end test: builds a synthetic rootfs, runs fwcompare against a
# baseline, and checks the classification. Invoked via ctest with
# -DFWCOMPARE=<binary> -DWORK=<scratch dir> -DSRC=<tests dir>.

if(NOT FWCOMPARE OR NOT WORK)
  message(FATAL_ERROR "FWCOMPARE and WORK must be set")
endif()

set(ROOTFS ${WORK}/rootfs)
file(REMOVE_RECURSE ${WORK})
file(MAKE_DIRECTORY ${ROOTFS}/bin ${ROOTFS}/sbin ${ROOTFS}/lib
     ${ROOTFS}/usr/bin ${ROOTFS}/var/lib/opkg ${ROOTFS}/etc ${ROOTFS}/pkgs)

# --- manifest (highest trust) -------------------------------------------
file(WRITE ${ROOTFS}/manifest.json [=[
{
  "components": [
    {"name": "busybox", "version": "1.36.1"},
    {"name": "customapp", "version": "2.0.0"}
  ]
}
]=])

# --- opkg package database ----------------------------------------------
file(WRITE ${ROOTFS}/var/lib/opkg/status [=[
Package: dropbear
Version: 2022.83
Status: install ok installed

Package: zlib
Version: 1.2.13
Status: install ok installed

]=])

# --- binaries with / without reliable version banners --------------------
# busybox binary claims an older version; the manifest must win.
string(ASCII 127 ELFMAG)
file(WRITE ${ROOTFS}/bin/busybox "${ELFMAG}ELF....BusyBox v1.35.0 (2024) multi-call binary")
file(WRITE ${ROOTFS}/usr/bin/openssl "${ELFMAG}ELF....part of OpenSSL 3.0.11 19 Sep 2023")
file(WRITE ${ROOTFS}/sbin/udhcpc "${ELFMAG}ELF....no version marker here")
file(WRITE ${ROOTFS}/lib/libz.so.1.2.13 "${ELFMAG}ELF....")

# --- an .ipk package file stored inside the image ------------------------
set(PKGDIR ${WORK}/ipk)
file(MAKE_DIRECTORY ${PKGDIR}/control ${PKGDIR}/data)
file(WRITE ${PKGDIR}/control/control "Package: ntpd\nVersion: 4.2.8p17\n")
execute_process(
  COMMAND ${CMAKE_COMMAND} -E tar cfz ${PKGDIR}/control.tar.gz control
  WORKING_DIRECTORY ${PKGDIR}/control)
execute_process(
  COMMAND ${CMAKE_COMMAND} -E tar cfz ${ROOTFS}/pkgs/ntpd_4.2.8p17.ipk control.tar.gz
  WORKING_DIRECTORY ${PKGDIR})

# --- baseline -------------------------------------------------------------
file(WRITE ${WORK}/baseline.json [=[
{
  "components": [
    {"name": "busybox",  "version": "1.35.0"},
    {"name": "openssl",  "version": "3.0.13"},
    {"name": "dropbear", "version": "2022.83"},
    {"name": "udhcpc",   "version": "2.0"},
    {"name": "telnetd",  "version": "1.9"}
  ]
}
]=])

function(run_case label firmware expect_code out_var)
  execute_process(
    COMMAND ${FWCOMPARE} ${firmware} --baseline ${WORK}/baseline.json
            --json ${WORK}/report-${label}.json
    RESULT_VARIABLE rc
    OUTPUT_VARIABLE out
    ERROR_VARIABLE err)
  if(NOT rc EQUAL expect_code)
    message(FATAL_ERROR "[${label}] expected exit ${expect_code}, got ${rc}\n${out}\n${err}")
  endif()
  set(${out_var} "${out}" PARENT_SCOPE)
endfunction()

function(expect_contains label haystack needle)
  string(FIND "${haystack}" "${needle}" pos)
  if(pos EQUAL -1)
    message(FATAL_ERROR "[${label}] missing in report: ${needle}\n--- report ---\n${haystack}")
  endif()
endfunction()

# Case 1: directory input. Downgraded/missing/unknown present -> exit 2.
run_case(dir ${ROOTFS} 2 OUT)
expect_contains(dir "${OUT}" "busybox 1.36.1 (baseline 1.35.0)")
expect_contains(dir "${OUT}" "openssl 3.0.11 (baseline 3.0.13)")
expect_contains(dir "${OUT}" "telnetd (baseline 1.9)")
expect_contains(dir "${OUT}" "udhcpc (baseline 2.0)")
expect_contains(dir "${OUT}" "dropbear 2022.83 (baseline 2022.83)")
expect_contains(dir "${OUT}" "zlib 1.2.13")
expect_contains(dir "${OUT}" "libz 1.2.13")
expect_contains(dir "${OUT}" "ntpd 4.2.8p17")
expect_contains(dir "${OUT}" "customapp 2.0.0")

# Verify section membership via the JSON report.
file(READ ${WORK}/report-dir.json REPORT_JSON)
expect_contains(json "${REPORT_JSON}" "\"upgraded\": [")
string(REGEX MATCH "\"upgraded\": \\[[^]]*busybox[^]]*\\]" M "${REPORT_JSON}")
if(NOT M)
  message(FATAL_ERROR "busybox not classified as upgraded:\n${REPORT_JSON}")
endif()
string(REGEX MATCH "\"downgraded\": \\[[^]]*openssl[^]]*\\]" M "${REPORT_JSON}")
if(NOT M)
  message(FATAL_ERROR "openssl not classified as downgraded:\n${REPORT_JSON}")
endif()
string(REGEX MATCH "\"missing\": \\[[^]]*telnetd[^]]*\\]" M "${REPORT_JSON}")
if(NOT M)
  message(FATAL_ERROR "telnetd not classified as missing:\n${REPORT_JSON}")
endif()
string(REGEX MATCH "\"unknown\": \\[[^]]*udhcpc[^]]*\\]" M "${REPORT_JSON}")
if(NOT M)
  message(FATAL_ERROR "udhcpc not classified as unknown:\n${REPORT_JSON}")
endif()

# Case 2: the same rootfs packed as a tar.gz firmware archive.
execute_process(
  COMMAND ${CMAKE_COMMAND} -E tar cfz ${WORK}/firmware.tar.gz .
  WORKING_DIRECTORY ${ROOTFS})
run_case(archive ${WORK}/firmware.tar.gz 2 OUT2)
expect_contains(archive "${OUT2}" "busybox 1.36.1 (baseline 1.35.0)")
expect_contains(archive "${OUT2}" "openssl 3.0.11 (baseline 3.0.13)")
expect_contains(archive "${OUT2}" "ntpd 4.2.8p17")

message(STATUS "end-to-end test passed")
