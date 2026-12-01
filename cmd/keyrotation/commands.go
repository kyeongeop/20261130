package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"keyrotation/internal/rotation"
)

func (a *app) writeJSON(v any) {
	enc := json.NewEncoder(a.out)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func (a *app) cmdStart(ctx context.Context) int {
	r, err := a.console.Start(ctx)
	if err != nil {
		return a.fail(err)
	}
	a.writeJSON(rotationView{r, a.keyStates(ctx)})
	return 0
}

func (a *app) cmdAdvance(ctx context.Context, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(a.out, "advance requires <rotation-id>")
		return 2
	}
	r, err := a.console.Advance(ctx, args[0])
	if err != nil {
		return a.failWithRotation(r, err)
	}
	a.writeJSON(rotationView{r, a.keyStates(ctx)})
	return 0
}

func (a *app) cmdRollback(ctx context.Context, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(a.out, "rollback requires <rotation-id>")
		return 2
	}
	r, err := a.console.Rollback(ctx, args[0])
	if err != nil {
		return a.failWithRotation(r, err)
	}
	a.writeJSON(rotationView{r, a.keyStates(ctx)})
	return 0
}

func (a *app) cmdStatus(ctx context.Context, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(a.out, "status requires <rotation-id>")
		return 2
	}
	r, err := a.console.Get(ctx, args[0])
	if err != nil {
		return a.fail(err)
	}
	a.writeJSON(rotationView{r, a.keyStates(ctx)})
	return 0
}

func (a *app) cmdJournal(ctx context.Context, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(a.out, "journal requires <rotation-id>")
		return 2
	}
	events, err := a.console.Journal(ctx, args[0])
	if err != nil {
		return a.fail(err)
	}
	a.writeJSON(events)
	return 0
}

func (a *app) cmdRecovery(ctx context.Context, args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(a.out, "recovery requires <rotation-id> [resolve <note>]")
		return 2
	}
	id := args[0]
	if len(args) >= 2 && args[1] == "resolve" {
		note := "operator resolved manually"
		if len(args) >= 3 {
			note = args[2]
		}
		task, err := a.console.ResolveRecovery(ctx, id, note)
		if err != nil {
			return a.fail(err)
		}
		a.writeJSON(task)
		return 0
	}
	task, err := a.console.RecoveryTask(ctx, id)
	if err != nil {
		return a.fail(err)
	}
	a.writeJSON(task)
	return 0
}

// failWithRotation keeps the latest rotation state visible even when a
// command returns an error, which matters for the manual recovery branch.
func (a *app) failWithRotation(r *rotation.Rotation, err error) int {
	payload := map[string]any{"error": err.Error()}
	if r != nil {
		payload["rotation"] = r
	}
	if errors.Is(err, rotation.ErrManualRecoveryRequired) {
		payload["blocked"] = true
		payload["next_step"] = "use the manual recovery workflow; automatic rollback is blocked"
	}
	a.writeJSON(payload)
	return 1
}

func (a *app) fail(err error) int {
	a.writeJSON(map[string]any{"error": err.Error()})
	return 1
}

type keyStateView struct {
	Version   int  `json:"version"`
	Active    bool `json:"active"`
	ReadOpen  bool `json:"read_open"`
	Destroyed bool `json:"destroyed"`
}

type rotationView struct {
	Rotation *rotation.Rotation `json:"rotation"`
	Keys     []keyStateView     `json:"keys"`
}

func (a *app) keyStates(ctx context.Context) []keyStateView {
	versions, err := a.keys.List(ctx)
	if err != nil {
		return nil
	}
	out := make([]keyStateView, 0, len(versions))
	for _, v := range versions {
		out = append(out, keyStateView{
			Version:   v.Version,
			Active:    v.Active,
			ReadOpen:  v.ReadOpen,
			Destroyed: v.Destroyed,
		})
	}
	return out
}
