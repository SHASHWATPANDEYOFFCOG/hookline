// Package telemetry wires logging, OpenTelemetry tracing and Prometheus metrics.
package telemetry

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.opentelemetry.io/otel/trace"
)

// NewLogger returns a JSON slog logger that adds trace_id/span_id from the context.
func NewLogger(service string) *slog.Logger {
	h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})
	return slog.New(traceHandler{h}).With("service", service)
}

type traceHandler struct{ slog.Handler }

func (t traceHandler) Handle(ctx context.Context, r slog.Record) error {
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		r.AddAttrs(slog.String("trace_id", sc.TraceID().String()), slog.String("span_id", sc.SpanID().String()))
	}
	return t.Handler.Handle(ctx, r)
}
func (t traceHandler) WithAttrs(a []slog.Attr) slog.Handler { return traceHandler{t.Handler.WithAttrs(a)} }
func (t traceHandler) WithGroup(n string) slog.Handler      { return traceHandler{t.Handler.WithGroup(n)} }

// InitTracing installs a tracer provider exporting OTLP/HTTP to endpoint. With no endpoint
// it still installs the W3C propagator, so trace context flows through the task row even
// when spans are not exported. The returned func flushes spans on shutdown.
func InitTracing(ctx context.Context, service, endpoint string) (func(context.Context) error, error) {
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	if endpoint == "" {
		return func(context.Context) error { return nil }, nil
	}
	exp, err := otlptracehttp.New(ctx, otlptracehttp.WithEndpointURL(endpoint))
	if err != nil {
		return nil, err
	}
	res := resource.NewSchemaless(semconv.ServiceName(service))
	tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exp), sdktrace.WithResource(res))
	otel.SetTracerProvider(tp)
	return tp.Shutdown, nil
}

// InjectTraceparent returns the W3C traceparent for ctx ("" if there is no active span).
func InjectTraceparent(ctx context.Context) string {
	c := propagation.MapCarrier{}
	propagation.TraceContext{}.Inject(ctx, c)
	return c["traceparent"]
}

// ExtractTraceparent returns ctx carrying the remote span context from a stored traceparent.
func ExtractTraceparent(ctx context.Context, tp string) context.Context {
	if tp == "" {
		return ctx
	}
	return propagation.TraceContext{}.Extract(ctx, propagation.MapCarrier{"traceparent": tp})
}

// Metrics holds every Hookline Prometheus collector. Names follow the spec.
type Metrics struct {
	Registry           *prometheus.Registry
	MessagesIngested   prometheus.Counter
	TasksPending       prometheus.Gauge
	DeliveryLag        prometheus.Histogram
	Attempts           *prometheus.CounterVec
	AttemptDuration    prometheus.Histogram
	BreakerState       *prometheus.GaugeVec
	BreakerTransitions *prometheus.CounterVec
	RateLimitDeferrals prometheus.Counter
	LeasesExpired      prometheus.Counter
	RedisFallbacks     *prometheus.CounterVec
	HTTPRequests       *prometheus.HistogramVec

	mu          sync.Mutex
	openBreaker map[string]struct{}
}

// MaxBreakerSeries bounds hookline_breaker_state cardinality (spec: top-N failing only).
const MaxBreakerSeries = 50

func NewMetrics() *Metrics {
	r := prometheus.NewRegistry()
	r.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	f := func(c prometheus.Collector) prometheus.Collector { r.MustRegister(c); return c }
	m := &Metrics{Registry: r, openBreaker: map[string]struct{}{}}
	m.MessagesIngested = f(prometheus.NewCounter(prometheus.CounterOpts{Name: "hookline_messages_ingested_total", Help: "Messages accepted by the API."})).(prometheus.Counter)
	m.TasksPending = f(prometheus.NewGauge(prometheus.GaugeOpts{Name: "hookline_tasks_pending", Help: "Delivery tasks in pending state (sampled by the janitor)."})).(prometheus.Gauge)
	m.DeliveryLag = f(prometheus.NewHistogram(prometheus.HistogramOpts{Name: "hookline_delivery_lag_seconds",
		Help:    "Message creation to first attempt start.",
		Buckets: []float64{.01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60, 300}})).(prometheus.Histogram)
	m.Attempts = f(prometheus.NewCounterVec(prometheus.CounterOpts{Name: "hookline_attempts_total", Help: "Delivery attempts by outcome."}, []string{"outcome"})).(*prometheus.CounterVec)
	m.AttemptDuration = f(prometheus.NewHistogram(prometheus.HistogramOpts{Name: "hookline_attempt_duration_seconds",
		Help: "Outbound HTTP attempt duration.", Buckets: prometheus.ExponentialBuckets(0.005, 2, 13)})).(prometheus.Histogram)
	m.BreakerState = f(prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "hookline_breaker_state",
		Help: "1 while an endpoint's breaker is open (bounded to the most recent failing endpoints)."}, []string{"endpoint"})).(*prometheus.GaugeVec)
	m.BreakerTransitions = f(prometheus.NewCounterVec(prometheus.CounterOpts{Name: "hookline_breaker_transitions_total", Help: "Breaker state changes."}, []string{"transition"})).(*prometheus.CounterVec)
	m.RateLimitDeferrals = f(prometheus.NewCounter(prometheus.CounterOpts{Name: "hookline_ratelimit_deferrals_total", Help: "Tasks deferred by an endpoint rate limit."})).(prometheus.Counter)
	m.LeasesExpired = f(prometheus.NewCounter(prometheus.CounterOpts{Name: "hookline_leases_expired_total", Help: "Expired leases returned to pending by the janitor."})).(prometheus.Counter)
	m.RedisFallbacks = f(prometheus.NewCounterVec(prometheus.CounterOpts{Name: "hookline_redis_fallback_total", Help: "Operations that fell back to local state because Redis failed."}, []string{"component"})).(*prometheus.CounterVec)
	m.HTTPRequests = f(prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "hookline_http_request_duration_seconds",
		Help: "API request duration by route and status class.", Buckets: prometheus.DefBuckets}, []string{"route", "code"})).(*prometheus.HistogramVec)
	return m
}

// SetBreakerOpen tracks open breakers with bounded cardinality.
func (m *Metrics) SetBreakerOpen(endpoint string, open bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !open {
		delete(m.openBreaker, endpoint)
		m.BreakerState.DeleteLabelValues(endpoint)
		return
	}
	if _, ok := m.openBreaker[endpoint]; !ok && len(m.openBreaker) >= MaxBreakerSeries {
		return
	}
	m.openBreaker[endpoint] = struct{}{}
	m.BreakerState.WithLabelValues(endpoint).Set(1)
}

// RegisterPool exports pgx pool statistics.
func (m *Metrics) RegisterPool(pool *pgxpool.Pool) {
	m.Registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "hookline_pgx_pool_acquired_conns", Help: "Connections in use."},
		func() float64 { return float64(pool.Stat().AcquiredConns()) }))
	m.Registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "hookline_pgx_pool_idle_conns", Help: "Idle connections."},
		func() float64 { return float64(pool.Stat().IdleConns()) }))
	m.Registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "hookline_pgx_pool_max_conns", Help: "Pool size."},
		func() float64 { return float64(pool.Stat().MaxConns()) }))
	m.Registry.MustRegister(prometheus.NewCounterFunc(prometheus.CounterOpts{Name: "hookline_pgx_pool_acquire_wait_seconds_total", Help: "Time spent waiting for a connection."},
		func() float64 { return pool.Stat().AcquireDuration().Seconds() }))
}

// ServeMetrics serves /metrics on its own listener (internal network only).
func (m *Metrics) ServeMetrics(addr string, logger *slog.Logger) *http.Server {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(m.Registry, promhttp.HandlerOpts{}))
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("metrics server", "err", err)
		}
	}()
	return srv
}
