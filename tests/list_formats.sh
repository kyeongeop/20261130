#!/bin/sh
set -eu
. "$(dirname "$0")/libtest.sh"
setup_workdir

OUTPUT=$("$FWCTL" list-formats)
assert_contains "tar" "$OUTPUT" "tar listed"
assert_contains "zip" "$OUTPUT" "zip listed"
assert_contains "iso9660" "$OUTPUT" "iso listed"
COUNT=$(printf '%s\n' "$OUTPUT" | wc -l)
[ "$COUNT" -ge 10 ] || fail "expected at least 10 formats, got $COUNT"
set +e
rc=0
"$FWCTL" list-formats > /dev/null || rc=$?
set -e
[ "$rc" -eq 0 ] || fail "list-formats must exit zero"
echo "PASS: list_formats"
