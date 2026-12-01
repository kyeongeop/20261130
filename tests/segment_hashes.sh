#!/bin/sh
set -eu
. "$(dirname "$0")/libtest.sh"
setup_workdir

# 2.5 MiB of deterministic bytes with a 64 KiB segment size -> 40 segments.
python3 - <<'PY'
quarter = 256 * 1024 * 10 // 4  # 655360 bytes, four quarters = 2.5 MiB
with open("blob.bin", "wb") as out:
    # Exactly 2.5 MiB of deterministic, non-repeating bytes.
    out.write(bytes((i % 251) for i in range(quarter)))
    out.write(bytes(((i * 37) % 256) for i in range(quarter)))
    out.write(bytes(((i ^ 92) % 256) for i in range(quarter)))
    out.write(bytes(((i + 13) % 256) for i in range(quarter)))
PY
set +e
"$FWCTL" ingest blob.bin --store evidence --segment-size 65536 \
  > stdout.log 2> stderr.log
rc=$?
set -e
[ "$rc" -eq 3 ] || fail "random blob should degrade, rc=$rc"
CASE=$(only_case_dir evidence)

python3 - "$CASE/manifest.json" blob.bin <<'PY'
import hashlib
import json
import sys

m = json.load(open(sys.argv[1]))
data = open(sys.argv[2], "rb").read()
segments = m["probe"]["segments"]
assert m["probe"]["segment_size_bytes"] == 65536
assert len(segments) == 40, len(segments)
total = 0
for index, segment in enumerate(segments):
    start = segment["offset"]
    chunk = data[start:start + segment["length"]]
    assert segment["index"] == index
    assert segment["sha256"] == hashlib.sha256(chunk).hexdigest()
    total += segment["length"]
assert total == len(data)
assert m["source"]["sha256"] == hashlib.sha256(data).hexdigest()
PY
echo "PASS: segment_hashes"
