#!/bin/sh
set -eu
. "$(dirname "$0")/libtest.sh"
setup_workdir

OFFSET=128
make_blob_with_embedded_tar vendor.bin "$OFFSET"
set +e
"$FWCTL" ingest vendor.bin --store evidence > stdout.log 2> stderr.log
rc=$?
set -e
[ "$rc" -eq 3 ] || fail "embedded container should first be unknown, rc=$rc"
CASE=$(only_case_dir evidence)

cat > "$CASE/retry_request.txt" <<EOF
container_type=tar
offset=$OFFSET
note=vendor header precedes tar.gz payload
EOF

set +e
"$FWCTL" retry --case "$CASE" --request "$CASE/retry_request.txt" \
  --store evidence > retry.log 2> retry.err
rc=$?
set -e
[ "$rc" -eq 0 ] || { cat retry.err; fail "manual retry should succeed, rc=$rc"; }
assert_file_exists "$CASE/attempts/attempt_001/result.txt"
assert_file_exists "$CASE/attempts/attempt_001/retry_request.txt"

STATE=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["state"])' "$CASE/manifest.json")
assert_eq "recognized" "$STATE" "state after retry"
python3 - "$CASE/manifest.json" <<'PY'
import json, sys
m = json.load(open(sys.argv[1]))
attempts = m["attempts"]
assert attempts[0]["result"] == "failed", "first auto attempt kept"
assert attempts[1]["result"] == "recognized", "retry attempt recorded"
assert attempts[1]["offset"] == 128
assert attempts[1]["container_type"] == "tar"
assert m["detection"]["entry_count"] >= 1
PY
cmp -s vendor.bin "$CASE/original/firmware.bin" || fail "original changed during retry"
echo "PASS: manual_retry_offset"
