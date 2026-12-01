#!/bin/sh
set -eu
. "$(dirname "$0")/libtest.sh"
setup_workdir

python3 -c 'open("vendor.bin","wb").write(b"VENDORFW\x01\x00" + bytes(range(256)) * 16)'
set +e
"$FWCTL" ingest vendor.bin --store evidence > stdout.log 2> stderr.log
rc=$?
set -e
[ "$rc" -eq 3 ] || fail "unknown format should exit 3, got $rc"
assert_contains "unknown container format" "$(cat stdout.log)" "degraded message"

CASE=$(only_case_dir evidence)
assert_file_exists "$CASE/original/firmware.bin"
assert_file_exists "$CASE/manifest.json"
assert_file_exists "$CASE/retry_request.txt"
assert_file_exists "$CASE/events.log"
cmp -s vendor.bin "$CASE/original/firmware.bin" || fail "original bytes must be preserved"

STATE=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["state"])' "$CASE/manifest.json")
assert_eq "unknown_pending_review" "$STATE" "degraded state"
python3 - "$CASE/manifest.json" <<'PY'
import json, sys
m = json.load(open(sys.argv[1]))
assert m["source"]["sha256"], "full hash missing"
assert m["probe"]["segments"], "segment hashes missing"
for segment in m["probe"]["segments"]:
    assert len(segment["sha256"]) == 64, "bad segment hash"
assert m["attempts"][0]["result"] == "failed", "auto attempt recorded"
PY
echo "PASS: unknown_format_degraded"
