# Shared helpers for fwctl end-to-end tests.

FWCTL="$1"
TESTS_DIR="$2"

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

assert_eq() {
  local expected="$1"
  local actual="$2"
  local message="$3"
  if [ "$expected" != "$actual" ]; then
    fail "${message}: expected '${expected}', got '${actual}'"
  fi
}

assert_contains() {
  local needle="$1"
  local haystack="$2"
  local message="$3"
  if ! printf '%s' "$haystack" | grep -Fq "$needle"; then
    fail "${message}: missing '${needle}' in: ${haystack}"
  fi
}

assert_not_contains() {
  local needle="$1"
  local haystack="$2"
  local message="$3"
  if printf '%s' "$haystack" | grep -Fq "$needle"; then
    fail "${message}: unexpectedly contains '${needle}'"
  fi
}

assert_file_exists() {
  if [ ! -e "$1" ]; then
    fail "expected file to exist: $1"
  fi
}

assert_file_absent() {
  if [ -e "$1" ]; then
    fail "expected path to be absent: $1"
  fi
}

setup_workdir() {
  WORKDIR="$(mktemp -d)"
  trap 'rm -rf "$WORKDIR"' EXIT
  cd "$WORKDIR"
}

# Builds a small deterministic tar.gz fixture containing one payload file.
make_targz_fixture() {
  local output="$1"
  mkdir -p payload
  printf 'firmware payload %s\n' "data" > payload/firmware.txt
  tar -czf "$output" payload
}

# Builds a vendor blob with an unrecognised header and an embedded tar.gz
# starting at a fixed offset, so manual offset retry is testable.
make_blob_with_embedded_tar() {
  local output="$1"
  local offset="$2"
  make_targz_fixture embedded.tar.gz
  python3 - "$output" "$offset" <<'PY'
import os
import sys

out, offset = sys.argv[1], int(sys.argv[2], 0)
header = b"VENDORFW\x01\x00" + os.urandom(16)
if len(header) > offset:
    raise SystemExit("offset smaller than fixed header")
with open("embedded.tar.gz", "rb") as src:
    payload = src.read()
with open(out, "wb") as dst:
    dst.write(header)
    dst.write(b"\x00" * (offset - len(header)))
    dst.write(payload)
PY
}

# Extracts the single created case directory from a store root.
only_case_dir() {
  local store="$1"
  local count
  count=$(find "$store" -mindepth 1 -maxdepth 1 -type d | wc -l)
  assert_eq "1" "$count" "store should contain exactly one case"
  find "$store" -mindepth 1 -maxdepth 1 -type d | head -n 1
}
