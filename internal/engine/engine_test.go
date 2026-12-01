package engine_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"keyconsole/internal/engine"
	_ "keyconsole/internal/filedrv"
	"keyconsole/internal/notify"
	"keyconsole/internal/secure"
	"keyconsole/internal/store"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time { return c.t }

type captureNotifier struct{ sent []int64 }

func (n *captureNotifier) Send(_ context.Context, _ *store.Key, r *store.Reminder) error {
	n.sent = append(n.sent, r.ID)
	return nil
}

type harness struct {
	db        *sql.DB
	st        *store.Store
	eng       *engine.Engine
	clock     *fakeClock
	notifier  *captureNotifier
	masterKey []byte
}

func newHarness(t *testing.T, start time.Time) *harness {
	t.Helper()
	path := filepath.Join(t.TempDir(), "db.json")
	db, err := sql.Open("keyfile", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	st := store.New(db)
	if err := st.Migrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	masterKey := make([]byte, 32)
	for i := range masterKey {
		masterKey[i] = byte(i + 1)
	}
	clock := &fakeClock{t: start}
	notifier := &captureNotifier{}
	eng := engine.New(st, notifier, clock, masterKey, testLogger(t))
	return &harness{db: db, st: st, eng: eng, clock: clock, notifier: notifier, masterKey: masterKey}
}

func (h *harness) createKey(t *testing.T, severity string, expiresAt time.Time, leadSec int64) *store.Key {
	t.Helper()
	id, err := h.st.CreateKey(&store.Key{
		Name:            "svc-" + severity,
		Owner:           "alice",
		SecretCipher:    "cipher",
		Severity:        severity,
		RotationLeadSec: leadSec,
		ExpiresAt:       expiresAt,
	})
	if err != nil {
		t.Fatalf("create key: %v", err)
	}
	key, err := h.st.GetKey(id)
	if err != nil {
		t.Fatalf("load key: %v", err)
	}
	return key
}

func TestTickDeliversDueReminderAndSuppressesDuringSilence(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	h := newHarness(t, now)

	// Deadline 6h from the fixed clock; the first tick only schedules.
	expires := now.Add(30 * time.Hour)
	key := h.createKey(t, notify.SeverityHigh, expires, 24*60*60)

	if err := h.eng.Tick(context.Background()); err != nil {
		t.Fatalf("tick: %v", err)
	}
	if len(h.notifier.sent) != 0 {
		t.Fatal("no reminder should fire before its scheduled time")
	}

	// Acknowledge with an excessive silence window; it must be clamped to
	// exactly one tier period.
	token := secure.OwnerToken(h.masterKey, "1", key.Owner)
	huge := 100 * notify.SilenceCap(key.Severity)
	ack, err := h.eng.Acknowledge(key.ID, key.Owner, token, huge)
	if err != nil {
		t.Fatalf("acknowledge: %v", err)
	}
	if ack.GrantedSec != int64(notify.SilenceCap(key.Severity).Seconds()) {
		t.Fatalf("granted = %ds, want cap %ds",
			ack.GrantedSec, int64(notify.SilenceCap(key.Severity).Seconds()))
	}

	// Advance past the deadline while still inside the silence window and
	// confirm the due reminder is suppressed rather than delivered.
	h.clock.t = now.Add(7 * time.Hour)
	deliveredBefore := len(h.notifier.sent)
	if err := h.eng.Tick(context.Background()); err != nil {
		t.Fatalf("tick: %v", err)
	}
	if len(h.notifier.sent) != deliveredBefore {
		t.Fatal("reminder was delivered during active silence window")
	}

	reminders, err := h.st.ListRemindersByKey(key.ID)
	if err != nil {
		t.Fatalf("list reminders: %v", err)
	}
	sawSuppressed := false
	for _, r := range reminders {
		if r.Status == notify.StatusSuppressed {
			sawSuppressed = true
		}
	}
	if !sawSuppressed {
		t.Fatal("expected at least one suppressed reminder")
	}

	// After the silence window expires, the next overdue reminder fires.
	h.clock.t = ack.SilenceUntil.Add(time.Second)
	if err := h.eng.Tick(context.Background()); err != nil {
		t.Fatalf("tick: %v", err)
	}
	status, err := h.eng.SilenceStatusFor(key.ID)
	if err != nil {
		t.Fatalf("silence status: %v", err)
	}
	if status.Active {
		t.Fatal("silence must end after one period")
	}
	if len(h.notifier.sent) <= deliveredBefore {
		t.Fatal("reminders must resume once the silence window ends")
	}
}

func TestInvalidOwnerTokenRejected(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	h := newHarness(t, now)
	key := h.createKey(t, notify.SeverityStandard, now.Add(72*time.Hour), 24*60*60)

	if _, err := h.eng.Acknowledge(key.ID, key.Owner, "wrong-token", time.Hour); err != engine.ErrInvalidToken {
		t.Fatalf("err = %v, want ErrInvalidToken", err)
	}
}

func TestOverdueRemindersCreatedAfterDeadline(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	h := newHarness(t, now)
	// Deadline 12h ago for a critical key (6h overdue cadence), and the
	// key itself expires now so an expired reminder exists as well.
	expires := now
	key := h.createKey(t, notify.SeverityCritical, expires, 24*60*60)

	if err := h.eng.Tick(context.Background()); err != nil {
		t.Fatalf("tick: %v", err)
	}
	reminders, err := h.st.ListRemindersByKey(key.ID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	sawOverdue := false
	for _, r := range reminders {
		if r.Kind == notify.KindOverdue || r.Kind == notify.KindExpired {
			sawOverdue = true
		}
	}
	if !sawOverdue {
		t.Fatal("expected an overdue reminder once the deadline passed")
	}
}

func TestOverdueRemindersDoNotFloodAcrossTicks(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	h := newHarness(t, now)
	// Critical key already overdue; overdue cadence is 6h.
	key := h.createKey(t, notify.SeverityCritical, now, 24*60*60)

	for i := 0; i < 5; i++ {
		if err := h.eng.Tick(context.Background()); err != nil {
			t.Fatalf("tick %d: %v", i, err)
		}
	}
	reminders, err := h.st.ListRemindersByKey(key.ID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	overdue := 0
	for _, r := range reminders {
		if r.Kind == notify.KindOverdue || r.Kind == notify.KindExpired {
			overdue++
		}
	}
	if overdue != 1 {
		t.Fatalf("overdue reminders after 5 same-instant ticks = %d, want 1", overdue)
	}

	// After one full cadence, exactly one more overdue reminder appears.
	h.clock.t = now.Add(6*time.Hour + time.Second)
	if err := h.eng.Tick(context.Background()); err != nil {
		t.Fatalf("tick: %v", err)
	}
	reminders, _ = h.st.ListRemindersByKey(key.ID)
	overdue = 0
	for _, r := range reminders {
		if r.Kind == notify.KindOverdue || r.Kind == notify.KindExpired {
			overdue++
		}
	}
	if overdue != 2 {
		t.Fatalf("overdue reminders after one cadence = %d, want 2", overdue)
	}
}
