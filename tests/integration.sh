#!/usr/bin/env bash
set -euo pipefail

VERIFY=$1
WORK=$2
rm -rf "$WORK"
mkdir -p "$WORK/pki" "$WORK/package"
cd "$WORK"

run_expect() {
  local expected=$1
  shift
  set +e
  "$@" >"$WORK/command.out" 2>&1
  local actual=$?
  set -e
  if [[ $actual -ne $expected ]]; then
    echo "expected exit $expected, got $actual: $*" >&2
    cat "$WORK/command.out" >&2
    exit 1
  fi
}

cat >pki/root.cnf <<'EOF'
[req]
distinguished_name=dn
x509_extensions=ca
prompt=no
[dn]
CN=Firmware Test Root
O=Firmware Test
[ca]
basicConstraints=critical,CA:true
keyUsage=critical,keyCertSign,cRLSign
subjectKeyIdentifier=hash
authorityKeyIdentifier=keyid:always
EOF

cat >pki/intermediate.cnf <<'EOF'
[req]
distinguished_name=dn
prompt=no
[dn]
CN=Firmware Test Intermediate
O=Firmware Test
[ca]
basicConstraints=critical,CA:true,pathlen:0
keyUsage=critical,keyCertSign,cRLSign
subjectKeyIdentifier=hash
authorityKeyIdentifier=keyid:always
EOF

cat >pki/leaf.cnf <<'EOF'
[req]
distinguished_name=dn
prompt=no
[dn]
CN=Firmware Release Signer
O=Firmware Test
[signing]
basicConstraints=critical,CA:false
keyUsage=critical,digitalSignature
extendedKeyUsage=codeSigning
subjectKeyIdentifier=hash
authorityKeyIdentifier=keyid:always
EOF

openssl req -new -x509 -newkey rsa:2048 -nodes -days 30 \
  -keyout pki/root.key -out pki/root.pem -config pki/root.cnf >/dev/null 2>&1
openssl req -new -newkey rsa:2048 -nodes -keyout pki/intermediate.key \
  -out pki/intermediate.csr -config pki/intermediate.cnf >/dev/null 2>&1
openssl x509 -req -in pki/intermediate.csr -CA pki/root.pem \
  -CAkey pki/root.key -CAcreateserial -days 30 -extfile pki/intermediate.cnf \
  -extensions ca -out pki/intermediate.pem >/dev/null 2>&1
openssl req -new -newkey rsa:2048 -nodes -keyout pki/leaf.key \
  -out pki/leaf.csr -config pki/leaf.cnf >/dev/null 2>&1
openssl x509 -req -in pki/leaf.csr -CA pki/intermediate.pem \
  -CAkey pki/intermediate.key -CAcreateserial -days 30 -extfile pki/leaf.cnf \
  -extensions signing -out pki/leaf.pem >/dev/null 2>&1

openssl req -new -x509 -newkey rsa:2048 -nodes -days 30 \
  -keyout pki/other.key -out pki/other.pem \
  -subj '/CN=Unrelated Root/O=Firmware Test' >/dev/null 2>&1

printf 'firmware image v1\n' >package/firmware.bin
SIZE=$(stat -c %s package/firmware.bin)
HASH=$(sha256sum package/firmware.bin | cut -d' ' -f1)
SIGNED_AT=$(date -u +%Y-%m-%dT%H:%M:%SZ)
cat >package/manifest.json <<EOF
{
  "format": "firmware-manifest/v1",
  "product": "edge-router",
  "version": "1.2.3",
  "signed_at": "$SIGNED_AT",
  "files": [
    {"path": "firmware.bin", "size": $SIZE, "sha256": "$HASH"}
  ]
}
EOF

openssl cms -sign -binary -in package/manifest.json -signer pki/leaf.pem \
  -inkey pki/leaf.key -certfile pki/intermediate.pem -outform DER \
  -md sha256 -out package/signature.p7s >/dev/null 2>&1

tar -cf valid.tar -C package manifest.json signature.p7s firmware.bin
tar -cf missing.tar -C package manifest.json firmware.bin
cp package/firmware.bin package/firmware.tampered
printf 'x' >>package/firmware.tampered
mv package/firmware.bin package/firmware.original
mv package/firmware.tampered package/firmware.bin
tar -cf invalid.tar -C package manifest.json signature.p7s firmware.bin
mv package/firmware.original package/firmware.bin

printf 'uncovered\n' >package/extra.bin
tar -cf uncovered.tar -C package manifest.json signature.p7s firmware.bin extra.bin
rm package/extra.bin

cp package/signature.p7s package/signature.original
SIGNATURE_SIZE=$(stat -c %s package/signature.p7s)
SIGNATURE_OFFSET=$((SIGNATURE_SIZE - 10))
ORIGINAL_BYTE=$(od -An -tu1 -j "$SIGNATURE_OFFSET" -N1 \
  package/signature.p7s | tr -d ' ')
FLIPPED_BYTE=$((ORIGINAL_BYTE ^ 255))
printf "\\$(printf '%03o' "$FLIPPED_BYTE")" | dd of=package/signature.p7s \
  bs=1 seek="$SIGNATURE_OFFSET" conv=notrunc \
  status=none
tar -cf corrupt-signature.tar -C package manifest.json signature.p7s firmware.bin
mv package/signature.original package/signature.p7s

run_expect 0 "$VERIFY" valid.tar --trust pki/root.pem \
  --json valid.json --html valid.html
grep -q '"verdict":"valid"' valid.json
grep -q 'Firmware image signature verification' valid.html

run_expect 2 "$VERIFY" missing.tar --trust pki/root.pem --json missing.json
grep -q '"verdict":"missing_signature"' missing.json

run_expect 3 "$VERIFY" invalid.tar --trust pki/root.pem --json invalid.json
grep -q '"verdict":"invalid_signature"' invalid.json

run_expect 3 "$VERIFY" uncovered.tar --trust pki/root.pem \
  --json uncovered.json
grep -q '"verdict":"invalid_signature"' uncovered.json

run_expect 3 "$VERIFY" corrupt-signature.tar --trust pki/root.pem \
  --json corrupt.json
grep -q '"verdict":"invalid_signature"' corrupt.json

run_expect 4 "$VERIFY" valid.tar --trust pki/other.pem --json untrusted.json
grep -q '"verdict":"untrusted"' untrusted.json

cp package/firmware.bin raw.bin
openssl cms -sign -binary -in raw.bin -signer pki/leaf.pem \
  -inkey pki/leaf.key -certfile pki/intermediate.pem -outform DER \
  -md sha256 -out raw.bin.p7s >/dev/null 2>&1
run_expect 0 "$VERIFY" raw.bin --trust pki/root.pem --json raw.json
grep -q '"verdict":"valid"' raw.json

openssl cms -sign -binary -in package/manifest.json -signer pki/leaf.pem \
  -inkey pki/leaf.key -certfile pki/intermediate.pem -outform PEM \
  -md sha256 -out package/signature.pem.p7s >/dev/null 2>&1
mkdir -p pem-package
cp package/manifest.json package/firmware.bin pem-package/
cp package/signature.pem.p7s pem-package/signature.p7s
tar -cf pem.tar -C pem-package manifest.json signature.p7s firmware.bin
run_expect 0 "$VERIFY" pem.tar --trust pki/root.pem --json pem.json
grep -q '"verdict":"valid"' pem.json

cp raw.bin raw-tampered.bin
printf 'tampered' >>raw-tampered.bin
run_expect 3 "$VERIFY" raw-tampered.bin --signature raw.bin.p7s \
  --trust pki/root.pem --json raw-invalid.json
grep -q '"verdict":"invalid_signature"' raw-invalid.json

cp raw.bin raw-unsigned.bin
run_expect 2 "$VERIFY" raw-unsigned.bin --trust pki/root.pem \
  --json raw-missing.json
grep -q '"verdict":"missing_signature"' raw-missing.json

echo "integration tests passed"
