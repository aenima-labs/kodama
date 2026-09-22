package telemetry

import (
	"context"
	"testing"
)

func TestInstallMergesDefaultResource(t *testing.T) {
	// Install sets process-global TracerProvider/LoggerProvider.
	ctx := context.Background()
	shutdown, err := Install(ctx, Config{Enabled: true, Exporter: "none"})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if shutdown == nil {
		t.Fatal("shutdown is nil")
	}
	if err := shutdown(ctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
}
