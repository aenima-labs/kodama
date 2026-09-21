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

	if err := ensureEmbeddingsStream(ctx, js); err != nil {
		return nil, err
	}
	if err := ensureMaintainStream(ctx, js); err != nil {
		return nil, err
	}

	slog.Info("jetstream streams and consumers ready")
	return js, nil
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

	for _, cfg := range []jetstream.ConsumerConfig{
		{
			Name:          EmbedConvConsumer,
			FilterSubject: EmbedConvSubject,
			DeliverPolicy: jetstream.DeliverAllPolicy,
			AckPolicy:     jetstream.AckExplicitPolicy,
			AckWait:       30 * time.Second,
			MaxDeliver:    5,
			MaxAckPending: 16,
		},
		{
			Name:          EmbedMemoromeConsumer,
			FilterSubject: EmbedMemoromeSubject,
			DeliverPolicy: jetstream.DeliverAllPolicy,
			AckPolicy:     jetstream.AckExplicitPolicy,
			AckWait:       30 * time.Second,
			MaxDeliver:    5,
			MaxAckPending: 16,
		},
	} {
		if _, err := js.CreateOrUpdateConsumer(ctx, EmbeddingsStream, cfg); err != nil {
			return fmt.Errorf("create consumer %s: %w", cfg.Name, err)
		}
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

	_, err = js.CreateOrUpdateConsumer(ctx, MaintainStream, jetstream.ConsumerConfig{
		Name:          MaintainConsumer,
		FilterSubject: MaintainSubject,
		DeliverPolicy: jetstream.DeliverAllPolicy,
		AckPolicy:     jetstream.AckExplicitPolicy,
		AckWait:       5 * time.Minute,
		MaxDeliver:    3,
		MaxAckPending: 1, // serial: one memorizer ingest job at a time globally
	})
	if err != nil {
		return fmt.Errorf("create memorome.maintain consumer: %w", err)
	}

	_, err = js.CreateOrUpdateConsumer(ctx, MaintainStream, jetstream.ConsumerConfig{
		Name:          MediaConsumer,
		FilterSubject: MediaSubject,
		DeliverPolicy: jetstream.DeliverAllPolicy,
		AckPolicy:     jetstream.AckExplicitPolicy,
		AckWait:       2 * time.Minute,
		MaxDeliver:    3,
		MaxAckPending: 4,
	})
	if err != nil {
		return fmt.Errorf("create memorome.maintain.media consumer: %w", err)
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
