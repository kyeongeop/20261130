#!/usr/bin/env bash
set -euo pipefail

FWPERM="$1"
TEST_DIR="$2"
WORK_DIR="$3/integration-work"

rm -rf "$WORK_DIR"
mkdir -p "$WORK_DIR"
cd "$WORK_DIR"

ROOT="rootfs"
mkdir -p "$ROOT/bin" "$ROOT/etc" "$ROOT/tmp" "$ROOT/home/alice"

printf '#!/bin/sh\necho ping\n' > "$ROOT/bin/ping"
chmod 4755 "$ROOT/bin/ping"

printf 'admin=true\n' > "$ROOT/etc/app.conf"
chmod 0666 "$ROOT/etc/app.conf"

printf 'data\n' > "$ROOT/etc/shadow"
chmod 0640 "$ROOT/etc/shadow"

: > "$ROOT/tmp/sticky"
chmod 1777 "$ROOT/tmp/sticky"

printf '#!/bin/sh\necho tool\n' > "$ROOT/bin/tool"
chmod 2755 "$ROOT/bin/tool"

ln -s ../etc/app.conf "$ROOT/home/alice/link.conf"

tar --owner=root --group=root -cf rootfs.tar "$ROOT"
gzip -c rootfs.tar > rootfs.tar.gz

mkdir -p nested-dir
cp rootfs.tar nested-dir/layer1.tar
( cd nested-dir && tar --owner=root --group=root -cf ../nested.tar layer1.tar )

"$FWPERM" scan --index index.jsonl rootfs.tar nested.tar rootfs

fail() {
    echo "FAIL: $*" >&2
    exit 1
}

count_matches() {
    "$FWPERM" query --index index.jsonl --no-header "$@" \
        | tail -n +2 | wc -l
}

[[ $(count_matches --special setuid) -ge 1 ]] || fail "setuid filter"
[[ $(count_matches --special setgid) -ge 1 ]] || fail "setgid filter"
[[ $(count_matches --special sticky) -ge 1 ]] || fail "sticky filter"
[[ $(count_matches --world-writable) -ge 1 ]] || fail "world writable filter"
[[ $(count_matches --world-writable-no-sticky) -ge 1 ]] || \
    fail "world writable no sticky"
[[ $(count_matches --owner root) -ge 2 ]] || fail "owner filter"
[[ $(count_matches --group root) -ge 2 ]] || fail "group filter"
[[ $(count_matches --path '*.conf') -ge 1 ]] || fail "path glob filter"
[[ $(count_matches --path-contains SHADOW) -ge 1 ]] || \
    fail "case insensitive path contains"
[[ $(count_matches --type symlink) -ge 1 ]] || fail "type filter"
[[ $(count_matches --layer rootfs.tar) -ge 1 ]] || fail "layer filter"
[[ $(count_matches --raw-only) -ge 1 ]] || fail "raw only filter"
[[ $(count_matches --mode-all 04000) -ge 1 ]] || fail "mode-all filter"
[[ $(count_matches) -gt 10 ]] || fail "unfiltered query"

# Compressed archive entries must be flagged as logical-only.
if "$FWPERM" query --index index.jsonl --layer rootfs.tar.gz --json \
        | grep -q '"raw_offset_valid":true'; then
    fail "compressed entries must not claim raw offsets"
fi

# Nested archive must appear as its own layer with ! notation.
"$FWPERM" layers --index index.jsonl --json \
    | grep -q '"layer":"nested.tar!layer1.tar"' || fail "nested layer missing"

# Nested entries keep a usable raw offset via the extracted layer cache.
NESTED_ID=$("$FWPERM" query --index index.jsonl --special setuid \
    --layer 'nested.tar!layer1.tar' --no-header | tail -1 | awk '{print $1}')
"$FWPERM" jump --index index.jsonl "$NESTED_ID" --data --length 10 \
    | grep -q '/bin/sh' || fail "nested archive jump"

# Jump to a setuid entry inside the uncompressed tar and verify bytes.
SUID_ID=$("$FWPERM" query --index index.jsonl --special setuid \
    --layer rootfs.tar --no-header | awk 'NR==2 {print $1}')
[[ -n "$SUID_ID" ]] || fail "cannot resolve setuid entry id"

"$FWPERM" jump --index index.jsonl "$SUID_ID" --data --dd --length 20 \
    > jump.txt
grep -q 'dd if=rootfs.tar' jump.txt || fail "dd command missing"
DATA_OFFSET=$(grep -o 'skip=[0-9]*' jump.txt | cut -d= -f2)
dd if=rootfs.tar bs=1 skip="$DATA_OFFSET" count=10 status=none \
    | grep -q '/bin/sh\|bin/sh' || fail "jump offset does not point at payload"

# JSON output must be parseable and include expected keys.
"$FWPERM" query --index index.jsonl --special setuid --json > suid.json
grep -q '"header_offset"' suid.json || fail "json missing header_offset"
grep -q '"data_offset"' suid.json || fail "json missing data_offset"

# Live-directory entries must report unavailable offsets gracefully.
DIR_ID=$("$FWPERM" query --index index.jsonl --path '*rootfs/bin/ping' \
    --no-header | tail -1 | awk '{print $1}')
if "$FWPERM" jump --index index.jsonl "$DIR_ID" > dir_jump.txt 2>&1; then
    fail "directory entry jump should report unavailable offset"
fi
grep -q 'raw offset unavailable' dir_jump.txt || fail "missing reason text"

echo "integration tests passed"
