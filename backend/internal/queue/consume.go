package queue

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/aenimalabs/kodama/internal/busy"
)

// Messages pulls from one of Kodama's consumers and keeps pulling when the
// consumer or its iterator goes away. The nats.go iterator does not recover
// once its consumer is deleted: it reports "consumer deleted" and then
// "messages iterator closed" for good, or, when no pull request was waiting,
// "no heartbeat received" for good. So after any error Messages stops the
// iterator, fetches the consumer again (creating it if it is missing) and
// starts a new iterator.
type Messages struct {
	js    jetstream.JetStream
	spec  consumerSpec
	label string
	it    jetstream.MessagesContext
	// release ends the instance hold for the message handed out last: a
	// message counts as work (internal/busy) until the caller asks for the
	// next one or stops.
	release func()
}

// Consume starts pulling from the named consumer. label prefixes its log
// lines, e.g. "embed consumer" gives "embed consumer: next message error".
func Consume(ctx context.Context, js jetstream.JetStream, stream, name, label string) (*Messages, error) {
	spec, ok := findConsumerSpec(stream, name)
	if !ok {
		return nil, fmt.Errorf("unknown consumer %s on stream %s", name, stream)
	}
	m := &Messages{js: js, spec: spec, label: label}
	if err := m.start(ctx); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Messages) start(ctx context.Context) error {
	cons, err := m.js.Consumer(ctx, m.spec.stream, m.spec.cfg.Name)
	if errors.Is(err, jetstream.ErrConsumerNotFound) || errors.Is(err, jetstream.ErrStreamNotFound) {
		if err := Ensure(ctx, m.js); err != nil {
			return err
		}
		cons, err = m.js.Consumer(ctx, m.spec.stream, m.spec.cfg.Name)
	}
	if err != nil {
		return fmt.Errorf("get consumer %s: %w", m.spec.cfg.Name, err)
	}
	it, err := cons.Messages()
	if err != nil {
		return fmt.Errorf("messages iter %s: %w", m.spec.cfg.Name, err)
	}
	m.it = it
	return nil
}

// Next returns the next message. It returns an error only once ctx is done.
// The instance stays held (internal/busy) while the caller handles the
// message, until it calls Next again or Stop.
func (m *Messages) Next(ctx context.Context) (jetstream.Msg, error) {
	m.done()
	wait := time.Second
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if m.it == nil {
			if err := m.start(ctx); err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				slog.Warn(m.label+": restart error", "consumer", m.spec.cfg.Name, "err", err)
				sleep(ctx, wait)
				wait = min(2*wait, 30*time.Second)
				continue
			}
			wait = time.Second
			slog.Info(m.label+": resumed", "consumer", m.spec.cfg.Name)
		}
		msg, err := m.it.Next(jetstream.NextContext(ctx))
		if err == nil {
			m.release = busy.Hold(m.label)
			return msg, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		slog.Warn(m.label+": next message error", "consumer", m.spec.cfg.Name, "err", err)
		m.it.Stop()
		m.it = nil
		sleep(ctx, time.Second)
	}
}

// done releases the hold for the last message handed out.
func (m *Messages) done() {
	if m.release != nil {
		m.release()
		m.release = nil
	}
}

// Stop stops the current iterator.
func (m *Messages) Stop() {
	m.done()
	if m.it != nil {
		m.it.Stop()
		m.it = nil
	}
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
