package rotation

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

// Console orchestrates key rotations on top of a Store, a KeyStore and the
// known services. All state changes are journaled.
type Console struct {
	store    *Store
	keys     KeyStore
	services ServiceRegistry
	sink     EventSink
}

// NewConsole wires the rotation console.
func NewConsole(store *Store, keys KeyStore, services ServiceRegistry, sink EventSink) *Console {
	return &Console{store: store, keys: keys, services: services, sink: sink}
}

func newRotationID() string {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		panic(fmt.Errorf("rotation: cannot generate id: %w", err))
	}
	return "rot-" + hex.EncodeToString(buf)
}

// Start creates a new key version and opens a rotation in the initial stage.
// The previous active key remains fully readable; the new key is added but is
// not yet active.
func (c *Console) Start(ctx context.Context) (*Rotation, error) {
	versions, err := c.keys.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("rotation: list key versions: %w", err)
	}
	oldVersion := 0
	for _, v := range versions {
		if v.Active {
			oldVersion = v.Version
		}
	}
	material, err := GenerateKey()
	if err != nil {
		return nil, err
	}
	newVersion, err := c.keys.Create(ctx, material)
	if err != nil {
		return nil, fmt.Errorf("rotation: create new key: %w", err)
	}
	r := &Rotation{
		ID:            newRotationID(),
		Status:        StatusInProgress,
		CurrentStage:  StageGenerate,
		PreviousStage: "",
		OldVersion:    oldVersion,
		NewVersion:    newVersion,
	}
	if err := c.store.CreateRotation(ctx, r); err != nil {
		return nil, fmt.Errorf("rotation: persist rotation: %w", err)
	}
	c.record(ctx, r, "start", fmt.Sprintf("new key version %d created from old version %d", newVersion, oldVersion), true)
	return r, nil
}

// Get loads rotation state.
func (c *Console) Get(ctx context.Context, id string) (*Rotation, error) {
	return c.store.GetRotation(ctx, id)
}

// List returns every rotation, newest first.
func (c *Console) List(ctx context.Context) ([]*Rotation, error) {
	return c.store.ListRotations(ctx)
}

// Journal returns the full audit trail of a rotation.
func (c *Console) Journal(ctx context.Context, id string) ([]*JournalEvent, error) {
	return c.store.ListEvents(ctx, id)
}

func (c *Console) record(ctx context.Context, r *Rotation, action, detail string, success bool) {
	ev := JournalEvent{
		RotationID: r.ID,
		Stage:      r.CurrentStage,
		Action:     action,
		Detail:     detail,
		Success:    success,
	}
	if _, err := c.store.AppendEvent(ctx, ev); err != nil {
		// Journaling must never silently disappear; surface it through the
		// optional sink as well.
		c.emit(ctx, Event{RotationID: r.ID, Stage: r.CurrentStage, Action: "journal_error", Detail: err.Error(), Success: false})
		return
	}
	c.emit(ctx, Event{RotationID: r.ID, Stage: r.CurrentStage, Action: action, Detail: detail, Success: success})
}

func (c *Console) emit(ctx context.Context, ev Event) {
	if c.sink != nil {
		c.sink.Record(ctx, ev)
	}
}
