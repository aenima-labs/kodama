// Package discovery runs the Kodama mDNS/Bonjour beacon so that Flutter apps
// on the local network can discover the backend without a hardcoded IP.
package discovery

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strings"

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
	return Advertise(ctx, "Kodama API", apiPort, livekitPort)
}

// Advertise registers `_kodama._tcp` and blocks until ctx is cancelled.
//
// grandcat/zeroconf's Register() takes os.Hostname() (already `host.local`
// on macOS) and appends `.local.` again because its suffix check never
// matches `"local."` (trailing-dot mismatch). That advertises
// `host.local.local.`, which iOS/macOS then fail to resolve on later
// connections. We strip a pre-existing `.local` and pass the short name to
// RegisterProxy so the library appends the domain once.
func Advertise(ctx context.Context, instance string, apiPort, livekitPort int) error {
	host, err := mdnsHostName()
	if err != nil {
		return err
	}
	ips := localIPs()
	if len(ips) == 0 {
		return fmt.Errorf("no non-loopback addresses to advertise")
	}

	txt := []string{
		"service=kodama-api",
		fmt.Sprintf("api_port=%d", apiPort),
		fmt.Sprintf("livekit_port=%d", livekitPort),
		"version=dev",
	}

	server, err := zeroconf.RegisterProxy(instance, serviceType, serviceDomain, apiPort, host, ips, txt, nil)
	if err != nil {
		return fmt.Errorf("registering mDNS service: %w", err)
	}
	defer server.Shutdown()

	slog.Info("mDNS beacon running",
		"instance", instance,
		"service", serviceType,
		"host", host,
		"api_port", apiPort,
		"livekit_port", livekitPort,
	)

	<-ctx.Done()
	slog.Info("mDNS beacon shutting down")
	return nil
}

func mdnsHostName() (string, error) {
	h, err := os.Hostname()
	if err != nil {
		return "", fmt.Errorf("hostname: %w", err)
	}
	return sanitizeMdnsHost(h), nil
}

// sanitizeMdnsHost strips a trailing dot and any number of `.local` suffixes
// so zeroconf.RegisterProxy can append `.local.` exactly once.
func sanitizeMdnsHost(host string) string {
	host = strings.TrimSuffix(host, ".")
	for {
		lower := strings.ToLower(host)
		if !strings.HasSuffix(lower, ".local") {
			return host
		}
		host = host[:len(host)-len(".local")]
	}
}

func localIPs() []string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	return advertisableIPs(addrs)
}

// advertisableIPs prefers RFC 1918 IPv4 so a phone on Wi-Fi does not try
// a Tailscale/CGNAT or link-local address first. If the host has no LAN
// address (Tailscale-only), CGNAT IPv4 is advertised as a fallback.
func advertisableIPs(addrs []net.Addr) []string {
	var lan, other []string
	for _, a := range addrs {
		ipnet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip := ipnet.IP
		if ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			continue
		}
		ip4 := ip.To4()
		if ip4 == nil {
			continue
		}
		if isRFC1918(ip4) {
			lan = append(lan, ip4.String())
			continue
		}
		other = append(other, ip4.String())
	}
	if len(lan) > 0 {
		return lan
	}
	return other
}

func isRFC1918(ip net.IP) bool {
	ip4 := ip.To4()
	if ip4 == nil {
		return false
	}
	if ip4[0] == 10 {
		return true
	}
	if ip4[0] == 192 && ip4[1] == 168 {
		return true
	}
	return ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31
}
