#!/bin/sh
set -eu
. "$(dirname "$0")/libtest.sh"
setup_workdir

# Known answer: empty string and "abc" (FIPS 180-4 examples).
EMPTY_SHA=$(printf '' | sha256sum | awk '{print $1}')
ABC_SHA=$(printf 'abc' | sha256sum | awk '{print $1}')
assert_eq "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" \
  "$EMPTY_SHA" "empty sha256 vector"
assert_eq "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" \
  "$ABC_SHA" "abc sha256 vector"

# fwctl manifests must agree with the system hasher.
printf 'abc' > sample.bin
set +e
"$FWCTL" ingest sample.bin --store evidence > stdout.log 2> stderr.log
rc=$?
set -e
[ "$rc" -eq 3 ] || fail "unknown blob should exit 3, got $rc"
CASE=$(only_case_dir evidence)
MANIFEST_SHA=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["source"]["sha256"])' "$CASE/manifest.json")
assert_eq "$ABC_SHA" "$MANIFEST_SHA" "manifest sha256"
echo "PASS: sha256_known_answer"
