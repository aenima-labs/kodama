// Package handoff passes ownership of the hosted SQLite database from one
// Cloud Run instance to the next, so a new instance restores the Litestream
// replica only after the old one has stopped writing.
//
// Without it, a deploy starts the new instance, which restores, while the
// old one keeps serving and writing until Cloud Run stops it; those writes
// never reach the new database, and both Litestream processes replicate to
// the same path.
//
// One small JSON record in the replica bucket (db/handoff.json) names the
// owner. Every write is conditional on the object's generation, so two
// instances cannot both win a race.
//
//   - A starting instance claims ownership before it restores (Claim). If an
//     owner is alive it records itself as waiting, with that owner as
//     Previous, and waits until the owner reports PreviousReleased, its
//     heartbeat goes stale, or WaitMax passes.
//   - A running owner watches the record (Watcher). When another instance has
//     claimed it, the owner stops every writer, waits for Litestream's last
//     sync, and marks itself released (Release). It then answers 503 until
//     Cloud Run stops it.
//   - An owner that exits on its own marks the record released after
//     Litestream's final sync (Release, from the entrypoint), so the next
//     instance need not wait.
//
// A newer Cloud Run revision always wins: an instance of an older revision
// never claims from a newer one, so a restarted old instance cannot take the
// database back from a deploy in progress.
package handoff

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
)

// Object is the record's name inside the replica bucket. Litestream only
// lists db/generations/, so the record sits beside the replica untouched.
const Object = "db/handoff.json"

// Record states.
const (
	StateWaiting  = "waiting"  // Instance has claimed and waits for Previous to stop
	StateActive   = "active"   // Instance owns the database
	StateReleased = "released" // Instance owned it and has stopped writing
)

// Record is the JSON stored in Object.
type Record struct {
	Instance  string    `json:"instance"`
	Revision  int       `json:"revision"`
	State     string    `json:"state"`
	Heartbeat time.Time `json:"heartbeat"`
	// Previous is the owner a waiting Instance took the claim from.
	Previous string `json:"previous,omitempty"`
	// PreviousReleased is set by Previous once it has stopped writing and
	// Litestream has synced its last frames.
	PreviousReleased bool `json:"previous_released,omitempty"`
}

var (
	// ErrNotFound: the record does not exist yet.
	ErrNotFound = errors.New("handoff: no record")
	// ErrConflict: the record changed since it was read.
	ErrConflict = errors.New("handoff: record changed")
	// ErrLost: another instance claimed after this one.
	ErrLost = errors.New("handoff: another instance claimed the database")
	// ErrSuperseded: a newer revision owns the database.
	ErrSuperseded = errors.New("handoff: a newer revision owns the database")
	// ErrOwnerGone: this instance was fenced and the instance that took over
	// has stopped heartbeating, so this process should exit and be restarted.
	ErrOwnerGone = errors.New("handoff: the instance that took over stopped heartbeating")
)

// Store reads and writes the record with generation preconditions.
type Store interface {
	// Get returns the record and its generation, or ErrNotFound.
	Get(ctx context.Context) (Record, int64, error)
	// Put writes rec only if the stored generation is ifGeneration (0: only
	// if absent), else returns ErrConflict.
	Put(ctx context.Context, rec Record, ifGeneration int64) error
}

// Options configure one instance's part in the handoff.
type Options struct {
	Instance string // unique per container start
	Revision int    // Cloud Run revision number; higher is newer

	Stale     time.Duration // heartbeat age after which an instance counts as dead
	WaitMax   time.Duration // how long a claimer waits for the previous owner
	Poll      time.Duration // how often the record is read
	Heartbeat time.Duration // how often an owner or claimer refreshes Heartbeat

	Now func() time.Time
}

// Defaults fit Cloud Run: the startup probe allows about two minutes, and an
// old instance polls every 0.5 s and needs a few seconds to drain. Each poll
// is one GCS read; at 0.5 s an always-on owner makes ~173k a day (~$2/month).
func (o Options) withDefaults() Options {
	if o.Stale == 0 {
		o.Stale = 30 * time.Second
	}
	if o.WaitMax == 0 {
		o.WaitMax = 40 * time.Second
	}
	if o.Poll == 0 {
		o.Poll = 500 * time.Millisecond
	}
	if o.Heartbeat == 0 {
		o.Heartbeat = 10 * time.Second
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return o
}

func (o Options) stale(r Record) bool {
	return o.Now().Sub(r.Heartbeat) > o.Stale
}

// Claim makes o.Instance the owner. It returns nil once this instance is
// active and may restore; ErrLost or ErrSuperseded when it must not start.
func Claim(ctx context.Context, s Store, o Options) error {
	o = o.withDefaults()
	start := o.Now()
	var claimedAt time.Time // set once this instance has written a waiting record
	var lastBeat time.Time

	for {
		var getErr error
		rec, gen, err := s.Get(ctx)
		switch {
		case errors.Is(err, ErrNotFound):
			err = s.Put(ctx, o.record(StateActive), 0)
			if err == nil {
				slog.Info("handoff: claimed, no previous owner", "instance", o.Instance)
				return nil
			}
			if !errors.Is(err, ErrConflict) {
				getErr = err
			}
		case err != nil:
			getErr = err

		case rec.Instance == o.Instance && rec.State == StateActive:
			return nil

		case rec.Instance == o.Instance && rec.State == StateWaiting:
			if rec.PreviousReleased || o.Now().Sub(claimedAt) > o.WaitMax {
				next := rec
				next.State = StateActive
				next.Heartbeat = o.Now()
				if err := s.Put(ctx, next, gen); err == nil {
					if rec.PreviousReleased {
						slog.Info("handoff: previous owner released", "instance", o.Instance, "previous", rec.Previous)
					} else {
						slog.Warn("handoff: previous owner did not release in time; starting anyway",
							"instance", o.Instance, "previous", rec.Previous, "waited", o.WaitMax)
					}
					return nil
				}
				break
			}
			if o.Now().Sub(lastBeat) >= o.Heartbeat {
				next := rec
				next.Heartbeat = o.Now()
				if err := s.Put(ctx, next, gen); err == nil {
					lastBeat = next.Heartbeat
				}
			}

		case !claimedAt.IsZero():
			// This instance had written a waiting record and someone replaced it.
			return ErrLost

		case rec.State == StateReleased || o.stale(rec):
			if err := s.Put(ctx, o.record(StateActive), gen); err == nil {
				slog.Info("handoff: claimed from a released or stale owner",
					"instance", o.Instance, "previous", rec.Instance, "state", rec.State)
				return nil
			}

		case rec.Revision > o.Revision:
			if o.Now().Sub(start) > o.WaitMax {
				return ErrSuperseded
			}

		default: // an active owner, or another waiting claimer of an older or the same revision
			next := o.record(StateWaiting)
			if rec.State == StateWaiting {
				next.Previous, next.PreviousReleased = rec.Previous, rec.PreviousReleased
			} else {
				next.Previous = rec.Instance
			}
			if err := s.Put(ctx, next, gen); err == nil {
				claimedAt, lastBeat = o.Now(), next.Heartbeat
				slog.Info("handoff: waiting for the previous owner to stop writing",
					"instance", o.Instance, "previous", next.Previous)
			}
		}

		if getErr != nil {
			slog.Warn("handoff: record unavailable", "instance", o.Instance, "err", getErr)
			if o.Now().Sub(start) > o.WaitMax {
				return fmt.Errorf("handoff: claim: %w", getErr)
			}
		}
		if err := sleep(ctx, o.Poll); err != nil {
			return err
		}
	}
}

// Hold refreshes this instance's heartbeat until ctx ends, so it does not
// look dead while it restores the database.
func Hold(ctx context.Context, s Store, o Options) error {
	o = o.withDefaults()
	for {
		if rec, gen, err := s.Get(ctx); err == nil && rec.Instance == o.Instance {
			rec.Heartbeat = o.Now()
			_ = s.Put(ctx, rec, gen)
		}
		if err := sleep(ctx, o.Heartbeat); err != nil {
			return nil
		}
	}
}

// Release reports that this instance has stopped writing and Litestream has
// synced: as the owner it marks the record released; as the previous owner
// of a waiting claimer it sets PreviousReleased. Otherwise it does nothing.
func Release(ctx context.Context, s Store, o Options) error {
	o = o.withDefaults()
	for attempt := 0; attempt < 10; attempt++ {
		rec, gen, err := s.Get(ctx)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		next := rec
		switch {
		case rec.Instance == o.Instance && rec.State == StateActive:
			next.State = StateReleased
			next.Heartbeat = o.Now()
		case rec.Previous == o.Instance && !rec.PreviousReleased:
			next.PreviousReleased = true
		default:
			return nil
		}
		err = s.Put(ctx, next, gen)
		if err == nil {
			slog.Info("handoff: released", "instance", o.Instance, "next", rec.Instance)
			return nil
		}
		if !errors.Is(err, ErrConflict) {
			return err
		}
	}
	return ErrConflict
}

func (o Options) record(state string) Record {
	return Record{Instance: o.Instance, Revision: o.Revision, State: state, Heartbeat: o.Now()}
}

// RevisionNumber reads the number in a Cloud Run revision name such as
// "kodama-dev-00042-xyz". The last part is a random suffix, which can be all
// digits, so it is skipped. It returns 0 when there is no number.
func RevisionNumber(name string) int {
	parts := strings.Split(name, "-")
	for i := len(parts) - 2; i >= 0; i-- {
		if n, err := strconv.Atoi(parts[i]); err == nil && n >= 0 {
			return n
		}
	}
	return 0
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
