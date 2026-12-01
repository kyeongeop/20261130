#!/bin/sh
set -eu
. "$(dirname "$0")/libtest.sh"
setup_workdir

make_targz_fixture firmware.tar.gz
set +e
"$FWCTL" ingest firmware.tar.gz --store evidence > stdout.log 2> stderr.log
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat stderr.log; fail "tar.gz ingest should succeed, rc=$rc"; }
assert_contains "recognized as" "$(cat stdout.log)" "success message"

CASE=$(only_case_dir evidence)
assert_file_exists "$CASE/original/firmware.bin"
STATE=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["state"])' "$CASE/manifest.json")
assert_eq "recognized" "$STATE" "manifest state"
cmp -s firmware.tar.gz "$CASE/original/firmware.bin" || fail "preserved file differs from source"
echo "PASS: ingest_known_archive"
