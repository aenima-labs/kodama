package queue

import (
	"context"
	"errors"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

func startJetStream(t *testing.T) jetstream.JetStream {
	t.Helper()
	ns, err := natsserver.NewServer(&natsserver.Options{
		Port: -1, JetStream: true, StoreDir: t.TempDir(), NoLog: true, NoSigs: true,
	})
	if err != nil {
		t.Fatalf("nats server: %v", err)
	}
	go ns.Start()
	if !ns.ReadyForConnections(5 * time.Second) {
		t.Fatal("nats not ready")
	}
	t.Cleanup(ns.Shutdown)
	nc, err := nats.Connect(ns.ClientURL())
	if err != nil {
		t.Fatalf("nats connect: %v", err)
	}
	t.Cleanup(nc.Close)
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatalf("jetstream: %v", err)
	}
	return js
}

func TestEnsure_ConsumersAreDurable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	js := startJetStream(t)
	if err := Ensure(ctx, js); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	for _, spec := range consumerSpecs() {
		cons, err := js.Consumer(ctx, spec.stream, spec.cfg.Name)
		if err != nil {
			t.Fatalf("consumer %s: %v", spec.cfg.Name, err)
		}
		if got := cons.CachedInfo().Config.Durable; got != spec.cfg.Name {
			t.Errorf("consumer %s: Durable = %q, want %q", spec.cfg.Name, got, spec.cfg.Name)
		}
	}
}

// Kodama before the fix created its consumers with a Name but no Durable.
// Ensure must make such a consumer durable, and a message waiting in the
// stream must still be delivered.
func TestEnsure_MakesEphemeralConsumerDurable(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	js := startJetStream(t)
	if err := ensureEmbeddingsStream(ctx, js); err != nil {
		t.Fatal(err)
	}
	old := jetstream.ConsumerConfig{
		Name: EmbedConvConsumer, FilterSubject: EmbedConvSubject,
		DeliverPolicy: jetstream.DeliverAllPolicy, AckPolicy: jetstream.AckExplicitPolicy,
		AckWait: 30 * time.Second, MaxDeliver: 5, MaxAckPending: 16,
		InactiveThreshold: time.Hour, // keep it alive for the test
	}
	if _, err := js.CreateOrUpdateConsumer(ctx, EmbeddingsStream, old); err != nil {
		t.Fatalf("create ephemeral consumer: %v", err)
	}
	if err := PublishEmbed(ctx, js, EmbedConvSubject, "row-1"); err != nil {
		t.Fatal(err)
	}

	if err := Ensure(ctx, js); err != nil {
		t.Fatalf("Ensure over an ephemeral consumer: %v", err)
	}
	cons, err := js.Consumer(ctx, EmbeddingsStream, EmbedConvConsumer)
	if err != nil {
		t.Fatal(err)
	}
	if got := cons.CachedInfo().Config.Durable; got != EmbedConvConsumer {
		t.Fatalf("Durable = %q after Ensure", got)
	}
	msgs, err := Consume(ctx, js, EmbeddingsStream, EmbedConvConsumer, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer msgs.Stop()
	msg, err := msgs.Next(ctx)
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	if got := string(msg.Data()); got != `{"id":"row-1"}` {
		t.Fatalf("message = %s", got)
	}
}

// The nats.go iterator stops for good when its consumer is deleted. Consume
// must create the consumer again and go on delivering.
func TestConsume_ResumesAfterConsumerDeleted(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	js := startJetStream(t)
	if err := Ensure(ctx, js); err != nil {
		t.Fatal(err)
	}
	msgs, err := Consume(ctx, js, EmbeddingsStream, EmbedConvConsumer, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer msgs.Stop()

	if err := PublishEmbed(ctx, js, EmbedConvSubject, "row-1"); err != nil {
		t.Fatal(err)
	}
	msg, err := msgs.Next(ctx)
	if err != nil {
		t.Fatalf("first Next: %v", err)
	}
	// Wait for the server to take the ack. A plain Ack can arrive after the
	// delete, and the new consumer then rightly delivers row-1 again.
	if err := msg.DoubleAck(ctx); err != nil {
		t.Fatalf("ack row-1: %v", err)
	}

	if err := js.DeleteConsumer(ctx, EmbeddingsStream, EmbedConvConsumer); err != nil {
		t.Fatal(err)
	}
	if err := PublishEmbed(ctx, js, EmbedConvSubject, "row-2"); err != nil {
		t.Fatal(err)
	}
	msg, err = msgs.Next(ctx)
	if err != nil {
		t.Fatalf("Next after the consumer was deleted: %v", err)
	}
	if got := string(msg.Data()); got != `{"id":"row-2"}` {
		t.Fatalf("message = %s", got)
	}
	_ = msg.Ack()
}

// The gap that deletes an ephemeral consumer: its pull request has expired,
// nothing is unacknowledged, and no new pull arrives for more than 5 s. A
// short pull expiry makes the gap quick. The durable consumer from
// consumerSpecs survives it; the ephemeral one does not.
func TestConsumer_DurableSurvivesPullGap(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	js := startJetStream(t)
	if err := ensureEmbeddingsStream(ctx, js); err != nil {
		t.Fatal(err)
	}
	durable, _ := findConsumerSpec(EmbeddingsStream, EmbedConvConsumer)
	ephemeral := durable.cfg
	ephemeral.Name, ephemeral.Durable = "ephemeral", ""
	ephemeral.FilterSubject = EmbedMemoromeSubject

	for _, cfg := range []jetstream.ConsumerConfig{durable.cfg, ephemeral} {
		if _, err := js.CreateOrUpdateConsumer(ctx, EmbeddingsStream, cfg); err != nil {
			t.Fatal(err)
		}
	}
	for _, subject := range []string{EmbedConvSubject, EmbedMemoromeSubject} {
		if err := PublishEmbed(ctx, js, subject, "row-1"); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{durable.cfg.Name, ephemeral.Name} {
		cons, err := js.Consumer(ctx, EmbeddingsStream, name)
		if err != nil {
			t.Fatal(err)
		}
		it, err := cons.Messages(jetstream.PullExpiry(2 * time.Second))
		if err != nil {
			t.Fatal(err)
		}
		msg, err := it.Next(jetstream.NextContext(ctx))
		if err != nil {
			t.Fatalf("%s: Next: %v", name, err)
		}
		_ = msg.Ack()
		// Do not call Next again: no new pull request is sent.
		defer it.Stop()
	}

	time.Sleep(10 * time.Second)

	if _, err := js.Consumer(ctx, EmbeddingsStream, durable.cfg.Name); err != nil {
		t.Errorf("durable consumer after the gap: %v", err)
	}
	if _, err := js.Consumer(ctx, EmbeddingsStream, ephemeral.Name); !errors.Is(err, jetstream.ErrConsumerNotFound) {
		t.Errorf("ephemeral consumer after the gap: err = %v, want it deleted", err)
	}
}
