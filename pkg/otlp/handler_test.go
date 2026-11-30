package otlp_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/store"
	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/otlp"
)

func newHandler(t *testing.T, ep otlp.Endpoint, st store.CollectorStore) http.Handler {
	t.Helper()
	if ep.Name == "" {
		ep.Name = "test"
	}
	if ep.Signals == nil {
		ep.Signals = []store.Signal{store.SignalLogs, store.SignalMetrics, store.SignalTraces}
	}
	return otlp.NewHandler(ep, st, nil)
}

func post(h http.Handler, path string, body io.Reader, header map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, path, body)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// assertStatusBody checks the OTLP/HTTP error format: a JSON-encoded
// google.rpc.Status with a message, sent as application/json.
func assertStatusBody(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("error Content-Type = %q, want application/json", ct)
	}
	var st struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || st.Message == "" {
		t.Errorf("error body %q is not a JSON Status with a message", rec.Body)
	}
}

func gzipped(t *testing.T, b []byte) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf
}

func TestHandler_Success(t *testing.T) {
	for _, tt := range []struct {
		path, body string
		signal     store.Signal
	}{
		{"/v1/logs", validLogs, store.SignalLogs},
		{"/v1/metrics", validMetrics, store.SignalMetrics},
		{"/v1/traces", validTraces, store.SignalTraces},
	} {
		t.Run(string(tt.signal), func(t *testing.T) {
			st := &fakeStore{}
			rec := post(newHandler(t, otlp.Endpoint{}, st), tt.path, strings.NewReader(tt.body),
				map[string]string{"Content-Type": "application/json; charset=utf-8"})
			if rec.Code != http.StatusOK || rec.Body.String() != "{}" {
				t.Fatalf("got %d %q, want 200 {}", rec.Code, rec.Body)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q", ct)
			}
			calls, records := st.snapshot()
			if calls != 1 || len(records) != 1 || records[0].Signal != tt.signal {
				t.Errorf("store calls=%d records=%v", calls, records)
			}
		})
	}
}

// A batched logs push is stored with one AddTelemetry call holding every record.
func TestHandler_BatchedLogsSingleStoreCall(t *testing.T) {
	body, err := os.ReadFile("testdata/logs.json")
	if err != nil {
		t.Fatal(err)
	}
	st := &fakeStore{}
	rec := post(newHandler(t, otlp.Endpoint{}, st), "/v1/logs", bytes.NewReader(body),
		map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d %q, want 200", rec.Code, rec.Body)
	}
	if calls, records := st.snapshot(); calls != 1 || len(records) != 4 {
		t.Errorf("store calls=%d records=%d, want 1 call with 4 records", calls, len(records))
	}
}

// A nested metrics push across resources and scopes is stored with one
// AddTelemetry call that holds one record per data point.
func TestHandler_NestedMetricsSingleStoreCall(t *testing.T) {
	body := `{"resourceMetrics":[
 {"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"a"}},{"key":"only.a","value":{"stringValue":"x"}}]},
  "scopeMetrics":[
   {"scope":{"name":"s1"},"metrics":[{"name":"cpu","gauge":{"dataPoints":[
    {"attributes":[{"key":"cpu.state","value":{"stringValue":"user"}}],"asDouble":0.4},
    {"attributes":[{"key":"cpu.state","value":{"stringValue":"idle"}}],"asDouble":0.6}]}}]},
   {"scope":{"name":"s2"},"metrics":[{"name":"mem","gauge":{"dataPoints":[{"asInt":"1024"}]}}]}]},
 {"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"b"}}]},
  "scopeMetrics":[{"scope":{"name":"s3"},"metrics":[{"name":"cpu","gauge":{"dataPoints":[
    {"attributes":[{"key":"cpu.state","value":{"stringValue":"user"}}],"asDouble":0.1}]}}]}]}
]}`
	st := &fakeStore{}
	rec := post(newHandler(t, otlp.Endpoint{}, st), "/v1/metrics", strings.NewReader(body), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d %q, want 200", rec.Code, rec.Body)
	}
	calls, records := st.snapshot()
	if calls != 1 || len(records) != 4 {
		t.Fatalf("store calls=%d records=%d, want 1 call with 4 records", calls, len(records))
	}
	want := []struct{ service, state string }{{"a", "user"}, {"a", "idle"}, {"a", ""}, {"b", "user"}}
	for i, w := range want {
		a := records[i].Attributes
		if records[i].Signal != store.SignalMetrics || a["service.name"] != w.service || a["cpu.state"] != w.state {
			t.Errorf("records[%d] = %q %v, want service %q and cpu.state %q", i, records[i].Signal, a, w.service, w.state)
		}
	}
	if _, ok := records[3].Attributes["only.a"]; ok {
		t.Error("resource attribute leaked into a record of another resource")
	}
}

func TestHandler_MissingContentTypeIsJSON(t *testing.T) {
	st := &fakeStore{}
	rec := post(newHandler(t, otlp.Endpoint{}, st), "/v1/logs", strings.NewReader(validLogs), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d, want 200", rec.Code)
	}
}

func TestHandler_Rejections(t *testing.T) {
	big := `{"resourceLogs":[],"pad":"` + strings.Repeat("x", 100) + `"}`
	bomb := gzipped(t, []byte(`{"pad":"`+strings.Repeat("x", 10_000)+`"}`))
	tests := []struct {
		name   string
		body   io.Reader
		header map[string]string
		status int
	}{
		{"protobuf", strings.NewReader(validLogs), map[string]string{"Content-Type": "application/x-protobuf"}, http.StatusUnsupportedMediaType},
		{"text", strings.NewReader(validLogs), map[string]string{"Content-Type": "text/plain"}, http.StatusUnsupportedMediaType},
		{"malformed content type", strings.NewReader(validLogs), map[string]string{"Content-Type": "application/json; ="}, http.StatusUnsupportedMediaType},
		{"brotli", strings.NewReader(validLogs), map[string]string{"Content-Encoding": "br"}, http.StatusUnsupportedMediaType},
		{"empty", strings.NewReader(""), nil, http.StatusBadRequest},
		{"empty gzip", strings.NewReader(""), map[string]string{"Content-Encoding": "gzip"}, http.StatusBadRequest},
		{"invalid json", strings.NewReader("{not json"), nil, http.StatusBadRequest},
		{"oversized raw", strings.NewReader(big), nil, http.StatusRequestEntityTooLarge},
		{"oversized after gunzip", gzipped(t, []byte(big+strings.Repeat(" ", 5000))), map[string]string{"Content-Encoding": "gzip"}, http.StatusRequestEntityTooLarge},
		{"gzip bomb", bomb, map[string]string{"Content-Encoding": "gzip"}, http.StatusRequestEntityTooLarge},
		{"corrupt gzip", strings.NewReader("not gzip at all"), map[string]string{"Content-Encoding": "gzip"}, http.StatusBadRequest},
		{"truncated gzip", bytes.NewReader(gzipped(t, []byte(validLogs)).Bytes()[:20]), map[string]string{"Content-Encoding": "gzip"}, http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := &fakeStore{}
			// Limit 100 bytes: the bomb is far smaller compressed but expands past it.
			rec := post(newHandler(t, otlp.Endpoint{MaxBodyBytes: 100}, st), "/v1/logs", tt.body, tt.header)
			if rec.Code != tt.status {
				t.Fatalf("got %d (%q), want %d", rec.Code, rec.Body, tt.status)
			}
			assertStatusBody(t, rec)
			if calls, _ := st.snapshot(); calls != 0 {
				t.Errorf("store called %d times on a rejected request", calls)
			}
		})
	}
}

func TestHandler_BodyAtLimitAccepted(t *testing.T) {
	st := &fakeStore{}
	h := newHandler(t, otlp.Endpoint{MaxBodyBytes: int64(len(validLogs))}, st)
	if rec := post(h, "/v1/logs", strings.NewReader(validLogs), nil); rec.Code != http.StatusOK {
		t.Fatalf("body at limit: got %d", rec.Code)
	}
	h = newHandler(t, otlp.Endpoint{MaxBodyBytes: int64(len(validLogs)) - 1}, st)
	if rec := post(h, "/v1/logs", strings.NewReader(validLogs), nil); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("body one byte over limit: got %d", rec.Code)
	}
}

func TestHandler_Gzip(t *testing.T) {
	st := &fakeStore{}
	rec := post(newHandler(t, otlp.Endpoint{}, st), "/v1/logs", gzipped(t, []byte(validLogs)),
		map[string]string{"Content-Encoding": "GZIP"})
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d", rec.Code)
	}
	if _, records := st.snapshot(); len(records) != 1 || !strings.Contains(string(records[0].Payload), `"body":{"stringValue":"hello"}`) {
		t.Errorf("records = %v", records)
	}
}

func TestHandler_ProcessorMetadata(t *testing.T) {
	var got otlp.Request
	before := time.Now()
	ep := otlp.Endpoint{
		Name:     "lb",
		BasePath: "/ingest/lb",
		LogsProcessor: func(_ context.Context, req otlp.Request, records []store.NewTelemetryRecord, _ []otlp.OTLPLogRecord) ([]store.NewTelemetryRecord, error) {
			got = req
			req.Header.Set("X-Source", "changed")
			req.URL.Path = "/changed"
			for i := range records {
				records[i].Attributes["source"] = "lb"
			}
			return records, nil
		},
	}
	st := &fakeStore{}
	h := newHandler(t, ep, st)
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "http://sat.example.com/ingest/lb/logs?tenant=t1", strings.NewReader(validLogs))
	req.Header.Set("X-Source", "lb1")
	req.RemoteAddr = "192.0.2.10:5555"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d", rec.Code)
	}

	if got.Endpoint != "lb" || got.Signal != store.SignalLogs {
		t.Errorf("endpoint/signal = %q/%q", got.Endpoint, got.Signal)
	}
	if got.URL.Query().Get("tenant") != "t1" {
		t.Errorf("URL = %v", got.URL)
	}
	if got.RemoteAddr != "192.0.2.10:5555" || got.Host != "sat.example.com" {
		t.Errorf("remote/host = %q/%q", got.RemoteAddr, got.Host)
	}
	if got.ReceivedAt.Before(before) || got.ReceivedAt.After(time.Now()) {
		t.Errorf("ReceivedAt = %v", got.ReceivedAt)
	}
	// The processor changed its copy; the request must be untouched.
	if req.Header.Get("X-Source") != "lb1" || req.URL.Path != "/ingest/lb/logs" {
		t.Errorf("processor changes leaked into the request: %q %q", req.Header.Get("X-Source"), req.URL.Path)
	}
	if _, records := st.snapshot(); records[0].Attributes["source"] != "lb" {
		t.Errorf("enrichment not stored: %v", records[0].Attributes)
	}
}

func TestHandler_ProcessorDropsAll(t *testing.T) {
	st := &fakeStore{}
	ep := otlp.Endpoint{LogsProcessor: func(context.Context, otlp.Request, []store.NewTelemetryRecord, []otlp.OTLPLogRecord) ([]store.NewTelemetryRecord, error) {
		return nil, nil
	}}
	rec := post(newHandler(t, ep, st), "/v1/logs", strings.NewReader(validLogs), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d", rec.Code)
	}
	if calls, _ := st.snapshot(); calls != 0 {
		t.Errorf("store called %d times", calls)
	}
}

func TestHandler_ProcessorNilAttributesNormalized(t *testing.T) {
	st := &fakeStore{}
	ep := otlp.Endpoint{LogsProcessor: func(context.Context, otlp.Request, []store.NewTelemetryRecord, []otlp.OTLPLogRecord) ([]store.NewTelemetryRecord, error) {
		return []store.NewTelemetryRecord{{Signal: store.SignalLogs}}, nil
	}}
	post(newHandler(t, ep, st), "/v1/logs", strings.NewReader(validLogs), nil)
	if _, records := st.snapshot(); len(records) != 1 || records[0].Attributes == nil {
		t.Errorf("want non-nil attributes, got %v", records)
	}
}

func TestHandler_EmptyLogsRequestStoresNothing(t *testing.T) {
	st := &fakeStore{}
	rec := post(newHandler(t, otlp.Endpoint{}, st), "/v1/logs", strings.NewReader(`{"resourceLogs":[]}`), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d", rec.Code)
	}
	if calls, _ := st.snapshot(); calls != 0 {
		t.Errorf("store called %d times", calls)
	}
}

func TestHandler_InternalErrorsHidden(t *testing.T) {
	const dbHost = "db.example.com:9030"
	tests := []struct {
		name   string
		ep     otlp.Endpoint
		st     *fakeStore
		status int
	}{
		{"processor", otlp.Endpoint{LogsProcessor: func(context.Context, otlp.Request, []store.NewTelemetryRecord, []otlp.OTLPLogRecord) ([]store.NewTelemetryRecord, error) {
			return nil, errors.New("dial " + dbHost)
		}}, &fakeStore{}, http.StatusInternalServerError},
		{"store", otlp.Endpoint{}, &fakeStore{err: errors.New("dial " + dbHost)}, http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := post(newHandler(t, tt.ep, tt.st), "/v1/logs", strings.NewReader(validLogs), nil)
			if rec.Code != tt.status {
				t.Fatalf("got %d, want %d", rec.Code, tt.status)
			}
			assertStatusBody(t, rec)
			if strings.Contains(rec.Body.String(), dbHost) {
				t.Errorf("response leaks internal error: %q", rec.Body)
			}
			if tt.name == "processor" {
				if calls, _ := tt.st.snapshot(); calls != 0 {
					t.Errorf("store called after processor error")
				}
			}
		})
	}
}

func TestHandler_Routing(t *testing.T) {
	h := newHandler(t, otlp.Endpoint{Signals: []store.Signal{store.SignalLogs}}, &fakeStore{})

	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/v1/logs", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "POST" {
		t.Errorf("GET: got %d Allow=%q, want 405 Allow=POST", rec.Code, rec.Header().Get("Allow"))
	}
	assertStatusBody(t, rec)

	rec = post(h, "/v1/traces", strings.NewReader(validTraces), nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("unconfigured signal: got %d, want 404", rec.Code)
	}
	assertStatusBody(t, rec)
}

// The decompressed limit must stop reading early, not buffer the whole bomb
// and reject it afterwards.
func TestHandler_GzipBombBoundedMemory(t *testing.T) {
	bomb := gzipped(t, make([]byte, 16<<20)) // 16 MiB of zeros, about 16 KiB compressed
	h := newHandler(t, otlp.Endpoint{MaxBodyBytes: 1 << 20}, &fakeStore{})

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	rec := post(h, "/v1/logs", bomb, map[string]string{"Content-Encoding": "gzip"})
	runtime.ReadMemStats(&after)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("got %d, want 413", rec.Code)
	}
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 8<<20 {
		t.Errorf("handler allocated %d MiB for a 1 MiB limit", allocated>>20)
	}
}

func TestHandler_MalformedValueRejectsBatch(t *testing.T) {
	st := &fakeStore{}
	called := false
	ep := otlp.Endpoint{LogsProcessor: func(_ context.Context, _ otlp.Request, r []store.NewTelemetryRecord, _ []otlp.OTLPLogRecord) ([]store.NewTelemetryRecord, error) {
		called = true
		return r, nil
	}}
	body := `{"resourceLogs":[{"scopeLogs":[{"logRecords":[{"timeUnixNano":"1"},{"timeUnixNano":"abc"}]}]}]}`
	rec := post(newHandler(t, ep, st), "/v1/logs", strings.NewReader(body), nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("got %d, want 400", rec.Code)
	}
	assertStatusBody(t, rec)
	if calls, _ := st.snapshot(); calls != 0 || called {
		t.Errorf("store calls=%d processor called=%v on a rejected batch", calls, called)
	}
}

// The processor runs once per request with index-aligned records and typed entries.
func TestHandler_LogsProcessorContract(t *testing.T) {
	calls := 0
	ep := otlp.Endpoint{LogsProcessor: func(_ context.Context, _ otlp.Request, records []store.NewTelemetryRecord, typed []otlp.OTLPLogRecord) ([]store.NewTelemetryRecord, error) {
		calls++
		if len(records) != 3 || len(typed) != 3 {
			t.Errorf("got %d records and %d typed, want 3 and 3", len(records), len(typed))
			return records, nil
		}
		if typed[0].Body.String == nil || *typed[0].Body.String != "a" {
			t.Errorf("typed[0].Body = %#v, want string a", typed[0].Body)
		}
		if typed[1].Body.Int == nil || *typed[1].Body.Int != 42 {
			t.Errorf("typed[1].Body = %#v, want int 42", typed[1].Body)
		}
		if typed[2].Body.String != nil || typed[2].Body.Int != nil {
			t.Errorf("typed[2].Body = %#v, want empty", typed[2].Body)
		}
		if len(records[1].Attributes) != 0 {
			t.Errorf("records[1] attributes = %v, want none from the body", records[1].Attributes)
		}
		for i := range records {
			records[i].Attributes["source.type"] = "device"
			records[i].Signal = store.SignalMetrics // the library overwrites it
		}
		return append(records, store.NewTelemetryRecord{}), nil
	}}
	st := &fakeStore{}
	body := `{"resourceLogs":[{"scopeLogs":[{"logRecords":[{"body":{"stringValue":"a"}},{"body":{"intValue":"42"}},{}]}]}]}`
	rec := post(newHandler(t, ep, st), "/v1/logs", strings.NewReader(body), nil)
	if rec.Code != http.StatusOK || calls != 1 {
		t.Fatalf("got %d with %d processor calls, want 200 and 1", rec.Code, calls)
	}
	_, records := st.snapshot()
	if len(records) != 4 {
		t.Fatalf("stored %d records, want 4", len(records))
	}
	for i, r := range records {
		if r.Signal != store.SignalLogs || r.Attributes == nil {
			t.Errorf("records[%d] = %q %v, want logs and non-nil attributes", i, r.Signal, r.Attributes)
		}
		if i < 3 && r.Attributes["source.type"] != "device" {
			t.Errorf("records[%d] lost the processor attribute", i)
		}
	}
}

func TestHandler_MetricsAndTracesProcessors(t *testing.T) {
	var metric otlp.OTLPMetricDataPoint
	var span otlp.OTLPSpan
	ep := otlp.Endpoint{
		MetricsProcessor: func(_ context.Context, _ otlp.Request, r []store.NewTelemetryRecord, typed []otlp.OTLPMetricDataPoint) ([]store.NewTelemetryRecord, error) {
			metric = typed[0]
			return r, nil
		},
		TracesProcessor: func(_ context.Context, _ otlp.Request, r []store.NewTelemetryRecord, typed []otlp.OTLPSpan) ([]store.NewTelemetryRecord, error) {
			span = typed[0]
			return r, nil
		},
	}
	h := newHandler(t, ep, &fakeStore{})
	metrics := `{"resourceMetrics":[{"scopeMetrics":[{"metrics":[{"name":"system.cpu.utilization","gauge":{"dataPoints":[{"asDouble":0.43}]}}]}]}]}`
	traces := `{"resourceSpans":[{"scopeSpans":[{"spans":[{"name":"POST /api/checkout","kind":2,"status":{"code":1}}]}]}]}`
	if rec := post(h, "/v1/metrics", strings.NewReader(metrics), nil); rec.Code != http.StatusOK {
		t.Fatalf("metrics: got %d", rec.Code)
	}
	if rec := post(h, "/v1/traces", strings.NewReader(traces), nil); rec.Code != http.StatusOK {
		t.Fatalf("traces: got %d", rec.Code)
	}
	if metric.MetricName != "system.cpu.utilization" || metric.MetricKind != otlp.OTLPMetricKindGauge || metric.AsDouble == nil || *metric.AsDouble != 0.43 {
		t.Errorf("metric = %#v", metric)
	}
	if span.Name != "POST /api/checkout" || span.Kind != otlp.OTLPSpanKindServer || span.StatusCode != otlp.OTLPStatusCodeOK {
		t.Errorf("span = %#v", span)
	}
}
