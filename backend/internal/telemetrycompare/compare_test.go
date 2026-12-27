package telemetrycompare

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	clickhouseURL   = "http://127.0.0.1:18123"
	collectorOTLP   = "http://telemetry-collector-compare:4318"
	tempoTraces     = "http://telemetry-tempo:4318/v1/traces"
	tempoQuery      = "http://127.0.0.1:13200/api/traces/"
	promMetrics     = "http://telemetry-prometheus:9090/api/v1/otlp/v1/metrics"
	promQuery       = "http://telemetry-prometheus:9090/api/v1/query"
	lokiLogs        = "http://telemetry-loki:3100/otlp/v1/logs"
	lokiQuery       = "http://telemetry-loki:3100/loki/api/v1/query_range"
	compareNetwork  = "heimdall-local"
	compareCurlName = "heimdall-telemetry-compare-curl"
	compareCurlImg  = "curlimages/curl:8.11.1"
)

func TestBuildIsDeterministicAndIsolatesOwners(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	a := Build(now, 3)
	b := Build(now, 3)
	if len(a.Samples) != 18 || len(b.Samples) != 18 {
		t.Fatalf("samples=%d/%d", len(a.Samples), len(b.Samples))
	}
	if a.Samples[0] != b.Samples[0] || a.Samples[len(a.Samples)-1] != b.Samples[len(b.Samples)-1] {
		t.Fatal("workload must be deterministic")
	}
	seen := map[string]int{}
	for _, sample := range a.Samples {
		seen[sample.OwnerID]++
		if sample.ServiceName != "checkout" {
			t.Fatalf("service=%s", sample.ServiceName)
		}
	}
	if seen["owner-a"] != 9 || seen["owner-b"] != 9 {
		t.Fatalf("owners=%v", seen)
	}
}

func TestCompareCandidatesWhenEnabled(t *testing.T) {
	if os.Getenv("HEIMDALL_RUN_TELEMETRY_COMPARE") != "1" {
		t.Skip("set HEIMDALL_RUN_TELEMETRY_COMPARE=1 with the telemetry Compose profile")
	}
	now := time.Now().UTC()
	workload := Build(now, 40)
	startCompareCurl(t)
	assertComparisonIngestUnpublished(t)
	waitReady(t)
	ch := measureClickHouse(t, workload)
	prom := measurePromStack(t, workload)
	t.Logf("RESULT clickhouse ingest_us=%d ingest_rps=%.1f query_us=%d disk_bytes=%d cpu=%s mem=%s retention=%s",
		ch.ingestUS, ch.ingestRPS, ch.queryUS, ch.diskBytes, ch.cpu, ch.mem, ch.retention)
	t.Logf("RESULT prometheus-tempo-loki ingest_us=%d ingest_rps=%.1f query_us=%d disk_bytes=%d cpu=%s mem=%s retention=%s",
		prom.ingestUS, prom.ingestRPS, prom.queryUS, prom.diskBytes, prom.cpu, prom.mem, prom.retention)
	if ch.ingestUS <= 0 || prom.ingestUS <= 0 || ch.queryUS <= 0 || prom.queryUS <= 0 {
		t.Fatalf("incomplete measurements clickhouse=%+v prom=%+v", ch, prom)
	}
	if ch.diskBytes <= 0 || prom.diskBytes <= 0 {
		t.Fatalf("disk measurement missing clickhouse=%d prom=%d", ch.diskBytes, prom.diskBytes)
	}
}

type measurement struct {
	ingestUS  int64
	ingestRPS float64
	queryUS   int64
	diskBytes int64
	cpu       string
	mem       string
	retention string
}

func waitReady(t *testing.T) {
	t.Helper()
	client := &http.Client{Timeout: 3 * time.Second}
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		if ping(client, clickhouseURL+"/ping") &&
			ping(client, "http://127.0.0.1:13200/ready") &&
			composeOK(t, "http://telemetry-loki:3100/ready") &&
			composeOK(t, "http://telemetry-prometheus:9090/-/ready") &&
			composeOK(t, collectorOTLP+"/v1/traces") {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatal("telemetry comparison stack did not become ready")
}

func ping(client *http.Client, url string) bool {
	resp, err := client.Get(url)
	if err != nil {
		return false
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return resp.StatusCode < 500
}

func measureClickHouse(t *testing.T, workload Workload) measurement {
	t.Helper()
	client := &http.Client{Timeout: 10 * time.Second}
	start := time.Now()
	ingestOTLP(t, workload)
	ingest := time.Since(start)
	wantSpans := int64(countSignal(workload, "span"))
	waitUntil(t, 45*time.Second, func() bool {
		return chCountOptional(client, "SELECT count() FROM heimdall.otel_traces") >= wantSpans
	})
	qStart := time.Now()
	got := chCount(t, client, "SELECT count() FROM heimdall.otel_traces WHERE ResourceAttributes['heimdall.owner_id']='owner-a'")
	query := time.Since(qStart)
	if got <= 0 {
		t.Fatal("clickhouse query returned no owner-a traces")
	}
	cpu, mem := stackStats(t, "heimdall-telemetry-clickhouse", "heimdall-telemetry-collector-compare")
	retention := observeClickHouseRetention(t, client)
	return measurement{
		ingestUS: ingest.Microseconds(), ingestRPS: recordsPerSecond(workload, ingest),
		queryUS: query.Microseconds(), diskBytes: volumeBytes(t, "heimdall_telemetry-clickhouse-data"),
		cpu: cpu, mem: mem, retention: retention,
	}
}

func measurePromStack(t *testing.T, workload Workload) measurement {
	t.Helper()
	client := &http.Client{Timeout: 10 * time.Second}
	start := time.Now()
	for _, sample := range workload.Samples {
		switch sample.Signal {
		case "span":
			composePostJSON(t, tempoTraces, otlpTrace(sample))
		case "metric":
			composePostJSON(t, promMetrics, otlpMetric(sample))
		case "log":
			composePostJSON(t, lokiLogs, otlpLog(sample))
		}
	}
	ingest := time.Since(start)
	traceID := firstTrace(workload, "owner-a")
	waitUntil(t, 30*time.Second, func() bool {
		tempoOK := tempoHasTrace(client, traceID)
		promOK := promHasMetric(client)
		lokiOK := lokiHasLogs(client, workload)
		if !tempoOK || !promOK || !lokiOK {
			t.Logf("waiting prom-stack query tempo=%t prometheus=%t loki=%t", tempoOK, promOK, lokiOK)
		}
		return tempoOK && promOK && lokiOK
	})
	qStart := time.Now()
	if !tempoHasTrace(client, traceID) {
		t.Fatal("tempo query missed owner-a trace")
	}
	if !promHasMetric(client) {
		t.Fatal("prometheus query missed metrics")
	}
	if !lokiHasLogs(client, workload) {
		t.Fatal("loki query missed logs")
	}
	query := time.Since(qStart)
	cpu, mem := stackStats(t, "heimdall-telemetry-prometheus", "heimdall-telemetry-tempo", "heimdall-telemetry-loki")
	retention := observePromRetention(t, client)
	disk := volumeBytes(t, "heimdall_telemetry-prometheus-data") + volumeBytes(t, "heimdall_telemetry-tempo-data") + volumeBytes(t, "heimdall_telemetry-loki-data")
	return measurement{
		ingestUS: ingest.Microseconds(), ingestRPS: recordsPerSecond(workload, ingest),
		queryUS: query.Microseconds(), diskBytes: disk, cpu: cpu, mem: mem, retention: retention,
	}
}

func ingestOTLP(t *testing.T, workload Workload) {
	t.Helper()
	for _, sample := range workload.Samples {
		switch sample.Signal {
		case "span":
			composePostJSON(t, collectorOTLP+"/v1/traces", otlpTrace(sample))
		case "metric":
			composePostJSON(t, collectorOTLP+"/v1/metrics", otlpMetric(sample))
		case "log":
			composePostJSON(t, collectorOTLP+"/v1/logs", otlpLog(sample))
		}
	}
}

func startCompareCurl(t *testing.T) {
	t.Helper()
	_ = exec.Command("docker", "rm", "-f", compareCurlName).Run()
	cmd := exec.Command("docker", "run", "-d", "--name", compareCurlName, "--network", compareNetwork, compareCurlImg, "sleep", "600")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("start compare curl: %v %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", compareCurlName).Run() })
}

func assertComparisonIngestUnpublished(t *testing.T) {
	t.Helper()
	client := &http.Client{Timeout: 2 * time.Second}
	for _, url := range []string{
		"http://127.0.0.1:4318/v1/traces",
		"http://127.0.0.1:14318/v1/traces",
		"http://127.0.0.1:19092/api/v1/otlp/v1/metrics",
		"http://127.0.0.1:13100/otlp/v1/logs",
	} {
		resp, err := client.Post(url, "application/json", bytes.NewReader([]byte(`{}`)))
		if err == nil {
			resp.Body.Close()
			t.Fatalf("unauthenticated comparison ingest is still published at %s status=%d", url, resp.StatusCode)
		}
	}
}

func composeOK(t *testing.T, url string) bool {
	t.Helper()
	cmd := exec.Command("docker", "exec", compareCurlName, "curl", "-g", "-sS", "-o", "/dev/null", "-w", "%{http_code}", url)
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	code, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return code > 0 && code < 500
}

func composePostJSON(t *testing.T, url string, payload any) {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("docker", "exec", "-i", compareCurlName, "curl", "-g", "-sS", "-o", "/tmp/heimdall-compare-body", "-w", "%{http_code}", "-X", "POST", "-H", "Content-Type: application/json", "--data-binary", "@-", url)
	cmd.Stdin = bytes.NewReader(raw)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("compose POST %s: %v %s", url, err, out)
	}
	code, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	if code >= 300 {
		body, _ := exec.Command("docker", "exec", compareCurlName, "cat", "/tmp/heimdall-compare-body").Output()
		t.Fatalf("compose POST %s status=%d body=%s", url, code, body)
	}
}

func composeGet(t *testing.T, url string) string {
	t.Helper()
	out, err := exec.Command("docker", "exec", compareCurlName, "curl", "-g", "-sS", url).Output()
	if err != nil {
		t.Fatalf("compose GET %s: %v", url, err)
	}
	return string(out)
}

func observeClickHouseRetention(t *testing.T, client *http.Client) string {
	t.Helper()
	mustExecCH(t, client, `CREATE TABLE IF NOT EXISTS heimdall.retention_probe (
		ts DateTime, v UInt8
	) ENGINE = MergeTree ORDER BY ts TTL ts + INTERVAL 2 SECOND`)
	mustExecCH(t, client, `TRUNCATE TABLE heimdall.retention_probe`)
	mustExecCH(t, client, `INSERT INTO heimdall.retention_probe VALUES (now() - 10, 1), (now(), 2)`)
	mustExecCH(t, client, `OPTIMIZE TABLE heimdall.retention_probe FINAL`)
	deadline := time.Now().Add(8 * time.Second)
	var remaining int64
	for time.Now().Before(deadline) {
		remaining = chCount(t, client, "SELECT count() FROM heimdall.retention_probe")
		if remaining == 1 {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	ttl := chQuery(t, client, "SHOW CREATE TABLE heimdall.otel_traces")
	hasTTL := strings.Contains(ttl, "TTL")
	return fmt.Sprintf("fixture_remaining=%d otel_traces_ttl=%t", remaining, hasTTL)
}

func observePromRetention(t *testing.T, client *http.Client) string {
	t.Helper()
	flags := composeGet(t, "http://telemetry-prometheus:9090/api/v1/status/flags")
	loki := composeGet(t, "http://telemetry-loki:3100/config")
	tempo := getBody(t, client, "http://127.0.0.1:13200/status/config")
	promRetention := "unset"
	if strings.Contains(flags, `"storage.tsdb.retention.time":"1w"`) {
		promRetention = "1w"
	} else if strings.Contains(flags, `"storage.tsdb.retention.time":"7d"`) {
		promRetention = "7d"
	}
	lokiRetention := "unset"
	if strings.Contains(loki, "retention_period: 1w") {
		lokiRetention = "1w"
	} else if strings.Contains(loki, "retention_period: 168h") {
		lokiRetention = "168h"
	}
	tempoRetention := "unset"
	if strings.Contains(tempo, "block_retention: 168h") {
		tempoRetention = "168h"
	}
	return fmt.Sprintf("prometheus=%s loki=%s tempo=%s", promRetention, lokiRetention, tempoRetention)
}

func chCount(t *testing.T, client *http.Client, query string) int64 {
	t.Helper()
	n := chCountOptional(client, query)
	if n < 0 {
		t.Fatalf("clickhouse count failed: %s", query)
	}
	return n
}

func chCountOptional(client *http.Client, query string) int64 {
	req, err := http.NewRequest(http.MethodPost, clickhouseURL+"/", strings.NewReader(query))
	if err != nil {
		return -1
	}
	req.SetBasicAuth("heimdall", "local-compare")
	resp, err := client.Do(req)
	if err != nil {
		return -1
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		return -1
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(body)), 10, 64)
	if err != nil {
		return -1
	}
	return n
}

func chQuery(t *testing.T, client *http.Client, query string) string {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, clickhouseURL+"/", strings.NewReader(query))
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth("heimdall", "local-compare")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		t.Fatalf("clickhouse query failed: %s", body)
	}
	return string(body)
}

func mustExecCH(t *testing.T, client *http.Client, query string) {
	t.Helper()
	_ = chQuery(t, client, query)
}

func getBody(t *testing.T, client *http.Client, url string) string {
	t.Helper()
	resp, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		t.Fatalf("GET %s status=%d", url, resp.StatusCode)
	}
	return string(body)
}

func tempoHasTrace(client *http.Client, traceID string) bool {
	resp, err := client.Get(tempoQuery + traceID)
	if err != nil {
		return false
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return false
	}
	raw := string(body)
	if strings.Contains(raw, traceID) {
		return true
	}
	decoded, err := hex.DecodeString(traceID)
	if err != nil {
		return false
	}
	return strings.Contains(raw, base64.StdEncoding.EncodeToString(decoded))
}

func promHasMetric(client *http.Client) bool {
	_ = client
	out, err := exec.Command("docker", "exec", compareCurlName, "curl", "-g", "-sS", promQuery+"?query=http_server_duration").Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), `"result"`) && !strings.Contains(string(out), `"result":[]`)
}

func lokiHasLogs(client *http.Client, workload Workload) bool {
	_ = client
	start := workload.Samples[0].Timestamp.Add(-time.Minute).UnixNano()
	end := time.Now().Add(time.Minute).UnixNano()
	url := fmt.Sprintf("%s?query={service_name=\"checkout\"}&start=%d&end=%d&limit=20", lokiQuery, start, end)
	out, err := exec.Command("docker", "exec", compareCurlName, "curl", "-g", "-sS", url).Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), "checkout completed")
}

func waitUntil(t *testing.T, limit time.Duration, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(400 * time.Millisecond)
	}
	t.Fatal("timed out waiting for ingested telemetry to become queryable")
}

func countSignal(workload Workload, signal string) int {
	n := 0
	for _, sample := range workload.Samples {
		if sample.Signal == signal {
			n++
		}
	}
	return n
}

func firstTrace(workload Workload, owner string) string {
	for _, sample := range workload.Samples {
		if sample.OwnerID == owner && sample.Signal == "span" {
			return sample.TraceID
		}
	}
	return ""
}

func recordsPerSecond(workload Workload, elapsed time.Duration) float64 {
	if elapsed <= 0 {
		return 0
	}
	return float64(len(workload.Samples)) / elapsed.Seconds()
}

func stackStats(t *testing.T, names ...string) (string, string) {
	t.Helper()
	args := append([]string{"stats", "--no-stream", "--format", "{{.Name}} {{.CPUPerc}} {{.MemUsage}}"}, names...)
	out, err := exec.Command("docker", args...).Output()
	if err != nil {
		t.Fatalf("docker stats: %v", err)
	}
	return strings.TrimSpace(string(out)), strings.TrimSpace(string(out))
}

func otlpTrace(sample Sample) map[string]any {
	return map[string]any{
		"resourceSpans": []any{map[string]any{
			"resource": map[string]any{"attributes": resourceAttrs(sample)},
			"scopeSpans": []any{map[string]any{"spans": []any{map[string]any{
				"traceId": sample.TraceID, "spanId": sample.SpanID, "name": sample.Name,
				"startTimeUnixNano": fmt.Sprintf("%d", sample.Timestamp.UnixNano()),
				"endTimeUnixNano":   fmt.Sprintf("%d", sample.Timestamp.Add(5*time.Millisecond).UnixNano()),
			}}}},
		}},
	}
}

func otlpMetric(sample Sample) map[string]any {
	return map[string]any{
		"resourceMetrics": []any{map[string]any{
			"resource": map[string]any{"attributes": resourceAttrs(sample)},
			"scopeMetrics": []any{map[string]any{"metrics": []any{map[string]any{
				"name": sample.Name,
				"gauge": map[string]any{"dataPoints": []any{map[string]any{
					"asDouble": 12.5, "timeUnixNano": fmt.Sprintf("%d", sample.Timestamp.UnixNano()),
				}}},
			}}}},
		}},
	}
}

func otlpLog(sample Sample) map[string]any {
	return map[string]any{
		"resourceLogs": []any{map[string]any{
			"resource": map[string]any{"attributes": resourceAttrs(sample)},
			"scopeLogs": []any{map[string]any{"logRecords": []any{map[string]any{
				"timeUnixNano": fmt.Sprintf("%d", sample.Timestamp.UnixNano()),
				"body":         map[string]any{"stringValue": sample.Name},
				"traceId":      sample.TraceID, "spanId": sample.SpanID,
			}}}},
		}},
	}
}

func resourceAttrs(sample Sample) []any {
	return []any{
		map[string]any{"key": "service.name", "value": map[string]any{"stringValue": sample.ServiceName}},
		map[string]any{"key": "heimdall.owner_id", "value": map[string]any{"stringValue": sample.OwnerID}},
	}
}

func volumeBytes(t *testing.T, name string) int64 {
	t.Helper()
	out, err := exec.Command("docker", "system", "df", "-v").Output()
	if err != nil {
		t.Fatalf("docker df: %v", err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, name) {
			fields := strings.Fields(line)
			if len(fields) > 0 {
				return parseSize(fields[len(fields)-1])
			}
		}
	}
	t.Fatalf("volume %s not found", name)
	return 0
}

func parseSize(raw string) int64 {
	raw = strings.TrimSpace(raw)
	mult := float64(1)
	switch {
	case strings.HasSuffix(raw, "GB"):
		mult = 1_000_000_000
		raw = strings.TrimSuffix(raw, "GB")
	case strings.HasSuffix(raw, "MB"):
		mult = 1_000_000
		raw = strings.TrimSuffix(raw, "MB")
	case strings.HasSuffix(raw, "kB"), strings.HasSuffix(raw, "KB"):
		mult = 1_000
		raw = strings.TrimSuffix(strings.TrimSuffix(raw, "kB"), "KB")
	case strings.HasSuffix(raw, "B"):
		raw = strings.TrimSuffix(raw, "B")
	}
	n, _ := strconv.ParseFloat(raw, 64)
	return int64(n * mult)
}
