package telemetry

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/prometheus"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
)

// ModelEvent is one model call exported as OTel metrics.
type ModelEvent struct {
	PresenceID   string
	Kind         string
	Component    string
	Provider     string
	Model        string
	Placement    string
	InputTokens  int64
	OutputTokens int64
	CachedTokens int64
	AudioSeconds float64
	Characters   int
	TTFTSeconds  float64
}

var (
	metricsOnce sync.Once
	metricsErr  error

	tokenCounter   metric.Int64Counter
	audioCounter   metric.Float64Counter
	charCounter    metric.Int64Counter
	callCounter    metric.Int64Counter
	sessionCounter metric.Int64Counter
	ttftHist       metric.Float64Histogram
	sessionHist    metric.Float64Histogram
)

// InstallMetrics registers a Prometheus exporter on the global meter
// provider. It is safe to call more than once.
func InstallMetrics() error {
	metricsOnce.Do(func() {
		exporter, err := prometheus.New()
		if err != nil {
			metricsErr = err
			return
		}
		provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(exporter))
		otel.SetMeterProvider(provider)
		m := otel.Meter("kodama")
		tokenCounter, err = m.Int64Counter("kodama_model_tokens_total",
			metric.WithDescription("Model tokens by direction, component, provider and model"))
		if err != nil {
			metricsErr = err
			return
		}
		audioCounter, err = m.Float64Counter("kodama_audio_seconds_total",
			metric.WithDescription("STT and TTS audio seconds"))
		if err != nil {
			metricsErr = err
			return
		}
		charCounter, err = m.Int64Counter("kodama_tts_characters_total",
			metric.WithDescription("Characters sent to TTS or returned by STT"))
		if err != nil {
			metricsErr = err
			return
		}
		callCounter, err = m.Int64Counter("kodama_model_calls_total",
			metric.WithDescription("Model calls, including embeddings that report no tokens"))
		if err != nil {
			metricsErr = err
			return
		}
		sessionCounter, err = m.Int64Counter("kodama_sessions_total",
			metric.WithDescription("Sessions closed"))
		if err != nil {
			metricsErr = err
			return
		}
		ttftHist, err = m.Float64Histogram("kodama_llm_ttft_seconds",
			metric.WithDescription("LLM time to first token"),
			metric.WithUnit("s"))
		if err != nil {
			metricsErr = err
			return
		}
		sessionHist, err = m.Float64Histogram("kodama_session_active_seconds",
			metric.WithDescription("Connected seconds excluding pause and grace"),
			metric.WithUnit("s"))
		if err != nil {
			metricsErr = err
			return
		}
	})
	return metricsErr
}

// MetricsHandler serves Prometheus text on /metrics.
func MetricsHandler() http.Handler {
	return promhttp.Handler()
}

// ServeMetrics listens on addr until ctx is cancelled. addr "" does nothing.
func ServeMetrics(ctx context.Context, addr string) {
	if addr == "" {
		return
	}
	mux := http.NewServeMux()
	mux.Handle("/metrics", MetricsHandler())
	srv := &http.Server{Addr: addr, Handler: mux}
	go func() {
		slog.Info("metrics listening", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Warn("metrics server", "err", err)
		}
	}()
	go func() {
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shut)
	}()
}

func attrs(ev ModelEvent) attribute.Set {
	return attribute.NewSet(
		attribute.String("presence_id", ev.PresenceID),
		attribute.String("kind", ev.Kind),
		attribute.String("component", ev.Component),
		attribute.String("provider", ev.Provider),
		attribute.String("model", ev.Model),
		attribute.String("placement", ev.Placement),
	)
}

// RecordModel adds counters for one call. A missing meter is a no-op.
func RecordModel(ev ModelEvent) {
	if tokenCounter == nil || ev.PresenceID == "" {
		return
	}
	ctx := context.Background()
	set := attrs(ev)
	opt := metric.WithAttributeSet(set)
	callCounter.Add(ctx, 1, opt)
	if ev.InputTokens > 0 {
		tokenCounter.Add(ctx, ev.InputTokens, metric.WithAttributeSet(attribute.NewSet(
			attribute.String("presence_id", ev.PresenceID),
			attribute.String("kind", ev.Kind),
			attribute.String("component", ev.Component),
			attribute.String("provider", ev.Provider),
			attribute.String("model", ev.Model),
			attribute.String("placement", ev.Placement),
			attribute.String("direction", "input"),
		)))
	}
	if ev.OutputTokens > 0 {
		tokenCounter.Add(ctx, ev.OutputTokens, metric.WithAttributeSet(attribute.NewSet(
			attribute.String("presence_id", ev.PresenceID),
			attribute.String("kind", ev.Kind),
			attribute.String("component", ev.Component),
			attribute.String("provider", ev.Provider),
			attribute.String("model", ev.Model),
			attribute.String("placement", ev.Placement),
			attribute.String("direction", "output"),
		)))
	}
	if ev.CachedTokens > 0 {
		tokenCounter.Add(ctx, ev.CachedTokens, metric.WithAttributeSet(attribute.NewSet(
			attribute.String("presence_id", ev.PresenceID),
			attribute.String("kind", ev.Kind),
			attribute.String("component", ev.Component),
			attribute.String("provider", ev.Provider),
			attribute.String("model", ev.Model),
			attribute.String("placement", ev.Placement),
			attribute.String("direction", "cached"),
		)))
	}
	if ev.AudioSeconds > 0 {
		audioCounter.Add(ctx, ev.AudioSeconds, opt)
	}
	if ev.Characters > 0 && (ev.Component == "tts" || ev.Component == "stt") {
		charCounter.Add(ctx, int64(ev.Characters), opt)
	}
	if ev.TTFTSeconds > 0 && ttftHist != nil {
		ttftHist.Record(ctx, ev.TTFTSeconds, opt)
	}
}

// RecordSession counts one closed session and its connected seconds.
func RecordSession(presenceID, kind, role string, activeSeconds float64) {
	if sessionCounter == nil || presenceID == "" {
		return
	}
	ctx := context.Background()
	opt := metric.WithAttributes(
		attribute.String("presence_id", presenceID),
		attribute.String("kind", kind),
		attribute.String("role", role),
	)
	sessionCounter.Add(ctx, 1, opt)
	if activeSeconds > 0 && sessionHist != nil {
		sessionHist.Record(ctx, activeSeconds, opt)
	}
}
