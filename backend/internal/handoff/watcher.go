package handoff

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// Watcher runs inside the owning process. It refreshes the heartbeat and
// closes Fenced() when another instance has claimed the database. After
// that, Run keeps watching and returns ErrOwnerGone if the instance that
// took over stops heartbeating or releases, so this process can exit and be
// restarted.
type Watcher struct {
	s Store
	o Options

	once   sync.Once
	fenced chan struct{}
}

// NewWatcher returns a watcher for o.Instance.
func NewWatcher(s Store, o Options) *Watcher {
	return &Watcher{s: s, o: o.withDefaults(), fenced: make(chan struct{})}
}

// Fenced is closed once this instance must stop writing.
func (w *Watcher) Fenced() <-chan struct{} { return w.fenced }

// Run watches until ctx ends (nil) or the new owner is gone (ErrOwnerGone).
func (w *Watcher) Run(ctx context.Context) error {
	var lastBeat time.Time
	for {
		rec, gen, err := w.s.Get(ctx)
		switch {
		case err != nil:
			// Keep serving: an unreadable record must not take the app down.
			// A claimer that cannot reach us either waits out WaitMax.
			slog.Warn("handoff watcher: record unavailable", "instance", w.o.Instance, "err", err)

		case rec.Instance == w.o.Instance:
			if rec.State == StateActive && w.o.Now().Sub(lastBeat) >= w.o.Heartbeat {
				rec.Heartbeat = w.o.Now()
				if err := w.s.Put(ctx, rec, gen); err == nil {
					lastBeat = rec.Heartbeat
				}
			}

		case !w.isFenced():
			slog.Warn("handoff watcher: another instance claimed the database; stopping writes",
				"instance", w.o.Instance, "claimer", rec.Instance, "state", rec.State)
			w.once.Do(func() { close(w.fenced) })

		case w.o.stale(rec) || rec.State == StateReleased:
			// Nobody owns the database now. Exit: if this revision still serves
			// traffic, Cloud Run restarts it and the restart claims and restores.
			// Warn, not Error: main reports the exit itself, once.
			slog.Warn("handoff watcher: the instance that took over is gone",
				"instance", w.o.Instance, "owner", rec.Instance, "state", rec.State, "heartbeat", rec.Heartbeat)
			return ErrOwnerGone
		}

		if err := sleep(ctx, w.o.Poll); err != nil {
			return nil
		}
	}
}

func (w *Watcher) isFenced() bool {
	select {
	case <-w.fenced:
		return true
	default:
		return false
	}
}
