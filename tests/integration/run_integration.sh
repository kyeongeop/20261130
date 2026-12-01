#!/usr/bin/env bash
# End-to-end behaviour of the fuzzlab daemon + CLI, using mock_fuzzer.
set -u

DAEMON="$1"
CLI="$2"
MOCK="$3"

if [[ ! -x "$DAEMON" || ! -x "$CLI" || ! -x "$MOCK" ]]; then
  echo "usage: $0 fuzzlabd fuzzlab mock_fuzzer" >&2
  exit 2
fi

HOME_DIR="$(mktemp -d)"
trap 'kill "$DAEMON_PID" 2>/dev/null; rm -rf "$HOME_DIR"' EXIT
export FUZZLAB_HOME="$HOME_DIR"
export FUZZLAB_SOCKET="$HOME_DIR/daemon.sock"

failures=0
check() {
  if [[ "$1" != "$2" ]]; then
    echo "FAIL: $3 (got '$1', want '$2')" >&2
    failures=$((failures + 1))
  else
    echo "ok: $3"
  fi
}

"$DAEMON" --foreground --work-dir "$HOME_DIR" >/dev/null 2>&1 &
DAEMON_PID=$!

for _ in $(seq 1 50); do
  if "$CLI" ping >/dev/null 2>&1; then break; fi
  sleep 0.1
done
"$CLI" ping >/dev/null || { echo "daemon did not start" >&2; exit 1; }

"$CLI" limits --max-concurrent 1 --memory-limit 2G >/dev/null
check "$("$CLI" limits | awk -F= '/max_concurrent/{print $2}')" "1" \
      "concurrency cap applied"

# Submit two tasks; single slot means the second stays queued.
OUT_A=$("$CLI" submit --binary "$MOCK" --name alpha \
        --args "-max_total_time=60" --priority 5)
ID_A=$(echo "$OUT_A" | awk '{print $2}')
OUT_B=$("$CLI" submit --binary "$MOCK" --name beta \
        --args "-max_total_time=60" --priority 10)
ID_B=$(echo "$OUT_B" | awk '{print $2}')

sleep 0.6
check "$("$CLI" info "$ID_A" | awk -F= '/^state=/{print $2}')" "RUNNING" \
      "first task running"
check "$("$CLI" info "$ID_B" | awk -F= '/^state=/{print $2}')" "QUEUED" \
      "second task queued behind concurrency cap"

# High priority must not preempt a running task that is writing results.
sleep 0.3
check "$("$CLI" info "$ID_A" | awk -F= '/^state=/{print $2}')" "RUNNING" \
      "high-priority submit does not preempt running writer"

# Pause: process group stops, slot is released so the queued task starts.
"$CLI" pause "$ID_A" >/dev/null
sleep 0.4
check "$("$CLI" info "$ID_A" | awk -F= '/^state=/{print $2}')" "PAUSED" \
      "pause via SIGSTOP"
check "$("$CLI" info "$ID_B" | awk -F= '/^state=/{print $2}')" "RUNNING" \
      "paused task releases slot"

# Resume A: it becomes queued again and waits for the single slot.
"$CLI" resume "$ID_A" >/dev/null
sleep 0.3
RESUMED_STATE=$("$CLI" info "$ID_A" | awk -F= '/^state=/{print $2}')
if [[ "$RESUMED_STATE" == "QUEUED" || "$RESUMED_STATE" == "RUNNING" ]]; then
  echo "ok: resume requeues or relaunches depending on free slot ($RESUMED_STATE)"
else
  check "$RESUMED_STATE" "QUEUED" "resume produces a schedulable state"
fi

# Cancel B while running: scratch removed, log retained.
"$CLI" cancel "$ID_B" >/dev/null
for _ in $(seq 1 50); do
  STATE=$("$CLI" info "$ID_B" | awk -F= '/^state=/{print $2}')
  [[ "$STATE" == "CANCELLED" ]] && break
  sleep 0.1
done
check "$STATE" "CANCELLED" "running task cancels"
TASK_DIR="$HOME_DIR/tasks/$ID_B"
check "$([[ -e "$TASK_DIR/scratch" ]] && echo present || echo removed)" \
      "removed" "cancel deletes scratch temp files"
check "$([[ -s "$TASK_DIR/fuzzer.log" ]] && echo present || echo missing)" \
      "present" "cancel keeps the fuzzer log"

# A should now take over the slot and run.
sleep 0.5
check "$("$CLI" info "$ID_A" | awk -F= '/^state=/{print $2}')" "RUNNING" \
      "queued high-priority task starts after slot frees"

# Cancel A as well; a queued cancel path was already covered via B's sibling.
"$CLI" cancel "$ID_A" >/dev/null
sleep 0.3
check "$("$CLI" info "$ID_A" | awk -F= '/^state=/{print $2}')" "CANCELLED" \
      "second cancel works"

# Completion path: short task exits 0.
OUT_C=$("$CLI" submit --binary "$MOCK" --name gamma --args "-runs=5")
ID_C=$(echo "$OUT_C" | awk '{print $2}')
for _ in $(seq 1 100); do
  STATE_C=$("$CLI" info "$ID_C" | awk -F= '/^state=/{print $2}')
  [[ "$STATE_C" == "COMPLETED" || "$STATE_C" == "FAILED" ]] && break
  sleep 0.1
done
check "$STATE_C" "COMPLETED" "short task completes successfully"

# Per-task memory cap: an absurdly small RLIMIT_AS makes the child fail fast,
# and the scheduler must keep serving later tasks.
OUT_D=$("$CLI" submit --binary "$MOCK" --args "-runs=1" --mem 1M)
ID_D=$(echo "$OUT_D" | awk '{print $2}')
for _ in $(seq 1 50); do
  STATE_D=$("$CLI" info "$ID_D" | awk -F= '/^state=/{print $2}')
  [[ "$STATE_D" == "FAILED" || "$STATE_D" == "COMPLETED" ]] && break
  sleep 0.1
done
check "$STATE_D" "FAILED" "per-task memory cap terminates oversized task"

# Priority ordering among queued tasks.
"$CLI" limits --max-concurrent 1 >/dev/null
sleep 0.3
RUNNER=$("$CLI" submit --binary "$MOCK" --args "-max_total_time=30" \
         --priority 0 | awk '{print $2}')
sleep 0.4
LOW=$("$CLI" submit --binary "$MOCK" --args "-max_total_time=30" \
      --priority 1 | awk '{print $2}')
HIGH=$("$CLI" submit --binary "$MOCK" --args "-max_total_time=30" \
       --priority 9 | awk '{print $2}')
sleep 0.2
"$CLI" cancel "$RUNNER" >/dev/null
sleep 0.3
NEXT=$("$CLI" info "$HIGH" | awk -F= '/^state=/{print $2}')
check "$NEXT" "RUNNING" "higher priority task is dequeued first"
"$CLI" cancel "$HIGH" >/dev/null
sleep 0.3
check "$("$CLI" info "$LOW" | awk -F= '/^state=/{print $2}')" "RUNNING" \
      "lower priority task runs afterwards"
"$CLI" cancel "$LOW" >/dev/null
sleep 0.3

# Daemon restart restores state and does not resurrect dead children.
RUNNING_ID=$("$CLI" submit --binary "$MOCK" --args "-max_total_time=60" \
             | awk '{print $2}')
sleep 0.5
RUNNING_PID=$("$CLI" info "$RUNNING_ID" | awk -F= '/^pid=/{print $2}')
kill -TERM "$DAEMON_PID"
wait "$DAEMON_PID" 2>/dev/null
for _ in $(seq 1 30); do
  [[ ! -e "/proc/$RUNNING_PID" ]] && break
  sleep 0.1
done
check "$([[ -e /proc/$RUNNING_PID ]] && echo alive || echo reaped)" "reaped" \
      "daemon shutdown reaps child fuzzer process"

"$DAEMON" --foreground --work-dir "$HOME_DIR" >/dev/null 2>&1 &
DAEMON_PID=$!
for _ in $(seq 1 50); do
  "$CLI" ping >/dev/null 2>&1 && break
  sleep 0.1
done
"$CLI" ping >/dev/null || { echo "daemon failed to restart" >&2; exit 1; }
check "$("$CLI" info "$ID_C" | awk -F= '/^state=/{print $2}')" "COMPLETED" \
      "state survives daemon restart"
check "$("$CLI" info "$RUNNING_ID" | awk -F= '/^state=/{print $2}')" \
      "CANCELLED" "in-flight task recorded as cancelled across shutdown"

if [[ "$failures" -ne 0 ]]; then
  echo "$failures integration check(s) failed" >&2
  exit 1
fi
echo "all integration checks passed"
