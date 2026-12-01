// Package engine runs the notification scheduler inside the single
// service process: it keeps reminder plans in sync, fires due reminders
// while honoring owner silence windows, and enforces the one-period
// acknowledgment cap.
package engine

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"strconv"
	"time"

	"keyconsole/internal/notify"
	"keyconsole/internal/secure"
	"keyconsole/internal/store"
)

// Clock abstracts time so the scheduler is deterministic in tests.
type Clock interface {
	Now() time.Time
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now().UTC() }

// SystemClock returns the wall-clock implementation.
func SystemClock() Clock { return systemClock{} }

// Notifier delivers a fired reminder to the owner channel.
type Notifier interface {
	Send(ctx context.Context, key *store.Key, reminder *store.Reminder) error
}

// LogNotifier writes notifications to a logger, standing in for email,
// IM or paging integrations behind the same interface.
type LogNotifier struct {
	Logger *log.Logger
}

func (n LogNotifier) Send(_ context.Context, key *store.Key, r *store.Reminder) error {
	n.Logger.Printf("NOTIFICATION key=%q owner=%s kind=%s at=%s msg=%s",
		key.Name, key.Owner, r.Kind, r.ScheduledAt.Format(time.RFC3339), r.Message)
	return nil
}

// Engine ties the store, domain rules and notifier together.
type Engine struct {
	store     *store.Store
	notifier  Notifier
	clock     Clock
	masterKey []byte
	logger    *log.Logger
}

// New builds an engine with the given dependencies.
func New(st *store.Store, notifier Notifier, clock Clock, masterKey []byte, logger *log.Logger) *Engine {
	if clock == nil {
		clock = SystemClock()
	}
	return &Engine{store: st, notifier: notifier, clock: clock, masterKey: masterKey, logger: logger}
}

// Run ticks on an interval until the context is canceled.
func (e *Engine) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	if err := e.Tick(ctx); err != nil {
		e.logger.Printf("scheduler tick failed: %v", err)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := e.Tick(ctx); err != nil {
				e.logger.Printf("scheduler tick failed: %v", err)
			}
		}
	}
}

// Tick performs one scheduling pass: sync plans, then process due items.
func (e *Engine) Tick(ctx context.Context) error {
	now := e.clock.Now()
	if err := e.syncSchedules(now); err != nil {
		return err
	}
	return e.processDue(ctx, now)
}

// syncSchedules makes sure every active key has the full reminder plan and
// appends overdue reminders once the rotation deadline has been missed.
func (e *Engine) syncSchedules(now time.Time) error {
	keys, err := e.store.ListKeys()
	if err != nil {
		return err
	}
	for _, key := range keys {
		lead := time.Duration(key.RotationLeadSec) * time.Second
		for _, point := range notify.BuildPlan(key.ExpiresAt, lead, key.Severity) {
			// Skip plan points that are already in the past at first
			// sync; missed deadlines are covered by overdue backfill
			// below instead of flooding the feed with old reminders.
			if point.At.Before(now) {
				continue
			}
			if err := e.addReminderIfMissing(key, point.Kind, point.At, point.Label); err != nil {
				return err
			}
		}

		deadline := notify.RotationDeadline(key.ExpiresAt, lead)
		if now.After(deadline) {
			cfg := notify.Tier(key.Severity)
			if err := e.syncOverdue(key, deadline, now, cfg); err != nil {
				return err
			}
		}
	}
	return nil
}

// syncOverdue creates at most one new overdue reminder per cadence slot.
// The first detection gets an immediate anchor; later reminders align to
// fixed slots counted from the deadline, so repeated ticks never flood.
func (e *Engine) syncOverdue(key *store.Key, deadline, now time.Time, cfg notify.TierConfig) error {
	existing, err := e.store.ListRemindersByKey(key.ID)
	if err != nil {
		return err
	}
	hasOverdue := false
	var lastOverdue time.Time
	for _, r := range existing {
		if r.Kind == notify.KindOverdue || r.Kind == notify.KindExpired {
			hasOverdue = true
			if r.ScheduledAt.After(lastOverdue) {
				lastOverdue = r.ScheduledAt
			}
		}
	}

	kindAt := func(at time.Time) string {
		if at.After(key.ExpiresAt) {
			return notify.KindExpired
		}
		return notify.KindOverdue
	}

	// First time we notice this key is overdue: anchor one reminder now.
	if !hasOverdue {
		return e.addReminderIfMissing(key, kindAt(now), now, "overdue rotation reminder")
	}

	// Subsequent reminders only when the next fixed cadence slot elapsed.
	nextSlot := lastOverdue.Add(cfg.OverduePeriod)
	if now.Before(nextSlot) {
		return nil
	}
	return e.addReminderIfMissing(key, kindAt(nextSlot), nextSlot, "overdue rotation reminder")
}

func (e *Engine) addReminderIfMissing(key *store.Key, kind string, at time.Time, label string) error {
	exists, err := e.store.HasReminderAt(key.ID, at)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	message := buildMessage(key, kind, at)
	_, err = e.store.CreateReminder(&store.Reminder{
		KeyID:       key.ID,
		Kind:        kind,
		Status:      notify.StatusScheduled,
		ScheduledAt: at,
		Message:     message,
	})
	return err
}

// processDue delivers or suppresses every reminder whose time has come.
func (e *Engine) processDue(ctx context.Context, now time.Time) error {
	due, err := e.store.DueReminders(now)
	if err != nil {
		return err
	}
	for _, reminder := range due {
		key, err := e.store.GetKey(reminder.KeyID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}

		silenced, err := e.isSilenced(key.ID, now)
		if err != nil {
			return err
		}
		if silenced {
			if err := e.store.UpdateReminderStatus(reminder.ID, notify.StatusSuppressed,
				sql.NullTime{Time: now, Valid: true}); err != nil {
				return err
			}
			e.logger.Printf("suppressed reminder key=%q kind=%s (owner silence active)",
				key.Name, reminder.Kind)
			continue
		}

		if err := e.notifier.Send(ctx, key, reminder); err != nil {
			e.logger.Printf("notification delivery failed key=%q: %v", key.Name, err)
			continue
		}
		if err := e.store.UpdateReminderStatus(reminder.ID, notify.StatusDelivered,
			sql.NullTime{Time: now, Valid: true}); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) isSilenced(keyID int64, now time.Time) (bool, error) {
	ack, err := e.store.LatestAcknowledgment(keyID)
	if err != nil {
		return false, err
	}
	return ack != nil && now.Before(ack.SilenceUntil), nil
}

// Acknowledge validates the owner token and records a silence window that
// is always capped at one reminder period of the key's importance tier.
func (e *Engine) Acknowledge(keyID int64, owner, token string, requested time.Duration) (*store.Acknowledgment, error) {
	key, err := e.store.GetKey(keyID)
	if err != nil {
		return nil, err
	}
	if !secure.ValidOwnerToken(e.masterKey, strconv.FormatInt(key.ID, 10), owner, token) {
		return nil, ErrInvalidToken
	}
	granted := notify.ClampSilence(requested, key.Severity)
	now := e.clock.Now()
	ack := &store.Acknowledgment{
		KeyID:        key.ID,
		Owner:        owner,
		RequestedSec: int64(requested.Seconds()),
		GrantedSec:   int64(granted.Seconds()),
		SilenceUntil: now.Add(granted),
	}
	if _, err := e.store.CreateAcknowledgment(ack); err != nil {
		return nil, err
	}
	return ack, nil
}

// SilenceStatus describes the current silence state for API responses.
type SilenceStatus struct {
	Active       bool      `json:"active"`
	SilenceUntil time.Time `json:"silenceUntil,omitempty"`
	CapSeconds   int64     `json:"capSeconds"`
}

// SilenceStatusFor returns whether the key is currently silenced and the
// maximum silence window the next acknowledgment may request.
func (e *Engine) SilenceStatusFor(keyID int64) (*SilenceStatus, error) {
	key, err := e.store.GetKey(keyID)
	if err != nil {
		return nil, err
	}
	status := &SilenceStatus{CapSeconds: int64(notify.SilenceCap(key.Severity).Seconds())}
	ack, err := e.store.LatestAcknowledgment(keyID)
	if err != nil {
		return nil, err
	}
	now := e.clock.Now()
	if ack != nil && now.Before(ack.SilenceUntil) {
		status.Active = true
		status.SilenceUntil = ack.SilenceUntil
	}
	return status, nil
}

func buildMessage(key *store.Key, kind string, at time.Time) string {
	lead := time.Duration(key.RotationLeadSec) * time.Second
	deadline := notify.RotationDeadline(key.ExpiresAt, lead)
	switch kind {
	case notify.KindDeadline:
		return "rotation deadline reached for key " + key.Name + "; rotate before " +
			key.ExpiresAt.UTC().Format(time.RFC3339)
	case notify.KindOverdue:
		return "key " + key.Name + " is past its rotation deadline (" +
			deadline.UTC().Format(time.RFC3339) + ")"
	case notify.KindExpired:
		return "key " + key.Name + " has EXPIRED at " +
			key.ExpiresAt.UTC().Format(time.RFC3339) + "; rotate immediately"
	default:
		return "scheduled reminder: key " + key.Name + " expires at " +
			key.ExpiresAt.UTC().Format(time.RFC3339) + " (deadline " +
			deadline.UTC().Format(time.RFC3339) + ")"
	}
}
