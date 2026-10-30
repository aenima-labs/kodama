package telemetry

import (
	"context"
	"log/slog"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// Fail records err on span. The message is always stored. The stack trace is
// written on the exception event only when otel.instruments.exception.stack is on.
func Fail(span trace.Span, err error) {
	if span == nil || err == nil {
		return
	}
	opts := []trace.EventOption{}
	if Enabled("exception.stack") {
		opts = append(opts, trace.WithStackTrace(true))
	}
	span.RecordError(err, opts...)
	span.SetStatus(codes.Error, err.Error())
}

// Run starts a child span named name, runs fn with that span on ctx, and ends
// the span. WithNamespace skips the span and hooks when that namespace is off.
// Hook errors and panics are logged and do not replace fn's error.
func Run(ctx context.Context, name string, fn func(context.Context) error, opts ...RunOption) error {
	cfg := runConfig{}
	for _, opt := range opts {
		opt(&cfg)
	}
	if cfg.namespace != "" && !Enabled(cfg.namespace) {
		return fn(ctx)
	}
	startOpts := make([]trace.SpanStartOption, 0, 1)
	if len(cfg.attrs) > 0 {
		startOpts = append(startOpts, trace.WithAttributes(cfg.attrs...))
	}
	ctx, span := Tracer().Start(ctx, name, startOpts...)
	defer span.End()
	if cfg.before != nil {
		runHook("before", func() error { return cfg.before(ctx) })
	}
	err := fn(ctx)
	if err != nil {
		Fail(span, err)
	}
	if cfg.after != nil {
		runHook("after", func() error { return cfg.after(ctx, err) })
	}
	return err
}

func runHook(name string, fn func() error) {
	defer func() {
		if rec := recover(); rec != nil {
			slog.Error("telemetry hook panic", "hook", name, "recover", rec)
		}
	}()
	if err := fn(); err != nil {
		slog.Error("telemetry hook", "hook", name, "err", err)
	}
}

// Observe starts a child span named name, runs fn, and stores fn's result as
// the span input. A disabled namespace calls fn and returns: no span and no
// JSON copy. A marshal failure is logged; Observe still returns fn's result.
func Observe[T any](ctx context.Context, name, namespace string, fn func(context.Context) (T, error)) (T, error) {
	if namespace != "" && !Enabled(namespace) {
		return fn(ctx)
	}
	ctx, span := Tracer().Start(ctx, name)
	defer span.End()
	out, err := fn(ctx)
	if err != nil {
		Fail(span, err)
		return out, err
	}
	AttachIO(ctx, out, nil)
	return out, nil
}

// Set writes attributes on the span already in ctx. Inside Run, that span is
// the one Run started.
func Set(ctx context.Context, attrs ...attribute.KeyValue) {
	if len(attrs) == 0 {
		return
	}
	trace.SpanFromContext(ctx).SetAttributes(attrs...)
}

// RunOption configures Run.
type RunOption func(*runConfig)

type runConfig struct {
	namespace string
	attrs     []attribute.KeyValue
	before    func(context.Context) error
	after     func(context.Context, error) error
}

// WithNamespace names the wrapper for otel.instruments. Empty means always on.
func WithNamespace(ns string) RunOption {
	return func(c *runConfig) { c.namespace = ns }
}

// WithAttributes sets attributes on the span before fn runs.
func WithAttributes(attrs ...attribute.KeyValue) RunOption {
	return func(c *runConfig) { c.attrs = attrs }
}

// WithBefore runs after the span starts and before fn. A returned error is
// logged; fn still runs.
func WithBefore(fn func(context.Context) error) RunOption {
	return func(c *runConfig) { c.before = fn }
}

// WithAfter runs after fn with fn's error, before the span ends. A returned
// error is logged; Run still returns fn's error.
func WithAfter(fn func(context.Context, error) error) RunOption {
	return func(c *runConfig) { c.after = fn }
}
