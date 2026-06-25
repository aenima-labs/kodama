// Package discovery runs the Kodama mDNS/Bonjour beacon so that Flutter apps
// on the local network can discover the backend without a hardcoded IP.
package discovery

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/grandcat/zeroconf"
)

const (
	serviceType   = "_kodama._tcp"
	serviceDomain = "local."
)

// Run registers the mDNS service and blocks until ctx is cancelled.
func Run(ctx context.Context, cfg *config.Config) error {
	apiPort := cfg.HTTP.Port
	if apiPort == 0 {
		apiPort = 8080
	}
	livekitPort := 7880 // hardcoded default; LK config has no separate port field

	txt := []string{
		"service=kodama-api",
		fmt.Sprintf("api_port=%d", apiPort),
		fmt.Sprintf("livekit_port=%d", livekitPort),
		"version=dev",
	}

	instance := "Kodama API"

	server, err := zeroconf.Register(instance, serviceType, serviceDomain, apiPort, txt, nil)
	if err != nil {
		return fmt.Errorf("registering mDNS service: %w", err)
	}
	defer server.Shutdown()

	slog.Info("mDNS beacon running",
		"instance", instance,
		"service", serviceType,
		"api_port", apiPort,
		"livekit_port", livekitPort,
	)

	<-ctx.Done()
	slog.Info("mDNS beacon shutting down")
	return nil
}
