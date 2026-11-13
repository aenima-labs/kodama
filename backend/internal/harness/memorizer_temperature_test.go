package harness

import (
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/model/provider"
)

func TestMemorizerTemperature(t *testing.T) {
	cfg := &config.Config{}
	cfg.Ollama.MemorizerTemperature = 0.2
	for _, tc := range []struct {
		name     string
		cfg      *config.Config
		provider string
		set      float64
		want     float64
	}{
		{"Ollama without a presence setting takes the deployment's", cfg, "ollama-local", 0, 0.2},
		{"a presence setting wins", cfg, "ollama-local", 0.7, 0.7},
		{"hosted providers keep their own default", cfg, "anthropic", 0, 0},
		{"no deployment setting sends none", &config.Config{}, "ollama-local", 0, 0},
		{"no config", nil, "ollama-local", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := memorizerTemperature(tc.cfg, tc.provider, provider.LLMSettings{Temperature: tc.set})
			if got.Temperature != tc.want {
				t.Errorf("temperature = %v, want %v", got.Temperature, tc.want)
			}
		})
	}
}
