package telemetry

import (
	"context"
	"fmt"
	"os"
	"sync"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	otellog "go.opentelemetry.io/otel/log/global"
	"go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"
)

const (
	serviceName = "kodama"
	tracerName  = "kodama"
)

var (
	sinkMu sync.RWMutex
	sink   *Sink
)

// Config is the otel: block from config/base.yaml.
type Config struct {
	Enabled               bool
	CaptureMessageContent string // eval | all | none
	Exporter              string // none | otlp
	Instruments           map[string]any
}

// Install sets the process TracerProvider and LoggerProvider. Always attaches
// an in-process turn sink. Adds OTLP HTTP when exporter is otlp or
// OTEL_EXPORTER_OTLP_ENDPOINT is set. Stores the instruments tree even when
// tracing is off so Enabled() stays false for every namespace.
func Install(ctx context.Context, cfg Config) (func(context.Context) error, error) {
	if err := InstallMetrics(); err != nil {
		return nil, fmt.Errorf("otel metrics: %w", err)
	}
	setInstruments(cfg.Instruments, cfg.Enabled)
	if !cfg.Enabled {
		return func(context.Context) error {
			setInstruments(nil, false)
			return nil
		}, nil
	}

	switch cfg.CaptureMessageContent {
	case "eval", "all":
		if err := os.Setenv("OTEL_INSTRUMENTATION_GENAI_CAPTURE_MESSAGE_CONTENT", "true"); err != nil {
			return nil, fmt.Errorf("set capture env: %w", err)
		}
	}

	// Default() carries the SDK schema; a second SchemaURL on service.name
	// makes Merge return ErrSchemaURLConflict.
	res, err := resource.Merge(resource.Default(), resource.NewSchemaless(
		semconv.ServiceName(serviceName),
	))
	if err != nil {
		return nil, fmt.Errorf("otel resource: %w", err)
	}

	turnSink := NewSink()
	setSink(turnSink)

	tpOpts := []sdktrace.TracerProviderOption{
		sdktrace.WithResource(res),
		sdktrace.WithSpanProcessor(turnSink),
	}
	lpOpts := []log.LoggerProviderOption{
		log.WithResource(res),
		log.WithProcessor(dropLogProcessor{}),
	}

	useOTLP := cfg.Exporter == "otlp" || os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") != ""
	var shutdowns []func(context.Context) error
	if useOTLP {
		traceExp, err := otlptracehttp.New(ctx)
		if err != nil {
			return nil, fmt.Errorf("otlp trace exporter: %w", err)
		}
		tpOpts = append(tpOpts, sdktrace.WithBatcher(traceExp))
		shutdowns = append(shutdowns, traceExp.Shutdown)

		logExp, err := otlploghttp.New(ctx)
		if err != nil {
			return nil, fmt.Errorf("otlp log exporter: %w", err)
		}
		lpOpts = append(lpOpts, log.WithProcessor(log.NewBatchProcessor(logExp)))
		shutdowns = append(shutdowns, logExp.Shutdown)
	}

	tp := sdktrace.NewTracerProvider(tpOpts...)
	lp := log.NewLoggerProvider(lpOpts...)
	otel.SetTracerProvider(tp)
	otellog.SetLoggerProvider(lp)
	shutdowns = append(shutdowns, tp.Shutdown, lp.Shutdown)

	return func(ctx context.Context) error {
		var first error
		for i := len(shutdowns) - 1; i >= 0; i-- {
			if err := shutdowns[i](ctx); err != nil && first == nil {
				first = err
			}
		}
		setSink(nil)
		setInstruments(nil, false)
		return first
	}, nil
}

// Tracer returns the Kodama tracer.
func Tracer() trace.Tracer {
	return otel.Tracer(tracerName)
}

// Take returns and removes the ended turn subtree from the process sink.
func Take(traceID, turnSpanID string) []SpanDump {
	sinkMu.RLock()
	s := sink
	sinkMu.RUnlock()
	if s == nil {
		return nil
	}
	return s.Take(traceID, turnSpanID)
}

// Drop discards leftover ended spans for traceID from the process sink.
func Drop(traceID string) {
	sinkMu.RLock()
	s := sink
	sinkMu.RUnlock()
	if s == nil {
		return
	}
	s.Drop(traceID)
}

func setSink(s *Sink) {
	sinkMu.Lock()
	sink = s
	sinkMu.Unlock()
}

// dropLogProcessor accepts ADK gen_ai logs so a LoggerProvider is installed,
// then discards them. SQL persistence never stores log bodies.
type dropLogProcessor struct{}

func (dropLogProcessor) Enabled(context.Context, log.EnabledParameters) bool { return true }
func (dropLogProcessor) OnEmit(context.Context, *log.Record) error           { return nil }
func (dropLogProcessor) Shutdown(context.Context) error                      { return nil }
func (dropLogProcessor) ForceFlush(context.Context) error                    { return nil }
