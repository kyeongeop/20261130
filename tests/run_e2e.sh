#!/usr/bin/env bash
#
# End-to-end coverage-budget checks. Each scenario runs in an isolated work
# directory and asserts on the persisted checkpoint, so the test doubles as
# documentation of the on-disk contract.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BUILD_DIR="${ROOT_DIR}/build/clang"
SUPERVISOR="${BUILD_DIR}/coverage-budget-supervisor"
WORK_ROOT="${ROOT_DIR}/build/e2e-work"
FAILURES=0

# Start from a clean slate so repeated runs (including via ctest) are
# deterministic and never inherit an old checkpoint or corpus.
find "${WORK_ROOT}" -mindepth 1 -delete 2>/dev/null || true
mkdir -p "${WORK_ROOT}"

check() {
  local description="$1"
  shift
  if "$@"; then
    echo "PASS: ${description}"
  else
    echo "FAIL: ${description}"
    FAILURES=$((FAILURES + 1))
  fi
}

checkpoint_field() {
  python3 - "$1" "$2" <<'PY'
import json, sys
data = json.load(open(sys.argv[1]))
path = sys.argv[2].split(".")
node = data
for part in path:
    node = node[int(part)] if part.isdigit() else node[part]
print(node)
PY
}

run_case() {
  local name="$1" budget_json="$2"
  local dir="${WORK_ROOT}/${name}"
  mkdir -p "${dir}"
  local cfg="${dir}/config.json"
  python3 - "$budget_json" "$dir" <<'PY' > "$cfg"
import json, sys
config = json.loads(sys.argv[1])
work = sys.argv[2]
config["corpus_dir"] = work + "/corpus"
config["artifacts_dir"] = work + "/artifacts"
config["checkpoint_dir"] = work + "/checkpoints"
print(json.dumps(config, indent=2))
PY
  "$SUPERVISOR" --config "$cfg" --rounds 1 > "${dir}/run.log" 2>&1 || true
  echo "${dir}/checkpoints/lab_checkpoint.json"
}

# 1. Time budget stops cleanly with exit code 0.
CP_TIME=$(run_case "time" '{
  "fuzzer_binary":"'${BUILD_DIR}'/state_machine",
  "budget":{"max_total_time_sec":2,"max_executions":100000000}}')
check "time budget reason" test "$(checkpoint_field "$CP_TIME" rounds.0.stop_reason)" = time_budget
check "time budget exit code" test "$(checkpoint_field "$CP_TIME" rounds.0.exit_code)" -eq 0

# 2. Coverage stall budget stops through the supervisor.
CP_STALL=$(run_case "stall" '{
  "fuzzer_binary":"'${BUILD_DIR}'/state_machine",
  "budget":{"max_total_time_sec":30,"max_executions":100000000,
            "coverage_stall_sec":2}}')
check "coverage stall reason" test "$(checkpoint_field "$CP_STALL" rounds.0.stop_reason)" = coverage_stall

# 3. Memory budget produces an oom artifact and the right reason.
CP_OOM=$(run_case "oom" '{
  "fuzzer_binary":"'${BUILD_DIR}'/oom_allocator",
  "budget":{"max_total_time_sec":20,"rss_limit_mb":120}}')
check "memory budget reason" test "$(checkpoint_field "$CP_OOM" rounds.0.stop_reason)" = memory_budget
check "oom artifact recorded" test "$(checkpoint_field "$CP_OOM" rounds.0.artifacts.0.kind)" = oom

# 4. Crash finding is persisted with a crash reproducer.
CP_CRASH=$(run_case "crash" '{
  "fuzzer_binary":"'${BUILD_DIR}'/message_parser",
  "seed_corpus_dir":"'${ROOT_DIR}'/seeds/message-parser",
  "budget":{"max_total_time_sec":30,"max_executions":5000000}}')
check "crash reason" test "$(checkpoint_field "$CP_CRASH" rounds.0.stop_reason)" = crash
check "crash artifact recorded" test "$(checkpoint_field "$CP_CRASH" rounds.0.artifacts.0.kind)" = crash

# 5. Resume: re-running the stall case adds another round to the same
# checkpoint and reuses the already-discovered corpus.
STALL_DIR="${WORK_ROOT}/stall"
RESUME_LOG="${STALL_DIR}/run2.log"
"$SUPERVISOR" --config "$STALL_DIR/config.json" --rounds 1 \
  > "$RESUME_LOG" 2>&1 || true
check "resume accumulates to round 2" test \
  "$(checkpoint_field "$CP_STALL" completed_rounds)" -eq 2
check "resume log mentions checkpoint" \
  grep -q "resumed from checkpoint" "$RESUME_LOG"

echo "----------------------------------------"
if [[ $FAILURES -eq 0 ]]; then
  echo "all e2e checks passed"
  exit 0
fi
echo "${FAILURES} e2e check(s) failed"
exit 1
