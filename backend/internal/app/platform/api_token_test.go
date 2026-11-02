package platform

import (
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
)

func TestKodamaAPITokenPrefersServiceToken(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{}
	cfg.Auth.AdminToken = "laptop-admin"
	s := &Server{cfg: cfg}
	if got := s.kodamaAPIToken(); got != "laptop-admin" {
		t.Errorf("without a service token = %q, want the shared admin token", got)
	}
	cfg.Platform.APIToken = "service"
	if got := s.kodamaAPIToken(); got != "service" {
		t.Errorf("with a service token = %q, want it", got)
	}
}
