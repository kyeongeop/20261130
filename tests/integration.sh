#!/usr/bin/env bash
set -euo pipefail

binary=$1
work=$2

rm -rf "$work"
mkdir -p "$work/root"/{boot,etc,usr/sbin,var/lib/dpkg}
printf 'ID=demo\nVERSION_ID="1.0"\nPRETTY_NAME="Integration Demo"\n' \
    > "$work/root/etc/os-release"
printf 'Package: busybox\nVersion: 1.36.1\nArchitecture: arm64\n\n' \
    > "$work/root/var/lib/dpkg/status"
printf 'kernel\n' > "$work/root/boot/vmlinuz-6.1-demo"
printf '#!/bin/sh\n' > "$work/root/usr/sbin/suid-helper"
chmod 4755 "$work/root/usr/sbin/suid-helper"
ln -s /etc/os-release "$work/root/etc/release-link"
tar -C "$work/root" -cf "$work/firmware.tar" .

cat > "$work/audit.json" <<'JSON'
{
  "auditor": "integration-test",
  "conclusion": "needs_review",
  "rationale": "Signature verification remains open",
  "unresolved_unknowns": [
    {
      "id": "FW-UNKNOWN-1",
      "severity": "medium",
      "description": "Bootloader signature provenance is unresolved"
    }
  ]
}
JSON

"$binary" publish \
    --image "$work/firmware.tar" \
    --store "$work/store" \
    --report-id integration-device \
    --audit-input "$work/audit.json" >/dev/null
"$binary" publish \
    --image "$work/firmware.tar" \
    --store "$work/store" \
    --report-id integration-device \
    --audit-input "$work/audit.json" >/dev/null

test -f "$work/store/integration-device/v0001/report.json"
test -f "$work/store/integration-device/v0002/report.json"
test "$(stat -c %a "$work/store/integration-device/v0001/report.json")" = "444"
test "$(stat -c %a "$work/store/integration-device/v0001")" = "555"

grep -q '"frozen": true' "$work/store/integration-device/v0001/report.json"
image_hash=$(sha256sum "$work/firmware.tar" | cut -d' ' -f1)
grep -q "$image_hash" "$work/store/integration-device/v0001/report.json"
grep -q '"conclusion": "needs_review"' \
    "$work/store/integration-device/v0001/report.json"
grep -q '"type": "package"' "$work/store/integration-device/v0001/report.json"
grep -q '"role": "kernel"' "$work/store/integration-device/v0001/report.json"
grep -q '"issue": "setuid"' "$work/store/integration-device/v0001/report.json"
grep -q '"id": "FW-UNKNOWN-1"' \
    "$work/store/integration-device/v0001/report.json"

first_hash=$(sha256sum "$work/store/integration-device/v0001/report.json" \
    | cut -d' ' -f1)
second_hash=$(sha256sum "$work/store/integration-device/v0002/report.json" \
    | cut -d' ' -f1)
test "$first_hash" != "$second_hash"
grep -q "$second_hash" \
    "$work/store/integration-device/v0002/publication.json"

"$binary" verify --store "$work/store" >/dev/null

chmod u+w "$work/store/integration-device/v0001/report.json"
printf ' ' >> "$work/store/integration-device/v0001/report.json"
set +e
"$binary" verify --store "$work/store" >/dev/null 2>&1
verify_status=$?
set -e
test "$verify_status" -eq 3

chmod -R u+w "$work" 2>/dev/null || true
rm -rf "$work"
echo "integration test passed"
