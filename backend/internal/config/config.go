// Package config loads the structured YAML configuration.
//
// Merge order (later wins):
//  1. config/base.yaml
//  2. config/{KODAMA_ENV}.yaml   (default: local)
//  3. config/secrets.yaml        (if present)
//  4. Env-var overrides          KODAMA_SECTION__KEY -> section.key
//
// Additional env vars (not in YAML):
//
//	KODAMA_MEMOROME_ROOT — path to memorome volume root (default: /memoromes)
//	KODAMA_WIKI_ROOT — deprecated alias for KODAMA_MEMOROME_ROOT (one release)
//
// See .cursor/rules/config-yaml.mdc for the full convention.
package config

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// Config is the fully resolved configuration tree.
type Config struct {
	Env  string     `mapstructure:"env"`
	HTTP HTTPConfig `mapstructure:"http"`
	DB   DBConfig   `mapstructure:"database"`
	NATS NATSConfig `mapstructure:"nats"`
	LK   LKConfig   `mapstructure:"livekit"`

	Ollama   OllamaConfig   `mapstructure:"ollama"`
	Whisper  WhisperConfig  `mapstructure:"whisper"`
	Piper    PiperConfig    `mapstructure:"piper"`
	Storage  StorageConfig  `mapstructure:"storage"`
	Log      LogConfig      `mapstructure:"log"`
	Models   ModelsConfig   `mapstructure:"models"`
	Pipeline PipelineConfig `mapstructure:"pipeline"`

	Auth          AuthConfig      `mapstructure:"auth"`
	Discovery     DiscoveryConfig `mapstructure:"discovery"`
	DevListenerID string          `mapstructure:"dev_listener_id"`
	VAD           VADConfig       `mapstructure:"vad"`
	Voice         VoiceConfig     `mapstructure:"voice"`
	OTEL          OTELConfig      `mapstructure:"otel"`
	Platform      PlatformConfig  `mapstructure:"platform"`
	Memorome      MemoromeConfig  `mapstructure:"memorome"`
	Sentry        SentryConfig    `mapstructure:"sentry"`
}

// SentryConfig is error reporting to Sentry (internal/errreport). An empty
// DSN turns it off. Hosted deploys set KODAMA_SENTRY__DSN and
// KODAMA_SENTRY__ENVIRONMENT (dev, prod); KODAMA_ENV is gcp for both.
type SentryConfig struct {
	DSN         string `mapstructure:"dsn"`
	Environment string `mapstructure:"environment"`
}

// MemoromeConfig is volume layout for memorome markdown (not the SQLite index).
type MemoromeConfig struct {
	// StarterRoot is the directory of git-shipped fixtures (donor-elias/…).
	// Empty walks up from cwd then falls back to /memorome-starter (the
	// path the Kodama image copies the starter to).
	StarterRoot string `mapstructure:"starter_root"`
}

const (
	OTELStoreSQLite = "sqlite"
	OTELStoreNone   = "none"
)

// OTELConfig controls process tracing. Span dumps persist in session_traces
// when Store is sqlite. ADK gen_ai message bodies stay off the SQL blob.
// OpenAI HTTP capture stores scalar probes on the span and conversation
// bodies on SpanDump.Input/Output while instruments.openai.http is on.
type OTELConfig struct {
	Enabled               bool           `mapstructure:"enabled"`
	CaptureMessageContent string         `mapstructure:"capture_message_content"` // eval | all | none
	Exporter              string         `mapstructure:"exporter"`                // none | otlp
	Store                 string         `mapstructure:"store"`                   // sqlite | none
	Instruments           map[string]any `mapstructure:"instruments"`
}

// PlatformConfig configures kodama-platform (cmd/platform): the platform
// web build, Google OAuth sign-in, and the Circumstances eval runner. The
// catalog connection is database.url.
type PlatformConfig struct {
	// Port the platform listens on. Default 8090.
	Port int `mapstructure:"port"`
	// PublicURL is the externally visible origin (OAuth redirect base and
	// cookie Secure flag), e.g. https://platform.kodama.house.
	PublicURL string `mapstructure:"public_url"`
	// APIBaseURL is kodama-api as seen from the eval job (KODAMA_API_URL).
	APIBaseURL string `mapstructure:"api_base_url"`
	// WebDir is an optional static web root to serve; empty disables it (the
	// frontend lives in platform/frontend).
	WebDir string `mapstructure:"web_dir"`
	// AllowedDomains is a comma-separated list of email domains whose Google
	// accounts auto-register as operators.
	AllowedDomains string `mapstructure:"allowed_domains"`
	// AllowedEmails is a comma-separated list of Google primary emails that
	// auto-register even when the domain is not in AllowedDomains. Use this
	// for operators whose company address is a Gmail send-as alias.
	AllowedEmails string `mapstructure:"allowed_emails"`
	// OAuthClientID / OAuthClientSecret are the Google OAuth web client.
	OAuthClientID     string `mapstructure:"oauth_client_id"`
	OAuthClientSecret string `mapstructure:"oauth_client_secret"`
	// SessionSecret signs the session cookie. Empty generates a random key at
	// boot (sessions do not survive restarts).
	SessionSecret string `mapstructure:"session_secret"`
	// DevAllowAny skips the domain allowlist. Never set outside local dev.
	DevAllowAny bool `mapstructure:"dev_allow_any"`
	// JobToken authenticates the eval job's result callbacks
	// (requireJobToken). Circumstances runs post with a per-run capability
	// from the provider request instead.
	JobToken string `mapstructure:"job_token"`
	// APIToken is the bearer the platform presents to kodama-api (settings
	// deploy, trace and eval proxies); kodama-api holds it as auth.admin_token.
	// It is never accepted for platform sign-in. Empty falls back to
	// auth.admin_token, which the laptop stack shares between both services.
	APIToken string `mapstructure:"api_token"`
	// EvalRunner selects how runs execute: "none" (record only), "exec"
	// (EvalExecCommand on this host), "http" (POST EvalJobURL), or
	// "cloudrun" (Cloud Run Job).
	EvalRunner string `mapstructure:"eval_runner"`
	// EvalExecCommand is the shell command for eval_runner=exec; it receives
	// the CIRCUMSTANCES_* / KODAMA_* env vars documented in
	// internal/app/platform/evals.go.
	EvalExecCommand string `mapstructure:"eval_exec_command"`
	// EvalJobURL is the Circumstances catalogue origin
	// (kodama-circumstances-catalog). eval_runner=http POSTs runs there.
	// Every runner reads pack indexes and case definitions from it when it is
	// set. On Cloud Run, Terraform points this at circumstances-catalog-<env>
	// while runs execute as the Cloud Run Job circumstances-run-<env>.
	EvalJobURL string `mapstructure:"eval_job_url"`
	// Cloud Run Job coordinates for eval_runner=cloudrun.
	EvalJobProject string `mapstructure:"eval_job_project"`
	EvalJobRegion  string `mapstructure:"eval_job_region"`
	EvalJobName    string `mapstructure:"eval_job_name"`
	// Packs lists the eval packs the platform offers, comma-separated ids.
	Packs string `mapstructure:"packs"`
	// PrometheusURL is the Prometheus HTTP API (local container or the
	// Managed Prometheus query endpoint). Empty disables usage charts.
	PrometheusURL string `mapstructure:"prometheus_url"`
	// ListenerAppURL and DonorAppURL are the family web apps. An invite's
	// enrollment link is <url>/l/enroll/<code>. Empty omits the link.
	ListenerAppURL string `mapstructure:"listener_app_url"`
	DonorAppURL    string `mapstructure:"donor_app_url"`
	// SMTP sends invite emails. An empty SMTPHost turns email off: links are
	// still minted, and operators hand them over themselves. Port 465 is
	// implicit TLS; other ports use STARTTLS.
	SMTPHost     string `mapstructure:"smtp_host"`
	SMTPPort     int    `mapstructure:"smtp_port"`
	SMTPUsername string `mapstructure:"smtp_username"`
	SMTPPassword string `mapstructure:"smtp_password"`
	// MailFrom is the From of invite emails, e.g. "Kodama <invites@kodama.house>".
	// MailReplyTo, when set, is where a recipient's reply goes.
	MailFrom    string `mapstructure:"mail_from"`
	MailReplyTo string `mapstructure:"mail_reply_to"`
}

// AllowedDomainList splits AllowedDomains into lowercase domains.
func (p PlatformConfig) AllowedDomainList() []string {
	return splitCommaLower(p.AllowedDomains)
}

// AllowedEmailList splits AllowedEmails into lowercase addresses.
func (p PlatformConfig) AllowedEmailList() []string {
	return splitCommaLower(p.AllowedEmails)
}

func splitCommaLower(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.ToLower(strings.TrimSpace(part))
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// PackList splits Packs into ids.
func (p PlatformConfig) PackList() []string {
	var out []string
	for _, id := range strings.Split(p.Packs, ",") {
		if id = strings.TrimSpace(id); id != "" {
			out = append(out, id)
		}
	}
	return out
}

// DiscoveryConfig controls the in-process mDNS/Bonjour beacon.
// Local Docker must leave this off: multicast from the Linux VM never
// reaches the Mac LAN, and Register failing must not take down the API.
// `uv run inv dev.up` runs cmd/discoveryd on the host instead.
type DiscoveryConfig struct {
	Enabled bool `mapstructure:"enabled"`
}

// ModelsConfig selects providers and holds API credentials for cloud model services.
//
// Provider options:
//
//	STT:   "local" (whisper sidecar), "openai" (Whisper API)
//	TTS:   "local" (piper sidecar), "elevenlabs", "openai"
//	LLM:   "ollama-local" (ollama), "openai", "anthropic", "gemini"
//	Embed: "local" (ollama nomic-embed-text), "openai" (text-embedding-3-small),
//	       "llamacpp" (bge-m3 in infra/embedder), "openrouter" (bge-m3 on OpenRouter)
type ModelsConfig struct {
	// STTProvider selects the speech-to-text backend. Default: "local".
	STTProvider string `mapstructure:"stt_provider"`
	// TTSProvider selects the text-to-speech backend. Default: "local".
	TTSProvider string `mapstructure:"tts_provider"`
	// TTSFallbackProvider is an optional secondary TTS used only when the
	// primary fails with quota, auth, or rate-limit errors. Empty (the
	// default) means no fallback — primary failures stay loud. "openai"
	// is the only supported value today.
	TTSFallbackProvider string `mapstructure:"tts_fallback_provider"`
	// LLMProvider selects the language model backend. Default: "ollama-local".
	LLMProvider string `mapstructure:"llm_provider"`
	// LLMFallbackProvider is an optional second LLM provider. A call moves to
	// its default model when the slot's own model fails with 404, 429 or 5xx
	// after that model's retries. Empty (the default) means no fallback. It
	// is skipped for a slot that already runs on this provider.
	LLMFallbackProvider string `mapstructure:"llm_fallback_provider"`
	// EmbedProvider selects the embedding backend. Default: "local" (Ollama).
	EmbedProvider string `mapstructure:"embed_provider"`

	// OpenAIBaseURL is the OpenAI API root, including /v1 (Responses API).
	// Empty means https://api.openai.com/v1. A host without /v1 gets that suffix.
	OpenAIBaseURL string `mapstructure:"openai_base_url"`
	// OpenAIAPIKey is the API key for OpenAI (or compatible) endpoints.
	OpenAIAPIKey string `mapstructure:"openai_api_key"`
	// OpenAIModel is the chat-completion model for OpenAI. Default: "gpt-5.6-luna".
	OpenAIModel string `mapstructure:"openai_model"`
	// OpenAISTTModel is the speech-to-text model. Default: "whisper-1".
	OpenAISTTModel string `mapstructure:"openai_stt_model"`
	// OpenAITTSModel is the text-to-speech model. Default: "tts-1".
	OpenAITTSModel string `mapstructure:"openai_tts_model"`
	// OpenAITTSVoice is the voice used for OpenAI TTS. Default: "onyx".
	OpenAITTSVoice string `mapstructure:"openai_tts_voice"`
	// OpenAIEmbedModel is the embeddings model. Default: "text-embedding-3-small".
	OpenAIEmbedModel string `mapstructure:"openai_embed_model"`

	// LlamaCppEmbedURL is the bge-m3 llama.cpp server (infra/embedder) for
	// embed_provider llamacpp. Default: http://localhost:8081.
	LlamaCppEmbedURL string `mapstructure:"llamacpp_embed_url"`
	// OpenRouterAPIKey is the OpenRouter key for embed_provider openrouter.
	OpenRouterAPIKey string `mapstructure:"openrouter_api_key"`
	// OpenRouterEmbedProviders are the only providers OpenRouter may route
	// bge-m3 to. Default: deepinfra, parasail (both zero data retention).
	OpenRouterEmbedProviders []string `mapstructure:"openrouter_embed_providers"`
	// EmbedMaxChars cuts bge-m3 input to this many characters, the same on
	// every runtime: documents keep the start, queries the end. Default: 3000.
	EmbedMaxChars int `mapstructure:"embed_max_chars"`
	// EmbedQueryTimeoutMS bounds one bge-m3 query embedding; recall falls
	// back to keywords past it. 0: 1 s for llamacpp, 2 s for openrouter.
	EmbedQueryTimeoutMS int `mapstructure:"embed_query_timeout_ms"`

	// ElevenLabsAPIKey is the API key for ElevenLabs.
	ElevenLabsAPIKey string `mapstructure:"elevenlabs_api_key"`
	// ElevenLabsVoiceID is the voice ID used for ElevenLabs synthesis.
	// Default: "cgSgspJ2msm6clMCkdW9" (Jessica, a playful/bright voice).
	ElevenLabsVoiceID string `mapstructure:"elevenlabs_voice_id"`
	// ElevenLabsModelID is the ElevenLabs model. Default: "eleven_turbo_v2_5".
	ElevenLabsModelID string `mapstructure:"elevenlabs_model_id"`

	// GeminiBaseURL overrides the Vertex OpenAI-compat root used by the
	// billing probe and vision captions. Empty uses the project endpoint.
	// The chat LLM uses the genai Vertex client and ignores this.
	GeminiBaseURL string `mapstructure:"gemini_base_url"`
	// GeminiProject is the GCP project billed for Vertex Gemini calls.
	// Laptop and Cloud Run share this value; auth is Application Default Credentials.
	GeminiProject string `mapstructure:"gemini_project"`
	// GeminiLocation is the Vertex location. Empty means "global".
	GeminiLocation string `mapstructure:"gemini_location"`
	// GeminiModel is the chat model id. Default: "gemini-3.8-flash".
	GeminiModel string `mapstructure:"gemini_model"`
	// GeminiLiveLocation is the Vertex location of the Gemini Live engine
	// (realtime provider gemini-live). Live is not served on global or in
	// the EU regions (20 Nov 2026). Default: "us-central1".
	GeminiLiveLocation string `mapstructure:"gemini_live_location"`
	// GeminiLiveVoice is the prebuilt voice Gemini Live speaks in. Live has
	// no cloned voices. Default: "Kore". // cspell:disable-line
	GeminiLiveVoice string `mapstructure:"gemini_live_voice"`
	// GeminiLiveSilenceMs is how long Live's own end-of-speech detection
	// waits in silence before the listener's turn ends. Default: 800.
	GeminiLiveSilenceMs int `mapstructure:"gemini_live_silence_ms"`
	// GeminiLiveTurns is who decides when the listener's turn starts and
	// ends: "kodama" (Kodama's energy VAD marks activity for Live; the
	// default) or "live" (Live's own detection, which ended short questions
	// early in testing, 20 Nov 2026).
	GeminiLiveTurns string `mapstructure:"gemini_live_turns"`
	// GeminiLiveAudio is how Live's voice reaches the listener: "track" (an
	// audio track in the room, streamed in real time; the default) or
	// "clips" (tts.audio clips, which stuttered: Live sends audio at real
	// time, 24 Nov 2026).
	GeminiLiveAudio string `mapstructure:"gemini_live_audio"`

	// AnthropicBaseURL allows pointing at a custom Anthropic-compatible
	// endpoint. Default: https://api.anthropic.com.
	AnthropicBaseURL string `mapstructure:"anthropic_base_url"`
	// AnthropicAPIKey is the API key for Anthropic (Claude).
	AnthropicAPIKey string `mapstructure:"anthropic_api_key"`
	// AnthropicModel is the default Claude model. Default: "claude-sonnet-5".
	AnthropicModel string `mapstructure:"anthropic_model"`
	// AnthropicMaxTokens is the default max_tokens sent with every request —
	// Anthropic (unlike OpenAI/Ollama) requires this field on every call.
	// Default: 4096.
	AnthropicMaxTokens int `mapstructure:"anthropic_max_tokens"`

	// LLMTimeoutMS bounds one call to a cloud LLM (OpenAI, Anthropic, Gemini).
	// Vertex also receives it as x-server-timeout, so a value below a grounded
	// turn's thinking time ends the turn with 504 DEADLINE_EXCEEDED. The turn's
	// own context (60 s voice, 120 s text) still caps it. Default: 90000.
	LLMTimeoutMS int `mapstructure:"llm_timeout_ms"`
	// LLMRetries is how many times a cloud LLM call is retried on 429 and 5xx
	// (Vertex's shared capacity answers 429 RESOURCE_EXHAUSTED under load).
	// Default: 2.
	LLMRetries *int `mapstructure:"llm_retries"`

	// Classifiers is the provider, model, and generation settings for each
	// gate. "default" is required. An absent id uses that block as a whole.
	// A block that omits provider, model, or max_tokens is a config error.
	// These fields are never filled from llm_provider or a presence realtime slot.
	Classifiers map[string]ClassifierSettings `mapstructure:"classifiers"`
}

// ClassifierSettings is one classifier's model selection. Temperature 0 and
// an empty thinking mode are explicit values, not missing fields.
type ClassifierSettings struct {
	Provider       string  `mapstructure:"provider"`
	Model          string  `mapstructure:"model"`
	Temperature    float64 `mapstructure:"temperature"`
	MaxTokens      int     `mapstructure:"max_tokens"`
	TopP           float64 `mapstructure:"top_p"`
	ThinkingMode   string  `mapstructure:"thinking_mode"`
	ThinkingEffort string  `mapstructure:"thinking_effort"`
	ThinkingBudget int     `mapstructure:"thinking_budget"`
	// MaxRetries is how many times the OpenAI client retries this classifier
	// after a 429 or 5xx. Nil means 3. 0 tries once. Other providers ignore it.
	MaxRetries *int `mapstructure:"max_retries"`
}

// RetryLimit is the OpenAI retry count for this classifier. Nil means 3.
func (c ClassifierSettings) RetryLimit() int {
	if c.MaxRetries == nil {
		return 3
	}
	return *c.MaxRetries
}

// Classifier returns the settings for id. An id with no block gets default
// as a whole. A partial block, including default, is an error.
func (m ModelsConfig) Classifier(id string) (ClassifierSettings, error) {
	if err := m.ValidateClassifiers(); err != nil {
		return ClassifierSettings{}, err
	}
	if block, ok := m.Classifiers[id]; ok {
		return block, nil
	}
	return m.Classifiers["default"], nil
}

// ValidateClassifiers requires default, and requires every present block to
// name its provider, model, and max tokens.
func (m ModelsConfig) ValidateClassifiers() error {
	if len(m.Classifiers) == 0 {
		return fmt.Errorf("models.classifiers.default is required")
	}
	if _, ok := m.Classifiers["default"]; !ok {
		return fmt.Errorf("models.classifiers.default is required")
	}
	for id, block := range m.Classifiers {
		if block.Provider == "" || block.Model == "" || block.MaxTokens <= 0 {
			return fmt.Errorf("models.classifiers.%s requires provider, model, and max_tokens", id)
		}
		if block.MaxRetries != nil && *block.MaxRetries < 0 {
			return fmt.Errorf("models.classifiers.%s max_retries must be >= 0", id)
		}
	}
	return nil
}

// AuthConfig holds per-role static bearer tokens for local dev.
// In production, replace with OIDC / proper auth infrastructure.
type AuthConfig struct {
	DonorToken    string `mapstructure:"donor_token"`
	ListenerToken string `mapstructure:"listener_token"`
	// EvalToken authenticates the Python eval runner for /v1/eval/trials,
	// /v1/eval/fixtures, and text-mode sessions against kind=eval presences.
	EvalToken string `mapstructure:"eval_token"`
	// AdminToken authenticates Labs admin routes (presence catalog, invites, NFC).
	AdminToken string `mapstructure:"admin_token"`
	// WebAuthnRPID is the passkey relying party: the domain every family-app
	// origin sits under. Empty disables passkey sign-in.
	WebAuthnRPID string `mapstructure:"webauthn_rp_id"`
	// WebAuthnOrigins lists the exact origins (scheme, host and port) the
	// family apps run at, comma-separated.
	WebAuthnOrigins string `mapstructure:"webauthn_origins"`
}

// WebAuthnOriginList splits WebAuthnOrigins.
func (a AuthConfig) WebAuthnOriginList() []string {
	var out []string
	for _, part := range strings.Split(a.WebAuthnOrigins, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

type HTTPConfig struct {
	Port          int `mapstructure:"port"`
	ReadTimeoutS  int `mapstructure:"read_timeout_s"`
	WriteTimeoutS int `mapstructure:"write_timeout_s"`
}

func (h HTTPConfig) ReadTimeout() time.Duration  { return time.Duration(h.ReadTimeoutS) * time.Second }
func (h HTTPConfig) WriteTimeout() time.Duration { return time.Duration(h.WriteTimeoutS) * time.Second }

type DBConfig struct {
	// Path is the filesystem path to the SQLite file that holds sessions,
	// turns, onboarding, and the memorome index.
	// Defaults to /data/kodama.db (GCP) or ./data/kodama.db (local).
	Path string `mapstructure:"path"`
	// URL is the Postgres DSN of the platform catalog (presences, operators,
	// invites, NFC keys, eval runs). Empty keeps presences in SQLite only;
	// kodama-platform requires it.
	URL string `mapstructure:"url"`
	// PresencesDir is the directory of per-presence SQLite files.
	// Empty means <dir(Path)>/presences.
	PresencesDir string `mapstructure:"presences_dir"`
	MaxOpen      int    `mapstructure:"max_open"`
	MaxIdle      int    `mapstructure:"max_idle"`
}

func (d DBConfig) PresencesPath() string {
	if d.PresencesDir != "" {
		return d.PresencesDir
	}
	return filepath.Join(filepath.Dir(d.Path), "presences")
}

type NATSConfig struct {
	URL      string `mapstructure:"url"`
	Embed    bool   `mapstructure:"embed"`     // when true, start an in-process NATS JetStream server
	StoreDir string `mapstructure:"store_dir"` // JetStream file store path; defaults to <os.TempDir>/kodama-nats
}

type LKConfig struct {
	URL       string `mapstructure:"url"`
	PublicURL string `mapstructure:"public_url"` // URL returned to clients; defaults to URL if empty
	APIKey    string `mapstructure:"api_key"`
	APISecret string `mapstructure:"api_secret"`
}

// ClientURL returns the LiveKit URL to hand to clients.
// Uses PublicURL when set (for Docker deployments where the internal URL differs from the external one).
func (l LKConfig) ClientURL() string {
	if l.PublicURL != "" {
		return l.PublicURL
	}
	return l.URL
}

type OllamaConfig struct {
	BaseURL    string `mapstructure:"base_url"`
	Model      string `mapstructure:"model"`
	EmbedModel string `mapstructure:"embed_model"`
	TimeoutMS  int    `mapstructure:"timeout_ms"`
	// NumCtx is the context length sent to Ollama as num_ctx on every chat
	// call. Zero sends none, and Ollama then uses its own default, which is
	// shorter than a memorizer prompt and cuts it without an error.
	NumCtx int `mapstructure:"num_ctx"`
	// Think is "on" or "off" for models that can reason before they answer
	// (gemma4, for one). Empty sends nothing and Ollama then thinks by default.
	Think string `mapstructure:"think"`
}

type WhisperConfig struct {
	BaseURL  string `mapstructure:"base_url"`
	Model    string `mapstructure:"model"`
	Language string `mapstructure:"language"`
}

type PiperConfig struct {
	BaseURL string `mapstructure:"base_url"`
	Voice   string `mapstructure:"voice"`
}

type StorageConfig struct {
	Endpoint    string `mapstructure:"endpoint"`
	BucketMedia string `mapstructure:"bucket_media"`
	AccessKey   string `mapstructure:"access_key"`
	SecretKey   string `mapstructure:"secret_key"`
}

type LogConfig struct {
	Level  string `mapstructure:"level"`
	Format string `mapstructure:"format"`
}

// PipelineConfig tunes the pipeline worker's memorizer ingest scanner.
// The session-end NATS trigger (see voice_session.maybePublishMaintainJob)
// remains the fast path; this scanner is the continuously-running backstop
// that folds a session into the compiled memorome even if that trigger is missed
// (process restart, dropped message, unclean disconnect).
type PipelineConfig struct {
	// MaintainIntervalMS is how often the scanner looks for sessions that
	// need maintaining. Default (if 0): 60000 (60s).
	MaintainIntervalMS int `mapstructure:"maintain_interval_ms"`
	// MaintainSettleMS is how long a session's most recent turn must be
	// quiet before the scanner will pick it up, so an in-progress
	// conversation is never grabbed mid-session. Default (if 0): 30000 (30s).
	MaintainSettleMS int `mapstructure:"maintain_settle_ms"`
	// ContradictionIntervalMS is how often a presence's recently changed donor
	// pages are checked for claims that cannot both be true (the contradiction
	// pass). Default (if 0): 21600000 (6h). A negative value turns it off.
	ContradictionIntervalMS int `mapstructure:"contradiction_interval_ms"`
}

// ContradictionInterval returns the contradiction pass interval: the default
// when unset, zero when disabled (negative).
func (p PipelineConfig) ContradictionInterval() time.Duration {
	switch {
	case p.ContradictionIntervalMS < 0:
		return 0
	case p.ContradictionIntervalMS == 0:
		return 6 * time.Hour
	}
	return time.Duration(p.ContradictionIntervalMS) * time.Millisecond
}

// MaintainInterval returns the configured maintenance scan interval,
// falling back to a sane default when unset.
func (p PipelineConfig) MaintainInterval() time.Duration {
	if p.MaintainIntervalMS <= 0 {
		return 60 * time.Second
	}
	return time.Duration(p.MaintainIntervalMS) * time.Millisecond
}

// MaintainSettle returns the configured settle window, falling back to a
// sane default when unset.
func (p PipelineConfig) MaintainSettle() time.Duration {
	if p.MaintainSettleMS <= 0 {
		return 30 * time.Second
	}
	return time.Duration(p.MaintainSettleMS) * time.Millisecond
}

// VoiceConfig switches the parts of a voice turn that keep the conversation
// moving while a reply is prepared (docs/09-latency.md "Filling the
// silence"). The zero value is the old strictly sequential turn: gates one
// after another, no speculation, no fillers, one whole-reply TTS clip.
type VoiceConfig struct {
	// Speculate starts the listener reply on a forked ADK session as soon as
	// a speech chunk is transcribed, while the addressing and end-of-turn
	// gates run. The fork is adopted when the dispatched turn text matches
	// and dropped otherwise. Donor sessions never speculate: their
	// onboarding tools write state.
	Speculate bool `mapstructure:"speculate"`
	// ParallelGates runs the addressing and end-of-turn classifiers
	// together instead of one after the other.
	ParallelGates bool `mapstructure:"parallel_gates"`
	// Fillers plays a short pre-synthesized phrase ("Hmm.", "Let me look
	// into that.") when no reply audio has started FillerAfterMs after the
	// user stopped speaking, and another when the reply starts a memorome
	// lookup. Needs a client that queues tts.audio clips.
	Fillers bool `mapstructure:"fillers"`
	// FillerAfterMs is measured from the end of the user's speech (the VAD
	// flush), not from dispatch. 0 means 1500.
	FillerAfterMs int `mapstructure:"filler_after_ms"`
	// ChunkedTTS speaks a reply sentence by sentence, synthesizing the next
	// chunk while the client plays the current one. Needs a client that
	// queues tts.audio clips, or the voice track; older clients get one
	// whole clip.
	ChunkedTTS bool `mapstructure:"chunked_tts"`
	// Audio is how the cascade's speech reaches the client: "track" (the
	// agent's Opus voice track in the room, played as it is sent) or
	// "clips" (tts.audio clips on the data channel, which the 13–14 Nov
	// 2026 incidents came from). Empty means clips. The Gemini Live engine
	// has its own switch, models.gemini_live_audio.
	Audio string `mapstructure:"audio"`
}

// VoiceTrack reports whether the cascade speaks on the agent's voice track.
func (v VoiceConfig) VoiceTrack() bool { return v.Audio == "track" }

// VADConfig controls energy-based voice activity detection in the agent-worker.
type VADConfig struct {
	// SpeechThreshold is the RMS amplitude (0–32767 scale) above which a 20ms
	// frame is considered voiced. Increase to reduce false positives in noisy
	// environments; decrease for quiet speakers.
	SpeechThreshold float64 `mapstructure:"speech_threshold"`
	// StartFrames is the number of consecutive voiced frames required to
	// confirm that speech has started (20ms per frame → 3 = 60ms).
	StartFrames int `mapstructure:"start_frames"`
	// EndSilenceFrames is the number of consecutive silent frames required to
	// confirm that speech has ended (20ms per frame → 30 = 600ms).
	EndSilenceFrames int `mapstructure:"end_silence_frames"`
	// PreRollFrames is the number of frames to include before the speech-start
	// detection point, preserving audio that predates the VAD trigger.
	PreRollFrames int `mapstructure:"pre_roll_frames"`
	// MaxUtteranceFrames caps the length of a single utterance before it is
	// force-flushed to STT even without trailing silence (safety valve against
	// an unbounded speech buffer). 20ms per frame → 1500 = 30s. 0 disables it.
	MaxUtteranceFrames int `mapstructure:"max_utterance_frames"`
	// MinUtteranceFrames drops utterances shorter than this after trailing-
	// silence trimming, filtering brief noise/echo blips before they reach
	// STT. 20ms per frame → 5 = 100ms. 0 disables it.
	MinUtteranceFrames int `mapstructure:"min_utterance_frames"`
	// InterruptThreshold is the RMS amplitude above which a frame counts
	// toward a barge-in while the agent is speaking (muted) — deliberately
	// higher than speech_threshold since there is no acoustic echo
	// cancellation and the agent's own TTS echo must not be mistaken for the
	// user interrupting. 0 disables barge-in detection.
	InterruptThreshold float64 `mapstructure:"interrupt_threshold"`
	// InterruptStartFrames is the number of consecutive frames above
	// InterruptThreshold required to confirm a deliberate interruption
	// (20ms per frame → 8 = 160ms). 0 disables barge-in detection.
	InterruptStartFrames int `mapstructure:"interrupt_start_frames"`
}

// MemoromeRoot returns the memorome volume root, falling back to /memoromes.
// KODAMA_WIKI_ROOT is accepted for one release with a startup warning.
func MemoromeRoot() string {
	if v := os.Getenv("KODAMA_MEMOROME_ROOT"); v != "" {
		return v
	}
	if v := os.Getenv("KODAMA_WIKI_ROOT"); v != "" {
		slog.Warn("KODAMA_WIKI_ROOT is deprecated; use KODAMA_MEMOROME_ROOT")
		return v
	}
	return "/memoromes"
}

// StarterRoot is the on-disk tree of named fixtures (donor-elias/…).
func (c *Config) StarterRoot() string {
	if c != nil && c.Memorome.StarterRoot != "" {
		return c.Memorome.StarterRoot
	}
	return defaultStarterRoot()
}

func defaultStarterRoot() string {
	candidates := []string{
		"data/memorome-starter",
		"../data/memorome-starter",
		"../../data/memorome-starter",
		"/memorome-starter",
	}
	for _, dir := range candidates {
		if _, err := os.Stat(filepath.Join(dir, "donor-elias", "SCHEMA.md")); err == nil {
			return dir
		}
	}
	return "/memorome-starter"
}

// Load merges config files and env-var overrides into a Config struct.
// configDir is the path to the directory containing base.yaml, local.yaml, etc.
// (typically the repo-root/config/ directory).
func Load(configDir string) (*Config, error) {
	v := viper.New()

	env := os.Getenv("KODAMA_ENV")
	if env == "" {
		env = "local"
	}

	// 1. base.yaml
	v.SetConfigName("base")
	v.SetConfigType("yaml")
	v.AddConfigPath(configDir)
	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("reading base.yaml: %w", err)
	}

	// 2. {env}.yaml
	v.SetConfigName(env)
	if err := v.MergeInConfig(); err != nil && !isNotFound(err) {
		return nil, fmt.Errorf("merging %s.yaml: %w", env, err)
	}

	// 3. secrets.yaml (optional)
	v.SetConfigName("secrets")
	if err := v.MergeInConfig(); err != nil && !isNotFound(err) {
		return nil, fmt.Errorf("merging secrets.yaml: %w", err)
	}

	// 4. Env-var overrides: KODAMA__DATABASE__URL -> database.url
	v.SetEnvPrefix("KODAMA")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "__"))
	v.AutomaticEnv()

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("unmarshalling config: %w", err)
	}
	if cfg.OTEL.Store == "" {
		cfg.OTEL.Store = OTELStoreSQLite
	}
	if cfg.OTEL.Store != OTELStoreSQLite && cfg.OTEL.Store != OTELStoreNone {
		return nil, fmt.Errorf("otel.store: %q, want sqlite or none", cfg.OTEL.Store)
	}
	if cfg.Models.Classifiers != nil {
		if err := cfg.Models.ValidateClassifiers(); err != nil {
			return nil, err
		}
	}
	return &cfg, nil
}

func isNotFound(err error) bool {
	_, ok := err.(viper.ConfigFileNotFoundError)
	return ok
}
