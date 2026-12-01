#!/usr/bin/env bash
#
# Run the libFuzzer target, minimize any crash, and export a review-ready
# evidence package with fuzz-evidence. Only standard user-space tools
# (bash, coreutils, clang's libFuzzer runtime) are required.
#
# Usage:
#   scripts/run_fuzz_evidence.sh [--runs N] [--label NAME] [--out DIR]
#                                [--target PATH] [--corpus DIR]
#                                [--dict PATH] [--keep-going]
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
RUNS=2000
TIMEOUT=10
LABEL="fuzz-lab-$(date -u +%Y%m%d)"
WORKDIR="${TMPDIR:-/tmp}/fuzz-evidence-run-$$"
PACKAGE_DIR="${REPO_ROOT}/evidence-out"
TARGET="${REPO_ROOT}/build/fuzz_target"
EXPORTER="${REPO_ROOT}/build/fuzz-evidence"
CORPUS="${REPO_ROOT}/fuzz/corpus"
DICT="${REPO_ROOT}/fuzz/fuzz.dict"

while [[ $# -gt 0 ]]; do
    case "$1" in
        --runs)
            RUNS="$2"; shift 2 ;;
        --timeout)
            TIMEOUT="$2"; shift 2 ;;
        --label)
            LABEL="$2"; shift 2 ;;
        --workdir)
            WORKDIR="$2"; shift 2 ;;
        --out)
            PACKAGE_DIR="$2"; shift 2 ;;
        --target)
            TARGET="$2"; shift 2 ;;
        --corpus)
            CORPUS="$2"; shift 2 ;;
        --dict)
            DICT="$2"; shift 2 ;;
        -h|--help)
            grep '^#' "$0" | sed 's/^# \{0,1\}//'
            exit 0 ;;
        *)
            echo "unknown argument: $1" >&2; exit 2 ;;
    esac
done

for required in "${TARGET}" "${EXPORTER}"; do
    if [[ ! -x "${required}" ]]; then
        echo "missing executable: ${required}" >&2
        echo "build the project first: cmake -S . -B build && cmake --build build" >&2
        exit 2
    fi
done

mkdir -p "${WORKDIR}/corpus" "${WORKDIR}/artifacts"
cp -a "${CORPUS}/." "${WORKDIR}/corpus/" 2>/dev/null || true

export ASAN_OPTIONS="abort_on_error=1:detect_leaks=0:symbolize=1"
export UBSAN_OPTIONS="halt_on_error=1:print_stacktrace=1"

CLANG_BIN_DIR="$(dirname "$(command -v clang++ 2>/dev/null || echo /usr/bin/clang++)")"
if [[ -x "${CLANG_BIN_DIR}/llvm-symbolizer" ]]; then
    export ASAN_SYMBOLIZER_PATH="${CLANG_BIN_DIR}/llvm-symbolizer"
fi

ARTIFACT_PREFIX="${WORKDIR}/artifacts/"
DICT_ARG=()
if [[ -f "${DICT}" ]]; then
    DICT_ARG=("-dict=${DICT}")
fi

set +e
"${TARGET}" "${WORKDIR}/corpus" \
    -runs="${RUNS}" -timeout="${TIMEOUT}" \
    -artifact_prefix="${ARTIFACT_PREFIX}" \
    "${DICT_ARG[@]}" -print_final_stats=1 \
    >"${WORKDIR}/fuzz.log" 2>&1
FUZZER_EXIT=$?
set -e
cp "${WORKDIR}/fuzz.log" "${WORKDIR}/crash.log"

CRASH_ARTIFACT="$(find "${WORKDIR}/artifacts" -maxdepth 1 -type f \
    -name 'crash-*' | sort | head -n 1 || true)"

MINIMIZED=""
MINIMIZE_EXIT=""
if [[ -n "${CRASH_ARTIFACT}" ]]; then
    mkdir -p "${WORKDIR}/minimize-work"
    cp "${CRASH_ARTIFACT}" "${WORKDIR}/minimize-work/input"
    set +e
    (cd "${WORKDIR}/minimize-work" && \
        "${TARGET}" -minimize_crash=1 -runs=100000 \
            -timeout="${TIMEOUT}" -print_final_stats=1 input \
            >"${WORKDIR}/minimize.log" 2>&1)
    MINIMIZE_EXIT=$?
    set -e
    MINIMIZED="$(find "${WORKDIR}/minimize-work" -maxdepth 1 -type f \
        -name 'minimized-from-*' | sort | head -n 1 || true)"
    if [[ -z "${MINIMIZED}" ]]; then
        # libFuzzer could not shrink it further; the crash artifact is
        # already minimal.
        MINIMIZED="${CRASH_ARTIFACT}"
    fi
fi

# Statistics: libFuzzer writes stat:: lines into fuzz.log when it exits.
grep -E '^stat::|^Done |^configured_runs|^fuzzer_exit_code|^minimizer_exit_code' \
    "${WORKDIR}/fuzz.log" >"${WORKDIR}/statistics.txt" || true
{
    echo "configured_runs: ${RUNS}"
    echo "fuzzer_exit_code: ${FUZZER_EXIT}"
    if [[ -n "${MINIMIZE_EXIT}" ]]; then
        echo "minimizer_exit_code: ${MINIMIZE_EXIT}"
    fi
} >>"${WORKDIR}/statistics.txt"

COMPILER_VERSION="$("$(command -v clang++ || echo clang++)" --version 2>/dev/null \
    | head -n 1 || echo "unknown")"
export WORKDIR LABEL TARGET DICT RUNS TIMEOUT FUZZER_EXIT CRASH_ARTIFACT MINIMIZED COMPILER_VERSION
python3 - "$@" <<PY
import json, os, sys

work = os.environ["WORKDIR"]
config = {
    "schema": "fuzz-evidence.run-config/v1",
    "label": os.environ["LABEL"],
    "fuzzing_engine": "libFuzzer",
    "language_standard": "C++20",
    "compiler": os.environ["COMPILER_VERSION"],
    "target": "fuzz_target",
    "target_path": os.environ["TARGET"],
    "seed_corpus": os.path.join(work, "corpus"),
    "dictionary": os.environ.get("DICT", ""),
    "artifact_prefix": os.path.join(work, "artifacts"),
    "fuzzer_command": " ".join([
        os.environ["TARGET"], os.path.join(work, "corpus"),
        f"-runs={os.environ['RUNS']}",
        f"-timeout={os.environ['TIMEOUT']}",
        f"-artifact_prefix={os.path.join(work, 'artifacts')}/",
        f"-dict={os.environ.get('DICT', '')}",
        "-print_final_stats=1",
    ]),
    "sanitizers": ["address", "undefined"],
    "environment": {
        "ASAN_OPTIONS": os.environ.get("ASAN_OPTIONS", ""),
        "UBSAN_OPTIONS": os.environ.get("UBSAN_OPTIONS", ""),
    },
    "fuzzer_exit_code": int(os.environ["FUZZER_EXIT"]),
    "crash_artifact": os.environ.get("CRASH_ARTIFACT", ""),
    "minimized_input": os.environ.get("MINIMIZED", ""),
}
with open(os.path.join(work, "run-config.json"), "w", encoding="utf-8") as fh:
    json.dump(config, fh, indent=2)
    fh.write("\n")
PY

MISSING_ARGS=()
if [[ -z "${MINIMIZED}" ]]; then
    MISSING_ARGS+=(--missing minimized_input="no crash artifact was produced")
fi

"${EXPORTER}" \
    --label "${LABEL}" \
    --output "${PACKAGE_DIR}" \
    --binary "${TARGET}" \
    --run-config "${WORKDIR}/run-config.json" \
    --crash-log "${WORKDIR}/crash.log" \
    --statistics "${WORKDIR}/statistics.txt" \
    ${MINIMIZED:+--minimized-input "${MINIMIZED}"} \
    "${MISSING_ARGS[@]}"

echo "workdir=${WORKDIR}"
echo "package=${PACKAGE_DIR}"
