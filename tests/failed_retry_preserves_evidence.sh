#!/bin/sh
set -eu
. "$(dirname "$0")/libtest.sh"
setup_workdir

python3 -c 'open("vendor.bin","wb").write(b"VENDORFW\x02\x00" + bytes((i*7) % 256 for i in range(2048)))'
set +e
"$FWCTL" ingest vendor.bin --store evidence > stdout.log 2> stderr.log
rc=$?
set -e
[ "$rc" -eq 3 ] || fail "ingest should degrade, rc=$rc"
CASE=$(only_case_dir evidence)

snapshot() {
  # The journal is append-only by design; manifest.json moves forward with
  # backups. Everything else (original bytes, probes, prior attempt evidence)
  # must remain byte-identical.
  find "$CASE" -type f | sort | grep -v -E '/events\.log$|/manifest\.json$' \
    | xargs sha256sum
}
BEFORE=$(snapshot)

cat > bad-request-1.txt <<'EOF'
container_type=zip
offset=0
note=wrong guess
EOF
set +e
"$FWCTL" retry --case "$CASE" --request bad-request-1.txt \
  --store evidence > retry1.log 2> retry1.err
rc1=$?
set -e
[ "$rc1" -eq 4 ] || fail "failed retry should exit 4, got $rc1"
assert_file_exists "$CASE/attempts/attempt_001/result.txt"

cat > bad-request-2.txt <<'EOF'
container_type=tar
offset=512
note=second wrong guess
EOF
set +e
"$FWCTL" retry --case "$CASE" --request bad-request-2.txt \
  --store evidence > retry2.log 2> retry2.err
rc2=$?
set -e
[ "$rc2" -eq 4 ] || fail "second failed retry should exit 4, got $rc2"
assert_file_exists "$CASE/attempts/attempt_002/result.txt"

STATE=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["state"])' "$CASE/manifest.json")
assert_eq "retry_failed" "$STATE" "retry_failed state"

# Nothing captured before the retries may disappear or change.
while read -r hash path; do
  current=$(sha256sum "$path" | awk '{print $1}')
  assert_eq "$hash" "$current" "evidence unchanged: $path"
done <<EOF
$BEFORE
EOF
assert_file_exists "$CASE/original/firmware.bin"
ls "$CASE" | grep -q '^manifest\..*\.json\.bak$' || fail "manifest backup missing"
backup_count=$(ls "$CASE" | grep -c '^manifest\..*\.json\.bak$')
[ "$backup_count" -ge 2 ] || fail "expected at least two manifest backups, got $backup_count"
python3 - "$CASE/manifest.json" <<'PY'
import json, sys
m = json.load(open(sys.argv[1]))
results = [a["result"] for a in m["attempts"]]
assert results == ["failed", "failed", "failed"], results
PY
echo "PASS: failed_retry_preserves_evidence"
