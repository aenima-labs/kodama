package harness

import (
	"context"

	"github.com/aenimalabs/kodama/internal/harness/guardrails"
)

// adviceCall is the KDL-01 advice classifier running beside the main LLM call.
type adviceCall struct {
	done  chan struct{}
	topic string
	err   error
}

// startAdvice scores the listener turn while the reply is drafted, so the
// output gate waits on it only when it is slower than the reply. A donor
// session returns nil: its topic stays with the keyword lists.
func (vs *VoiceSession) startAdvice(ctx context.Context, turn string) *adviceCall {
	if vs == nil || vs.role == "donor" {
		return nil
	}
	call := &adviceCall{done: make(chan struct{})}
	go func() {
		defer close(call.done)
		call.topic, call.err = vs.classifyAdvice(ctx, turn)
	}()
	return call
}

// adviceTopic is the KDL-01 topic for guardrails.OutputTopic. A donor session
// uses the keyword lists. On a listener turn it waits for call, or runs the
// classifier when no call was started. A classifier error returns the keyword
// topic with the error, so the caller can record it and keep the turn.
func (vs *VoiceSession) adviceTopic(ctx context.Context, call *adviceCall, turn string) (string, error) {
	if vs == nil || vs.role == "donor" {
		return guardrails.KeywordTopic(turn), nil
	}
	if call == nil {
		call = vs.startAdvice(ctx, turn)
	}
	select {
	case <-call.done:
	case <-ctx.Done():
		return guardrails.KeywordTopic(turn), ctx.Err()
	}
	if call.err != nil {
		return guardrails.KeywordTopic(turn), call.err
	}
	return call.topic, nil
}
