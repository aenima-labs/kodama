// Package queue declares and manages the Kodama JetStream streams and consumers.
//
// Two durable streams:
//
//	KODAMA_EMBEDDINGS    — fast, parallel, dedup'd; drives embed workers
//	KODAMA_MEMOROME_MAINTAIN — slow, serial, durable; drives memorizer ingest
//	                       (subject memorome.maintain.session; durable consumer
//	                       name "maintainer" is historical and not renamed)
//
// Both workers call EnsureStreams on startup; the call is idempotent.
package queue

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

const (
	// Embedding stream
	EmbeddingsStream      = "KODAMA_EMBEDDINGS"
	EmbedConvSubject      = "embeddings.pending.conversation"
	EmbedMemoromeSubject  = "embeddings.pending.memorome_page"
	EmbedConvConsumer     = "embed-conversation"
	EmbedMemoromeConsumer = "embed-memorome-page"
	EmbedDLQSubject       = "embeddings.dlq"

	// Memorome maintain stream (durable consumer name `maintainer` is historical)
	MaintainStream     = "KODAMA_MEMOROME_MAINTAIN"
	MaintainSubject    = "memorome.maintain.session"
	MaintainConsumer   = "maintainer" // historical durable name; do not rename
	MaintainDLQSubject = "memorome.maintain.dlq"
	// MediaSubject is a background vision pass over a staging batch. Own
	// consumer so it does not share the serial memorizer AckPending=1.
	MediaSubject  = "memorome.maintain.media"
	MediaConsumer = "media-analyze"
)

// EnsureStreams creates the KODAMA_EMBEDDINGS and KODAMA_MEMOROME_MAINTAIN streams
// and their consumers if they do not already exist. Safe to call concurrently
// from multiple processes; JetStream returns OK if the spec matches.
func EnsureStreams(ctx context.Context, nc *nats.Conn) (jetstream.JetStream, error) {
	js, err := jetstream.New(nc)
	if err != nil {
		return nil, fmt.Errorf("jetstream init: %w", err)
	}
	if err := Ensure(ctx, js); err != nil {
		return nil, err
	}
	slog.Info("jetstream streams and consumers ready")
	return js, nil
}

// Ensure creates the streams and consumers on an existing JetStream context.
// Consume calls it again when a consumer has gone missing.
func Ensure(ctx context.Context, js jetstream.JetStream) error {
	if err := ensureEmbeddingsStream(ctx, js); err != nil {
		return err
	}
	if err := ensureMaintainStream(ctx, js); err != nil {
		return err
	}
	for _, spec := range consumerSpecs() {
		if err := ensureConsumer(ctx, js, spec); err != nil {
			return err
		}
	}
	return nil
}

func ensureEmbeddingsStream(ctx context.Context, js jetstream.JetStream) error {
	_, err := js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:       EmbeddingsStream,
		Subjects:   []string{"embeddings.pending.>"},
		Storage:    jetstream.FileStorage,
		Retention:  jetstream.WorkQueuePolicy,
		MaxAge:     7 * 24 * time.Hour,
		Duplicates: 5 * time.Minute,
		Discard:    jetstream.DiscardOld,
	})
	if err != nil {
		return fmt.Errorf("create embeddings stream: %w", err)
	}
	return nil
}

func ensureMaintainStream(ctx context.Context, js jetstream.JetStream) error {
	_, err := js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:       MaintainStream,
		Subjects:   []string{"memorome.maintain.>"},
		Storage:    jetstream.FileStorage,
		Retention:  jetstream.WorkQueuePolicy,
		MaxAge:     30 * 24 * time.Hour,
		Duplicates: 30 * time.Second,
		Discard:    jetstream.DiscardOld,
	})
	if err != nil {
		return fmt.Errorf("create maintain stream: %w", err)
	}
	return nil
}

type consumerSpec struct {
	stream string
	cfg    jetstream.ConsumerConfig
}

// consumerSpecs lists every Kodama consumer. Each is durable (Durable equals
// Name). A consumer with a Name but no Durable is ephemeral: the server
// deletes it once no pull request has arrived for about 5 s, and a worker
// holding it then receives nothing more.
func consumerSpecs() []consumerSpec {
	durable := func(name, subject string, ackWait time.Duration, maxDeliver, maxAckPending int) jetstream.ConsumerConfig {
		return jetstream.ConsumerConfig{
			Name:          name,
			Durable:       name,
			FilterSubject: subject,
			DeliverPolicy: jetstream.DeliverAllPolicy,
			AckPolicy:     jetstream.AckExplicitPolicy,
			AckWait:       ackWait,
			MaxDeliver:    maxDeliver,
			MaxAckPending: maxAckPending,
		}
	}
	return []consumerSpec{
		{EmbeddingsStream, durable(EmbedConvConsumer, EmbedConvSubject, 30*time.Second, 5, 16)},
		{EmbeddingsStream, durable(EmbedMemoromeConsumer, EmbedMemoromeSubject, 30*time.Second, 5, 16)},
		// serial: one memorizer ingest job at a time globally. The wait outlasts
		// the 5 minutes a job may run, so a slow job is not handed out twice.
		{MaintainStream, durable(MaintainConsumer, MaintainSubject, 6*time.Minute, 3, 1)},
		{MaintainStream, durable(MediaConsumer, MediaSubject, 2*time.Minute, 3, 4)},
	}
}

func findConsumerSpec(stream, name string) (consumerSpec, bool) {
	for _, spec := range consumerSpecs() {
		if spec.stream == stream && spec.cfg.Name == name {
			return spec, true
		}
	}
	return consumerSpec{}, false
}

// ensureConsumer creates or updates one consumer. Earlier Kodama versions
// created the same names as ephemeral consumers; updating one with Durable
// set turns it into a durable consumer and keeps its messages
// (TestEnsure_MakesEphemeralConsumerDurable).
func ensureConsumer(ctx context.Context, js jetstream.JetStream, spec consumerSpec) error {
	if _, err := js.CreateOrUpdateConsumer(ctx, spec.stream, spec.cfg); err != nil {
		return fmt.Errorf("create consumer %s: %w", spec.cfg.Name, err)
	}
	return nil
}

// PublishEmbed publishes an embed job for a conversation or memorome_page row.
// msgID is used for deduplication within the DuplicateWindow.
func PublishEmbed(ctx context.Context, js jetstream.JetStream, subject, rowID string) error {
	msgID := fmt.Sprintf("%s:%s", subjectToPrefix(subject), rowID)
	_, err := js.Publish(ctx, subject,
		[]byte(fmt.Sprintf(`{"id":%q}`, rowID)),
		jetstream.WithMsgID(msgID),
	)
	return err
}

// PublishMaintain publishes a memorome maintenance job for a session.
// Idempotent within the DuplicateWindow.
func PublishMaintain(ctx context.Context, js jetstream.JetStream, sessionID string) error {
	msgID := fmt.Sprintf("session:%s", sessionID)
	_, err := js.Publish(ctx, MaintainSubject,
		[]byte(fmt.Sprintf(`{"session_id":%q}`, sessionID)),
		jetstream.WithMsgID(msgID),
	)
	return err
}

// PublishMediaAnalyze enqueues a vision pass for a staging batch.
func PublishMediaAnalyze(ctx context.Context, js jetstream.JetStream, batchID string) error {
	if js == nil || batchID == "" {
		return nil
	}
	msgID := fmt.Sprintf("media:%s", batchID)
	_, err := js.Publish(ctx, MediaSubject,
		[]byte(fmt.Sprintf(`{"id":%q}`, batchID)),
		jetstream.WithMsgID(msgID),
	)
	return err
}

func subjectToPrefix(subject string) string {
	switch subject {
	case EmbedConvSubject:
		return "conv"
	case EmbedMemoromeSubject:
		return "memorome"
	default:
		return "embed"
	}
}

// MemoromePageEmbeds is the memorome indexer's page hook: it queues an embed
// job for each page the indexer writes. A nil js gives a nil hook, so the
// pages keep their FTS rows and wait for the embed backfill.
func MemoromePageEmbeds(js jetstream.JetStream) func(ctx context.Context, pageID string) error {
	if js == nil {
		return nil
	}
	return func(ctx context.Context, pageID string) error {
		return PublishEmbed(ctx, js, EmbedMemoromeSubject, pageID)
	}
}
