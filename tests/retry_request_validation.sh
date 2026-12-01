#!/bin/sh
set -eu
. "$(dirname "$0")/libtest.sh"
setup_workdir

python3 -c 'open("vendor.bin","wb").write(b"VENDORFW\x03\x00" + b"\x11"*512)'
set +e
"$FWCTL" ingest vendor.bin --store evidence > stdout.log 2> stderr.log
rc=$?
set -e
[ "$rc" -eq 3 ] || fail "ingest should degrade, rc=$rc"
CASE=$(only_case_dir evidence)

printf 'offset=16\n' > no-type.txt
set +e
"$FWCTL" retry --case "$CASE" --request no-type.txt --store evidence \
  > out.log 2> err.log
rc=$?
set -e
[ "$rc" -eq 1 ] || fail "missing type should exit 1, got $rc"

printf 'container_type=bogus\noffset=0\n' > bad-type.txt
set +e
"$FWCTL" retry --case "$CASE" --request bad-type.txt --store evidence \
  > out.log 2> err.log
rc=$?
set -e
[ "$rc" -eq 1 ] || fail "unknown type should exit 1, got $rc"

printf 'container_type=tar\noffset=not-a-number\n' > bad-offset.txt
set +e
"$FWCTL" retry --case "$CASE" --request bad-offset.txt --store evidence \
  > out.log 2> err.log
rc=$?
set -e
[ "$rc" -eq 1 ] || fail "bad offset should exit 1, got $rc"

set +e
"$FWCTL" retry --case "$CASE" --request missing.txt --store evidence \
  > out.log 2> err.log
rc=$?
set -e
[ "$rc" -eq 1 ] || fail "missing request file should exit 1, got $rc"

# Validation failures must not create attempt directories or change state.
ATTEMPTS=$(find "$CASE/attempts" -mindepth 1 -maxdepth 1 -type d | wc -l)
assert_eq "0" "$ATTEMPTS" "no attempts after validation failures"
STATE=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["state"])' "$CASE/manifest.json")
assert_eq "unknown_pending_review" "$STATE" "state unchanged"
echo "PASS: retry_request_validation"
