#!/usr/bin/env bash
set -euo pipefail

binary=$1
base=$(mktemp -d "${TMPDIR:-/tmp}/fuzzlab-cli.XXXXXX")
trap 'rm -rf "$base"' EXIT

mkdir -p "$base/corpus"
printf 'cli-alpha' > "$base/corpus/alpha"
printf 'cli-beta' > "$base/corpus/beta"

store_args=(--store "$base/store")
"$binary" "${store_args[@]}" import --tag seed "$base/corpus" >/dev/null
"$binary" "${store_args[@]}" list --json > "$base/list.json"
grep -q '"samples"' "$base/list.json"
grep -q '"source"' "$base/list.json"
grep -q '"first_seen"' "$base/list.json"

id=$("$binary" "${store_args[@]}" list --json |
    sed -n 's/.*"id": "\([0-9a-f]*\)".*/\1/p' |
    head -n 1)
test -n "$id"

mv "$base/corpus/alpha" "$base/corpus/renamed-alpha"
"$binary" "${store_args[@]}" import "$base/corpus/renamed-alpha" |
    grep -q '0 new sample(s), 1 duplicate file(s)'

stats=$("$binary" "${store_args[@]}" stats)
echo "$stats" | grep -Eq '^Samples +2$'
echo "$stats" | grep -Eq '^Observed paths +3$'

"$binary" "${store_args[@]}" tag add "$id" regression >/dev/null
"$binary" "${store_args[@]}" list --tag regression --json |
    grep -q "\"id\": \"$id\""
"$binary" "${store_args[@]}" tag remove "$id" regression >/dev/null
"$binary" "${store_args[@]}" verify | grep -q '^OK: verified 2 object(s).'
"$binary" "${store_args[@]}" materialize "$base/flat" >/dev/null
test "$(find "$base/flat" -type f | wc -l)" -eq 2
