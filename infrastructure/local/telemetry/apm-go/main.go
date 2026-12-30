// Command apm-go is the Go service of the local APM demo. It emits synthetic
// telemetry only and reads the OTLP endpoint and headers from the environment.
//
// "apm-go forward LISTEN TARGET" copies TCP connections instead, so the console
// on the host can reach the query API, which listens on loopback only.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

const (
	listenAddr = "127.0.0.1:8182"
	// The literal is synthetic; Heimdall stores it as "?".
	statement = "SELECT id FROM orders WHERE customer = 'synthetic-customer' AND total > 100"
	queryTime = 200 * time.Millisecond
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	if len(os.Args) == 4 && os.Args[1] == "forward" {
		err = forward(ctx, os.Args[2], os.Args[3])
	} else {
		err = serve(ctx)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func serve(ctx context.Context) error {
	// Default OpenTelemetry Go propagation is a no-op, so inbound W3C context
	// would be ignored and the Java-to-Go hop would start a new trace.
	otel.SetTextMapPropagator(propagation.TraceContext{})
	spans, err := otlptracehttp.New(ctx)
	if err != nil {
		return err
	}
	points, err := otlpmetrichttp.New(ctx)
	if err != nil {
		return err
	}
	tracers := sdktrace.NewTracerProvider(sdktrace.WithBatcher(spans))
	meters := sdkmetric.NewMeterProvider(sdkmetric.WithReader(sdkmetric.NewPeriodicReader(points)))
	defer func() {
		flush, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := errors.Join(tracers.Shutdown(flush), meters.Shutdown(flush)); err != nil {
			log.Print(err)
		}
	}()
	if err := runtime.Start(runtime.WithMeterProvider(meters)); err != nil {
		return err
	}
	emitLog(context.Background(), "go uncorrelated")

	server := &http.Server{
		Addr: listenAddr, Handler: newHandler(tracers, meters),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		drain, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(drain)
	}()
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func newHandler(tracers trace.TracerProvider, meters metric.MeterProvider) http.Handler {
	tracer := tracers.Tracer("apm-go")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ok", func(w http.ResponseWriter, r *http.Request) {
		emitLog(r.Context(), "go ok served")
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("GET /pay", func(w http.ResponseWriter, r *http.Request) {
		slowQuery(r.Context(), tracer)
		fmt.Fprintln(w, "paid")
	})
	mux.HandleFunc("GET /fail", func(w http.ResponseWriter, r *http.Request) {
		span := trace.SpanFromContext(r.Context())
		span.RecordError(errors.New("synthetic card 4111111111111111 declined"), trace.WithStackTrace(true))
		span.SetStatus(codes.Error, "declined")
		http.Error(w, "declined", http.StatusInternalServerError)
	})
	return otelhttp.NewHandler(mux, "apm-go", otelhttp.WithTracerProvider(tracers), otelhttp.WithMeterProvider(meters))
}

// slowQuery records a database call. No database is involved.
func slowQuery(ctx context.Context, tracer trace.Tracer) {
	_, span := tracer.Start(ctx, "SELECT orders", trace.WithSpanKind(trace.SpanKindClient), trace.WithAttributes(
		attribute.String("db.system.name", "postgresql"),
		attribute.String("db.query.text", statement),
	))
	defer span.End()
	select {
	case <-time.After(queryTime):
	case <-ctx.Done():
	}
}

func emitLog(ctx context.Context, body string) {
	endpoint := strings.TrimRight(os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"), "/")
	if endpoint == "" {
		endpoint = "http://127.0.0.1:4318"
	}
	token := ""
	for _, part := range strings.Split(os.Getenv("OTEL_EXPORTER_OTLP_HEADERS"), ",") {
		key, value, ok := strings.Cut(part, "=")
		if ok && strings.EqualFold(strings.TrimSpace(key), "Authorization") {
			token = strings.ReplaceAll(strings.TrimSpace(value), "%20", " ")
		}
	}
	if token == "" {
		return
	}
	span := trace.SpanFromContext(ctx).SpanContext()
	ids := ""
	if span.HasTraceID() {
		ids = `,"traceId":"` + span.TraceID().String() + `","spanId":"` + span.SpanID().String() + `"`
	}
	payload := `{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"apm-go"}},{"key":"service.namespace","value":{"stringValue":"demo"}},{"key":"deployment.environment.name","value":{"stringValue":"local"}}]},"scopeLogs":[{"logRecords":[{"timeUnixNano":"` +
		strconv.FormatInt(time.Now().UnixNano(), 10) + `","severityText":"INFO","severityNumber":9,"body":{"stringValue":"` + body + `"}` + ids + `}]}]}]}`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/v1/logs", strings.NewReader(payload))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", token)
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	_ = resp.Body.Close()
}

func forward(ctx context.Context, listen, target string) error {
	listener, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	go func() {
		<-ctx.Done()
		_ = listener.Close()
	}()
	for {
		client, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		go pipe(client, target)
	}
}

func pipe(client net.Conn, target string) {
	defer client.Close()
	server, err := net.DialTimeout("tcp", target, 5*time.Second)
	if err != nil {
		log.Print(err)
		return
	}
	defer server.Close()
	done := make(chan struct{}, 2)
	copyTo := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, src)
		done <- struct{}{}
	}
	go copyTo(server, client)
	go copyTo(client, server)
	<-done
}
