// discoveryd registers the Kodama backend as a Bonjour/mDNS service on the
// local network so that mobile apps can discover the host address without
// requiring a manually configured IP.
//
// Run on the backend host machine (not inside the Docker container):
//
//	go run ./cmd/discoveryd
//	go run ./cmd/discoveryd -api-port=8080 -livekit-port=7880
//
// Flags / env vars:
//
//	-instance        DNS-SD instance name   (KODAMA_BEACON_INSTANCE)
//	-api-port        API HTTP port          (KODAMA_HTTP__PORT)
//	-livekit-port    LiveKit WebSocket port (KODAMA_BEACON_LIVEKIT_PORT)
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/grandcat/zeroconf"
)

const (
	serviceType   = "_kodama._tcp"
	serviceDomain = "local."
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "discoveryd: %s\n", err)
		os.Exit(1)
	}
}

func run() error {
	instance := flag.String("instance", envStr("KODAMA_BEACON_INSTANCE", "Kodama API"), "DNS-SD instance name")
	apiPort := flag.Int("api-port", envInt("KODAMA_HTTP__PORT", 8080), "API HTTP port to advertise")
	livekitPort := flag.Int("livekit-port", envInt("KODAMA_BEACON_LIVEKIT_PORT", 7880), "LiveKit WebSocket port to advertise")
	flag.Parse()

	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))

	txt := []string{
		"service=kodama-api",
		fmt.Sprintf("api_port=%d", *apiPort),
		fmt.Sprintf("livekit_port=%d", *livekitPort),
		"version=dev",
	}

	server, err := zeroconf.Register(*instance, serviceType, serviceDomain, *apiPort, txt, nil)
	if err != nil {
		return fmt.Errorf("registering mDNS service: %w", err)
	}
	defer server.Shutdown()

	slog.Info("mDNS beacon running",
		"instance", *instance,
		"service", serviceType,
		"api_port", *apiPort,
		"livekit_port", *livekitPort,
	)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()

	slog.Info("mDNS beacon shutting down")
	return nil
}

func envStr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}
