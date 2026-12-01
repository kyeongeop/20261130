# Independent Verification Checklist

> Package status: **COMPLETE**  
> Label: `fuzz-lab-20261130`  
> Created (UTC): `2026-12-01T02:50:44Z`  
> Package root: `/home/hj/userfeedback3/uid6-0019/evidence-out`

A checked box is only valid after the command or review is
performed against this package. A missing item is blocking.

## 1. Package integrity

- [ ] Change to the package root: `cd '/home/hj/userfeedback3/uid6-0019/evidence-out'`
- [ ] Run `sha256sum --check --strict SHA256SUMS`; every line must report `OK`.
- [ ] Confirm that `SHA256SUMS` was received over a trusted channel or has a detached signature. The checksum file cannot authenticate itself.
- [ ] Confirm `manifest.json`, `CHECKLIST.md`, and `binary-digest.txt` are listed in `SHA256SUMS`.

## 2. Inventory and missing evidence

- [ ] Open `manifest.json` and verify every required role has `status` equal to `present` or `missing`, with no other value.
- [ ] For every `missing` entry, locate its `.missing.txt` marker or missing digest record and confirm the stated reason.
- [ ] Do not approve the fuzzing conclusion while any required entry is `missing`.

- [ ] `run_configuration` is present. Verify SHA-256 `41b81188c9633152dff055a3ab2143ca1bdbd68e1b690e6ba6cb5fb454a836bc` and size 1222 bytes at `artifacts/run-config.json`.
- [ ] `crash_log` is present. Verify SHA-256 `e4d7efc773319bdf7393a618baa0aee785a0e1fe16201ec0bdfe1118a8bf5a42` and size 6660 bytes at `artifacts/crash.log`.
- [ ] `minimized_input` is present. Verify SHA-256 `d797728512212fb4e575a9daaa95722e0f047f0d128dc3e637d11bcf16bc9371` and size 5 bytes at `artifacts/minimized-input.bin`.
- [ ] `statistics` is present. Verify SHA-256 `ead3a1ef3cce831efc6d6a0084e746a514bccfd4841bc77ecc9bfaf1f5a0d95f` and size 238 bytes at `artifacts/statistics.txt`.
- [ ] `binary_digest` is present. Verify SHA-256 `d19078cdd96d36b774bee8ba82938bdec0018f31aa112a4319b75a6d01008b96` and size 2196448 bytes at `binary-digest.txt`.

## 3. Run configuration review

- [ ] Review `artifacts/run-config.json` and confirm the fuzz command, corpus, dictionary, run count, timeout, and artifact prefix are recorded.
- [ ] Confirm the build uses C++20 and Clang/libFuzzer with both AddressSanitizer and UndefinedBehaviorSanitizer.
- [ ] Confirm the recorded compiler, flags, environment variables, and binary path match the reviewed test run.

## 4. Crash and minimized input reproduction

- [ ] Inspect `artifacts/crash.log` and record the sanitizer error class, top stack frame, and exit code.
- [ ] Verify the minimized input is 5 bytes with SHA-256 `d797728512212fb4e575a9daaa95722e0f047f0d128dc3e637d11bcf16bc9371`.
- [ ] Reproduce from the reviewed binary:

```sh
ASAN_OPTIONS=abort_on_error=1:detect_leaks=0:symbolize=1 \
UBSAN_OPTIONS=halt_on_error=1:print_stacktrace=1 \
'/home/hj/userfeedback3/uid6-0019/build/fuzz_target' 'artifacts/minimized-input.bin'
```
- [ ] Confirm the reproduced sanitizer report matches the provided crash log. A different crash is a new finding, not confirmation of this one.

## 5. Binary digest review

- [ ] Run `sha256sum -- '/home/hj/userfeedback3/uid6-0019/build/fuzz_target'` and compare it with `d19078cdd96d36b774bee8ba82938bdec0018f31aa112a4319b75a6d01008b96` in `binary-digest.txt`.
- [ ] Confirm the binary size is 2196448 bytes and that the binary matches the binary used for the crash reproduction.
- [ ] Record binary provenance (build target, commit, compiler, and sanitizer runtime versions) in the review notes.

## 6. Fuzzing statistics review

- [ ] Review `artifacts/statistics.txt` and record executed units, run time, coverage, features, and crash count.
- [ ] Confirm the statistics correspond to the command and binary recorded in the run configuration.
- [ ] Re-run the recorded configuration when practical and explain any differences in corpus growth or coverage.

## 7. Review decision

- [ ] Mark the conclusion `REPRODUCED` only when all required evidence is present, integrity checks pass, and the minimized input reproduces the same sanitizer finding.
- [ ] Mark the conclusion `INCOMPLETE` if any item is missing or cannot be independently verified.
- [ ] Record reviewer name, review time (UTC), commands run, observed output, and any deviations from the configuration.
