// Package executor applies a cleanup checklist: it rewrites stale key
// references in place, records every outcome in the state store, and —
// critically — never reactivates an old key when a cleanup step fails.
package executor

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"rotctl/internal/checklist"
	"rotctl/internal/state"
)

// Executor applies checklist items and records outcomes.
type Executor struct {
	Store *state.Store
}

// Result summarizes one apply run.
type Result struct {
	Done    int
	Failed  int
	Drifted int
	Skipped int
}

// ErrIncomplete is returned (wrapped) when any item did not succeed.
var ErrIncomplete = errors.New("cleanup incomplete: manual follow-up required; old keys remain deactivated")

// Apply executes every pending item in cl, mutating cl in place and
// persisting outcomes to the store. Old keys are transitioned to
// StateDeactivating up front and to StateDeactivated only when every item
// succeeds. On any failure the run stops touching key state altogether:
// the old key is left in its deactivated-forward state and is never
// transitioned back to active.
func (e *Executor) Apply(cl *checklist.Checklist) (Result, error) {
	var res Result
	for _, old := range cl.OldKeys {
		if err := e.Store.EnsureKey(old, state.StateDeactivating); err != nil {
			return res, fmt.Errorf("executor: track old key: %w", err)
		}
	}
	if cl.NewKey != "" {
		if err := e.Store.EnsureKey(cl.NewKey, state.StateActive); err != nil {
			return res, fmt.Errorf("executor: track new key: %w", err)
		}
	}

	for i := range cl.Items {
		it := &cl.Items[i]
		if it.Status != checklist.StatusPending {
			res.Skipped++
			continue
		}
		if err := e.Store.RecordItem(*it); err != nil {
			return res, fmt.Errorf("executor: record item %s: %w", it.ID, err)
		}
		status, itemErr := e.applyItem(it)
		it.Status = status
		if itemErr != nil {
			it.Error = itemErr.Error()
		}
		if err := e.Store.MarkItem(it.ID, status, it.Error); err != nil {
			return res, fmt.Errorf("executor: mark item %s: %w", it.ID, err)
		}
		switch status {
		case checklist.StatusDone:
			res.Done++
		case checklist.StatusDrifted:
			res.Drifted++
		default:
			res.Failed++
		}
	}

	if res.Failed+res.Drifted > 0 {
		// Safety invariant: do NOT reactivate old keys here. They stay
		// deactivating/deactivated; an operator must inspect failures and
		// either re-run cleanup or explicitly force a reactivation.
		return res, fmt.Errorf("%w (%d failed, %d drifted)", ErrIncomplete, res.Failed, res.Drifted)
	}
	for _, old := range cl.OldKeys {
		if err := e.Store.TransitionKey(old, state.StateDeactivated, false); err != nil {
			return res, fmt.Errorf("executor: finalize old key: %w", err)
		}
	}
	return res, nil
}

// applyItem rewrites one file line: it verifies the matched reference is
// still present (drift detection), backs the file up, replaces the stale
// reference with the new key, and re-verifies the line.
func (e *Executor) applyItem(it *checklist.Item) (string, error) {
	data, err := os.ReadFile(it.File)
	if err != nil {
		return checklist.StatusFailed, fmt.Errorf("read: %w", err)
	}
	lines := strings.Split(string(data), "\n")
	if it.Line < 1 || it.Line > len(lines) {
		return checklist.StatusDrifted, fmt.Errorf("line %d out of range (file has %d lines)", it.Line, len(lines))
	}
	idx := it.Line - 1
	if !strings.Contains(lines[idx], it.Matched) {
		return checklist.StatusDrifted, fmt.Errorf("line %d no longer contains %q", it.Line, it.Matched)
	}
	backup := it.File + ".rotbak"
	if err := os.WriteFile(backup, data, 0o600); err != nil {
		return checklist.StatusFailed, fmt.Errorf("backup: %w", err)
	}
	lines[idx] = strings.ReplaceAll(lines[idx], it.Matched, it.ReplaceWith)
	updated := strings.Join(lines, "\n")
	tmp := it.File + ".rottmp"
	if err := os.WriteFile(tmp, []byte(updated), 0o644); err != nil {
		return checklist.StatusFailed, fmt.Errorf("write temp: %w", err)
	}
	if err := os.Rename(tmp, it.File); err != nil {
		os.Remove(tmp)
		return checklist.StatusFailed, fmt.Errorf("rename: %w", err)
	}
	if strings.Contains(lines[idx], it.Matched) {
		return checklist.StatusFailed, fmt.Errorf("post-write verification failed for line %d", it.Line)
	}
	return checklist.StatusDone, nil
}
