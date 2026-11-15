package harness

import (
	"context"
	"errors"
	"fmt"

	adksession "google.golang.org/adk/v2/session"
)

// A speculative reply (speculation.go) runs on a fork of the live ADK
// session so it cannot touch the conversation history until the turn it
// guessed is actually dispatched. forkADKSession copies the history into a
// new session; adoptADKFork appends what the fork added onto the live
// session; dropADKFork deletes a fork that was not adopted.

func adkAppForRole(role string) string {
	if role == "donor" {
		return "kodama-donor"
	}
	return "kodama-listener"
}

// forkADKSession creates session forkID holding a copy of sessionID's
// events and returns how many it copied. A live session that does not exist
// yet (no turn has run) forks as empty.
func forkADKSession(ctx context.Context, svc adksession.Service, app, sessionID, forkID string) (int, error) {
	var events []*adksession.Event
	resp, err := svc.Get(ctx, &adksession.GetRequest{AppName: app, UserID: "recipient", SessionID: sessionID})
	switch {
	case errors.Is(err, adksession.ErrNotFound):
	case err != nil:
		return 0, fmt.Errorf("fork adk session: get %s: %w", sessionID, err)
	case resp != nil && resp.Session != nil && resp.Session.Events() != nil:
		for ev := range resp.Session.Events().All() {
			events = append(events, ev)
		}
	}
	created, err := svc.Create(ctx, &adksession.CreateRequest{AppName: app, UserID: "recipient", SessionID: forkID})
	if err != nil {
		return 0, fmt.Errorf("fork adk session: create %s: %w", forkID, err)
	}
	for _, ev := range events {
		if ev == nil {
			continue
		}
		copied := *ev
		if err := svc.AppendEvent(ctx, created.Session, &copied); err != nil {
			return 0, fmt.Errorf("fork adk session: copy event: %w", err)
		}
	}
	return len(events), nil
}

// errForkStale means the live session changed after the fork was taken, so
// the fork's reply was written against a history that no longer exists.
var errForkStale = errors.New("adk fork is stale")

// adoptADKFork appends the events forkID added after its first baseLen onto
// sessionID, then deletes the fork. It refuses with errForkStale when the
// live session no longer has exactly baseLen events.
func adoptADKFork(ctx context.Context, svc adksession.Service, app, sessionID, forkID string, baseLen int) error {
	fork, err := svc.Get(ctx, &adksession.GetRequest{AppName: app, UserID: "recipient", SessionID: forkID})
	if err != nil {
		return fmt.Errorf("adopt adk fork: get fork: %w", err)
	}
	var added []*adksession.Event
	i := 0
	for ev := range fork.Session.Events().All() {
		if i >= baseLen {
			added = append(added, ev)
		}
		i++
	}

	var live adksession.Session
	resp, err := svc.Get(ctx, &adksession.GetRequest{AppName: app, UserID: "recipient", SessionID: sessionID})
	switch {
	case errors.Is(err, adksession.ErrNotFound):
		if baseLen != 0 {
			return errForkStale
		}
		created, cerr := svc.Create(ctx, &adksession.CreateRequest{AppName: app, UserID: "recipient", SessionID: sessionID})
		if cerr != nil {
			return fmt.Errorf("adopt adk fork: create live session: %w", cerr)
		}
		live = created.Session
	case err != nil:
		return fmt.Errorf("adopt adk fork: get live session: %w", err)
	default:
		live = resp.Session
		if live.Events().Len() != baseLen {
			return errForkStale
		}
	}
	for _, ev := range added {
		copied := *ev
		if err := svc.AppendEvent(ctx, live, &copied); err != nil {
			return fmt.Errorf("adopt adk fork: append event: %w", err)
		}
	}
	return dropADKFork(ctx, svc, app, forkID)
}

// dropADKFork deletes a fork. Deleting one that is already gone is fine.
func dropADKFork(ctx context.Context, svc adksession.Service, app, forkID string) error {
	err := svc.Delete(ctx, &adksession.DeleteRequest{AppName: app, UserID: "recipient", SessionID: forkID})
	if err != nil && !errors.Is(err, adksession.ErrNotFound) {
		return fmt.Errorf("drop adk fork: %w", err)
	}
	return nil
}
