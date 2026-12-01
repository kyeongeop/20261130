# Fuzz Evidence Package

- Status: **COMPLETE**
- Label: `fuzz-lab-20261130`
- Created (UTC): `2026-12-01T02:50:44Z`
- Package root: `/home/hj/userfeedback3/uid6-0019/evidence-out`
- Generator: fuzz-evidence 0.1.0

## Evidence inventory

| Role | Status | Package location | SHA-256 |
|---|---|---|---|
| run_configuration | present | `artifacts/run-config.json` | 41b81188c9633152dff055a3ab2143ca1bdbd68e1b690e6ba6cb5fb454a836bc |
| crash_log | present | `artifacts/crash.log` | e4d7efc773319bdf7393a618baa0aee785a0e1fe16201ec0bdfe1118a8bf5a42 |
| minimized_input | present | `artifacts/minimized-input.bin` | d797728512212fb4e575a9daaa95722e0f047f0d128dc3e637d11bcf16bc9371 |
| statistics | present | `artifacts/statistics.txt` | ead3a1ef3cce831efc6d6a0084e746a514bccfd4841bc77ecc9bfaf1f5a0d95f |
| binary_digest | present | `binary-digest.txt` | d19078cdd96d36b774bee8ba82938bdec0018f31aa112a4319b75a6d01008b96 |

## Missing evidence

All required evidence roles are present. The exporter removes stale markers on every run, so no `missing/` entries apply to this package.

## Binary digest

```
algorithm: sha256
status: present
source: "/home/hj/userfeedback3/uid6-0019/build/fuzz_target"
size_bytes: 2196448
sha256: d19078cdd96d36b774bee8ba82938bdec0018f31aa112a4319b75a6d01008b96
```

## Verification

Use `CHECKLIST.md` as an independent review checklist, then run:

```sh
cd "/home/hj/userfeedback3/uid6-0019/evidence-out"
sha256sum --check --strict SHA256SUMS
```
