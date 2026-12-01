# Firmware Inventory & Release System — Embedded Credential Index

Firmware images frequently ship with default passwords, test tokens, cloud
keys or private keys baked into configuration files, source trees and nested
archives. This tool builds an **embedded credential index** for a firmware
file, an archive or a source tree. It scores every finding from its
credential type, variable name, file path, inferred purpose and value
strength, shows evidence snippets, and **masks full values by default**.

Repeated values are merged into one index entry keyed by the SHA-256 of the
normalized value, while every source location (path, line, column, variable
and redacted evidence) is retained on the entry.

## Build

The implementation uses C++20, CMake, `std::filesystem` and libarchive. It
depends only on the system C++ runtime, libarchive, and source code inside
this repository (SHA-256 and JSON serialization are self-contained).

```sh
# System where libarchive-dev is installed normally:
cmake -S . -B build
cmake --build build -j

# System without the development package: point LIBARCHIVE_ROOT at a prefix
# that contains include/archive.h and lib/libarchive:
cmake -S . -B build -DLIBARCHIVE_ROOT=/path/to/libarchive-prefix
cmake --build build -j

ctest --test-dir build --output-on-failure
```

## Usage

```sh
# JSON report on stdout, secret values masked (the default)
./build/firmware-credential-index path/to/firmware.bin
./build/firmware-credential-index -f text -o report.txt path/to/source-tree

# Tar, tar.gz, zip and similar archives are expanded with libarchive, and
# nested archives are traversed recursively up to a depth limit.
./build/firmware-credential-index firmware.tar.gz

# Full values are opt-in only; reports remain masked unless --reveal is set
./build/firmware-credential-index --reveal firmware.zip
```

Options:

- `-o, --output <file>` write the report to a file instead of stdout.
- `-f, --format <json|text>` report format (defaults to JSON).
- `--reveal` include full secret values (off by default).
- `--no-entropy` disable the high-entropy string heuristic.
- `--max-file <mb>` per-file / per-archive-member size limit.

## Scoring Model

Each finding receives a 0-100 weighted score from five dimensions, plus
small bonuses for high-signal combinations. The point breakdown is stored on
each entry so the ranking is explainable.

| Dimension        | Weight | Examples that raise the score |
|------------------|--------|-------------------------------|
| Type             | 25     | private key, AWS credential, API token |
| Variable name    | 20     | `password`, `token`, `aws_secret_access_key` |
| File path        | 20     | `default/`, `factory/`, `debug/` rank above `tests/` |
| Purpose          | 25     | default login / debug backdoor / cloud access |
| Value strength   | 10     | long, multi-character-class secrets; weak defaults stay low |

Severity bands: `critical` (>=85), `high` (>=70), `medium` (>=45),
otherwise `low`. When a value appears in several places, the merged entry
keeps the strongest breakdown and every source location.

## Masking

- Values keep a two-character prefix and suffix for triage (very short
  values collapse entirely); the full secret is never printed by default.
- Evidence snippets have every occurrence of the secret replaced by the same
  mask before they leave the process.
- JSON reports carry `masked_value` plus a SHA-256 `value_hash`; the raw
  `value` field is only present when `--reveal` is used.

## Project Layout

```
include/fwcidx/      Public types and module interfaces
src/                 Detection, scoring, masking, archive walk, reports, CLI
tests/               Unit tests, CTest end-to-end driver and fixtures
CMakeLists.txt       Build definition with explicit libarchive discovery
```
