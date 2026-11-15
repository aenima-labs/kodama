package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
)

// writeYAML is a helper that creates a YAML file in a temp directory.
func writeYAML(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatalf("writeYAML %s: %v", name, err)
	}
}

// TestLoad_BaseOnly verifies that a minimal base.yaml is parsed correctly.
func TestLoad_BaseOnly(t *testing.T) {
	dir := t.TempDir()

	writeYAML(t, dir, "base.yaml", `
env: test
http:
  port: 9090
database:
  url: postgres://u:p@localhost:5432/db
ollama:
  base_url: http://localhost:11434
  model: gemma4:e4b
  embed_model: nomic-embed-text
  timeout_ms: 5000
whisper:
  base_url: http://localhost:9001
  model: base.en
  language: en
piper:
  base_url: http://localhost:9001
  voice: en_US-lessac-medium
log:
  level: info
  format: json
auth:
  donor_token: donor
  listener_token: listener
vad:
  speech_threshold: 500
  start_frames: 3
  end_silence_frames: 30
  pre_roll_frames: 10
`)

	t.Setenv("KODAMA_ENV", "test")

	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.HTTP.Port != 9090 {
		t.Errorf("HTTP.Port = %d, want 9090", cfg.HTTP.Port)
	}
	if cfg.Ollama.Model != "gemma4:e4b" {
		t.Errorf("Ollama.Model = %q, want gemma4:e4b", cfg.Ollama.Model)
	}
	if cfg.VAD.StartFrames != 3 {
		t.Errorf("VAD.StartFrames = %d, want 3", cfg.VAD.StartFrames)
	}
}

func TestLoad_MemoromeStarterRoot(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, "base.yaml", `
memorome:
  starter_root: /from-yaml
`)
	t.Setenv("KODAMA_ENV", "test")
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.StarterRoot() != "/from-yaml" {
		t.Errorf("StarterRoot() = %q, want /from-yaml", cfg.StarterRoot())
	}
}

func TestConfig_StarterRootExplicit(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{Memorome: config.MemoromeConfig{StarterRoot: "/explicit"}}
	if cfg.StarterRoot() != "/explicit" {
		t.Errorf("StarterRoot() = %q", cfg.StarterRoot())
	}
}

func TestLoad_OTEL(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, "base.yaml", `
otel:
  enabled: true
  capture_message_content: eval
  exporter: none
`)
	t.Setenv("KODAMA_ENV", "test")
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.OTEL.Enabled || cfg.OTEL.CaptureMessageContent != "eval" || cfg.OTEL.Exporter != "none" {
		t.Fatalf("OTEL = %+v", cfg.OTEL)
	}
	if cfg.OTEL.Store != config.OTELStoreSQLite {
		t.Fatalf("OTEL.Store = %q, want sqlite", cfg.OTEL.Store)
	}
}

func TestLoad_OTELInstruments(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, "base.yaml", `
otel:
  enabled: true
  instruments:
    default: true
    openai:
      http: false
`)
	writeYAML(t, dir, "local.yaml", `
otel:
  instruments:
    openai:
      http: true
`)
	t.Setenv("KODAMA_ENV", "local")
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	openai, ok := cfg.OTEL.Instruments["openai"].(map[string]any)
	if !ok {
		t.Fatalf("instruments.openai = %#v", cfg.OTEL.Instruments["openai"])
	}
	if openai["http"] != true {
		t.Fatalf("instruments.openai.http = %#v, want true", openai["http"])
	}
}

func TestLoad_OTELStoreNone(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, "base.yaml", `
otel:
  enabled: true
  exporter: none
  store: none
`)
	t.Setenv("KODAMA_ENV", "test")
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.OTEL.Store != config.OTELStoreNone {
		t.Fatalf("OTEL.Store = %q", cfg.OTEL.Store)
	}
}

func TestLoad_OTELStoreUnknown(t *testing.T) {
	dir := t.TempDir()
	writeYAML(t, dir, "base.yaml", `
otel:
  store: postgres
`)
	t.Setenv("KODAMA_ENV", "test")
	_, err := config.Load(dir)
	if err == nil {
		t.Fatal("Load: want error for unknown otel.store")
	}
}

// TestLoad_EnvVarOverride verifies that KODAMA__SECTION__KEY env vars
// override YAML values at the leaf level.
func TestLoad_EnvVarOverride(t *testing.T) {
	dir := t.TempDir()

	writeYAML(t, dir, "base.yaml", `
ollama:
  model: gemma4:e4b
  base_url: http://localhost:11434
  embed_model: nomic-embed-text
  timeout_ms: 5000
whisper:
  base_url: http://localhost:9001
  model: base.en
  language: en
piper:
  base_url: http://localhost:9001
  voice: en_US-lessac-medium
log:
  level: info
  format: json
auth:
  donor_token: x
  listener_token: y
vad:
  speech_threshold: 500
  start_frames: 3
  end_silence_frames: 30
  pre_roll_frames: 10
`)

	t.Setenv("KODAMA_ENV", "test")
	// The env-var key separator is __ (double underscore).
	t.Setenv("KODAMA_OLLAMA__MODEL", "gemma4:12b")

	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Ollama.Model != "gemma4:12b" {
		t.Errorf("Ollama.Model = %q, want gemma4:12b after env-var override", cfg.Ollama.Model)
	}
}

// TestLoad_EnvOverlayMerged verifies that the env-specific overlay (e.g.
// local.yaml) is merged on top of base.yaml.
func TestLoad_EnvOverlayMerged(t *testing.T) {
	dir := t.TempDir()

	writeYAML(t, dir, "base.yaml", `
log:
  level: info
  format: json
ollama:
  base_url: http://localhost:11434
  model: gemma4:e4b
  embed_model: nomic-embed-text
  timeout_ms: 5000
whisper:
  base_url: http://localhost:9001
  model: base.en
  language: en
piper:
  base_url: http://localhost:9001
  voice: en_US-lessac-medium
auth:
  donor_token: base-donor
  listener_token: base-listener
vad:
  speech_threshold: 500
  start_frames: 3
  end_silence_frames: 30
  pre_roll_frames: 10
`)
	writeYAML(t, dir, "testing.yaml", `
log:
  level: debug
  format: text
auth:
  donor_token: test-donor
`)

	t.Setenv("KODAMA_ENV", "testing")

	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	// From overlay.
	if cfg.Log.Level != "debug" {
		t.Errorf("Log.Level = %q, want debug", cfg.Log.Level)
	}
	// Also from overlay.
	if cfg.Auth.DonorToken != "test-donor" {
		t.Errorf("Auth.DonorToken = %q, want test-donor", cfg.Auth.DonorToken)
	}
	// Unchanged from base.
	if cfg.Auth.ListenerToken != "base-listener" {
		t.Errorf("Auth.ListenerToken = %q, want base-listener", cfg.Auth.ListenerToken)
	}
}

// TestLKConfig_ClientURL verifies that ClientURL returns PublicURL when set,
// and falls back to URL.
func TestLKConfig_ClientURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		url       string
		publicURL string
		want      string
	}{
		{"public url set", "ws://internal:7880", "ws://external:7880", "ws://external:7880"},
		{"no public url", "ws://localhost:7880", "", "ws://localhost:7880"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			lk := config.LKConfig{URL: tc.url, PublicURL: tc.publicURL}
			if got := lk.ClientURL(); got != tc.want {
				t.Errorf("ClientURL() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestMemoromeRoot verifies that MemoromeRoot respects KODAMA_MEMOROME_ROOT.
// Note: cannot use t.Parallel() because t.Setenv is not safe in parallel tests.
func TestMemoromeRoot(t *testing.T) {
	t.Setenv("KODAMA_MEMOROME_ROOT", "/custom/memoromes")
	if got := config.MemoromeRoot(); got != "/custom/memoromes" {
		t.Errorf("MemoromeRoot() = %q, want /custom/memoromes", got)
	}
}

// TestMemoromeRoot_DefaultFallback verifies the default when env var is absent.
func TestMemoromeRoot_DefaultFallback(t *testing.T) {
	os.Unsetenv("KODAMA_MEMOROME_ROOT")
	os.Unsetenv("KODAMA_WIKI_ROOT")
	if got := config.MemoromeRoot(); got != "/memoromes" {
		t.Errorf("MemoromeRoot() = %q, want /memoromes", got)
	}
}

func TestMemoromeRoot_DeprecatedWikiRoot(t *testing.T) {
	os.Unsetenv("KODAMA_MEMOROME_ROOT")
	t.Setenv("KODAMA_WIKI_ROOT", "/legacy/wikis")
	if got := config.MemoromeRoot(); got != "/legacy/wikis" {
		t.Errorf("MemoromeRoot() = %q, want /legacy/wikis", got)
	}
}

func TestPlatformAllowlists(t *testing.T) {
	t.Parallel()
	p := config.PlatformConfig{
		AllowedDomains: "kodama.house, AenimaLabs.com, ",
		AllowedEmails:  "Anton@Chernov.io, other@example.com",
	}
	if got := p.AllowedDomainList(); len(got) != 2 || got[0] != "kodama.house" || got[1] != "aenimalabs.com" {
		t.Fatalf("AllowedDomainList = %v", got)
	}
	if got := p.AllowedEmailList(); len(got) != 2 || got[0] != "anton@chernov.io" || got[1] != "other@example.com" {
		t.Fatalf("AllowedEmailList = %v", got)
	}
}

// Viper only reads env vars for keys it already knows, so every platform key
// Terraform sets must be declared in the repo's base.yaml.
func TestRepoBase_PlatformEnvKeys(t *testing.T) {
	t.Setenv("KODAMA_ENV", "gcp")
	t.Setenv("KODAMA_PLATFORM__LISTENER_APP_URL", "https://dev.listener.kodama.house")
	t.Setenv("KODAMA_PLATFORM__DONOR_APP_URL", "https://dev.donor.kodama.house")
	t.Setenv("KODAMA_PLATFORM__API_TOKEN", "service")
	cfg, err := config.Load(filepath.Join("..", "..", "..", "config"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Platform.ListenerAppURL != "https://dev.listener.kodama.house" || cfg.Platform.DonorAppURL != "https://dev.donor.kodama.house" {
		t.Fatalf("app urls = %q, %q", cfg.Platform.ListenerAppURL, cfg.Platform.DonorAppURL)
	}
	if cfg.Platform.APIToken != "service" {
		t.Fatalf("api token not read from env")
	}
}

func TestVoiceSwitchesDefaultOnAndTurnOffByEnv(t *testing.T) {
	cfg, err := config.Load("../../../config")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	v := cfg.Voice
	if !v.Speculate || !v.ParallelGates || !v.Fillers || !v.ChunkedTTS {
		t.Fatalf("base.yaml should switch every voice part on: %+v", v)
	}
	t.Setenv("KODAMA_VOICE__FILLERS", "false")
	t.Setenv("KODAMA_VOICE__CHUNKED_TTS", "false")
	cfg, err = config.Load("../../../config")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Voice.Fillers || cfg.Voice.ChunkedTTS || !cfg.Voice.Speculate {
		t.Fatalf("env should switch fillers and chunked TTS off only: %+v", cfg.Voice)
	}
}
