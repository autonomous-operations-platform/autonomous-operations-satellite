package otlp

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/store"
)

// logsWith wraps one log record JSON object in a logs request.
func logsWith(record string) []byte {
	return []byte(`{"resourceLogs":[{"scopeLogs":[{"logRecords":[` + record + `]}]}]}`)
}

// logAttr wraps one attribute value JSON object in a logs request.
func logAttr(value string) []byte {
	return logsWith(`{"attributes":[{"key":"k","value":` + value + `}]}`)
}

// decodeSignal runs the decoder for sig and drops the typed entries.
func decodeSignal(sig store.Signal, body []byte) ([]store.NewTelemetryRecord, error) {
	var records []store.NewTelemetryRecord
	var err error
	switch sig {
	case store.SignalLogs:
		records, _, err = decodeLogs(body)
	case store.SignalMetrics:
		records, _, err = decodeMetrics(body)
	default:
		records, _, err = decodeTraces(body)
	}
	return records, err
}

func decodeOneLog(t *testing.T, body []byte) (store.NewTelemetryRecord, OTLPLogRecord) {
	t.Helper()
	records, typed, err := decodeLogs(body)
	if err != nil {
		t.Fatalf("decodeLogs: %v", err)
	}
	if len(records) != 1 || len(typed) != 1 {
		t.Fatalf("want 1 record, got %d records and %d typed entries", len(records), len(typed))
	}
	return records[0], typed[0]
}

func TestOTLPDouble(t *testing.T) {
	for _, tt := range []struct {
		in, out string
	}{
		{`0.5`, `0.5`},
		{`-3`, `-3`},
		{`1e300`, `1e+300`},
		{`"NaN"`, `"NaN"`},
		{`"Infinity"`, `"Infinity"`},
		{`"-Infinity"`, `"-Infinity"`},
		{`"0.5"`, `0.5`}, // the protobuf JSON mapping allows quoted numbers
		{`"-1e2"`, `-100`},
	} {
		var d OTLPDouble
		if err := json.Unmarshal([]byte(tt.in), &d); err != nil {
			t.Errorf("%s: %v", tt.in, err)
			continue
		}
		got, err := json.Marshal(d)
		if err != nil || string(got) != tt.out {
			t.Errorf("%s: marshal = %s, %v; want %s", tt.in, got, err, tt.out)
		}
	}
	for _, in := range []string{`"nan"`, `"Inf"`, `"inf"`, `"0x1p3"`, `" 1"`, `"1 "`, `"+1"`, `"01"`, `""`, `true`, `{}`, `1e400`, `"1e400"`} {
		var d OTLPDouble
		if err := json.Unmarshal([]byte(in), &d); err == nil {
			t.Errorf("%s: want error", in)
		}
	}
}

func TestDecode_Timestamps(t *testing.T) {
	for _, tt := range []struct {
		name, ts string
		want     string // "" means absent
	}{
		{"absent", ``, ""},
		{"null", `null`, ""},
		{"quoted zero", `"0"`, "0"},
		{"number", `1790755918425000000`, "1790755918425000000"},
		{"max", `"18446744073709551615"`, "18446744073709551615"},
		{"exponent", `"1e3"`, "1000"},
		{"fraction zero", `10.0`, "10"},
		{"max as exponent", `"1.8446744073709551615e19"`, "18446744073709551615"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rec := `{}`
			if tt.ts != "" {
				rec = `{"timeUnixNano":` + tt.ts + `}`
			}
			r, lr := decodeOneLog(t, logsWith(rec))
			got, ok := r.Attributes["time_unix_nano"]
			if tt.want == "" {
				if ok || lr.TimeUnixNano != nil {
					t.Errorf("want absent, got attribute %q and typed %v", got, lr.TimeUnixNano)
				}
				return
			}
			if got != tt.want || lr.TimeUnixNano == nil {
				t.Errorf("time_unix_nano = %q (typed %v), want %q", got, lr.TimeUnixNano, tt.want)
			}
		})
	}
}

// Every typed value that cannot be decoded rejects the whole request.
func TestDecode_MalformedValuesRejected(t *testing.T) {
	bodies := map[string][]byte{
		"timestamp abc":                    logsWith(`{"timeUnixNano":"abc"}`),
		"timestamp leading zeros":          logsWith(`{"timeUnixNano":"007"}`),
		"timestamp negative":               logsWith(`{"timeUnixNano":"-1"}`),
		"timestamp exponent":               logsWith(`{"timeUnixNano":"1e-3"}`),
		"timestamp fraction":               logsWith(`{"timeUnixNano":1.5}`),
		"timestamp above uint64":           logsWith(`{"timeUnixNano":"18446744073709551616"}`),
		"timestamp huge exponent":          logsWith(`{"timeUnixNano":"1e999999999"}`),
		"timestamp huge negative exponent": logsWith(`{"timeUnixNano":"1e-999999999"}`),
		"timestamp exponent overflow":      logsWith(`{"timeUnixNano":"1e99999999999999999999"}`),
		"timestamp 21 digits":              logsWith(`{"timeUnixNano":"1e20"}`),
		"timestamp empty string":           logsWith(`{"observedTimeUnixNano":""}`),
		"int abc":                          logAttr(`{"intValue":"abc"}`),
		"int fraction":                     logAttr(`{"intValue":"1.5"}`),
		"int above int64":                  logAttr(`{"intValue":"9223372036854775808"}`),
		"int in array":                     logAttr(`{"arrayValue":{"values":[{"intValue":"1.5"}]}}`),
		"int in kvlist":                    logAttr(`{"kvlistValue":{"values":[{"key":"a","value":{"intValue":"1.5"}}]}}`),
		"bytes not base64":                 logAttr(`{"bytesValue":"not base64!"}`),
		"double lowercase nan":             logAttr(`{"doubleValue":"nan"}`),
		"body int":                         logsWith(`{"body":{"intValue":"1.5"}}`),
		"resource int":                     []byte(`{"resourceLogs":[{"resource":{"attributes":[{"key":"k","value":{"intValue":"1.5"}}]}}]}`),
		"metric time":                      []byte(`{"resourceMetrics":[{"scopeMetrics":[{"metrics":[{"gauge":{"dataPoints":[{"timeUnixNano":"-1"}]}}]}]}]}`),
		"metric start time":                []byte(`{"resourceMetrics":[{"scopeMetrics":[{"metrics":[{"sum":{"dataPoints":[{"startTimeUnixNano":"1e-1"}]}}]}]}]}`),
		"metric asInt":                     []byte(`{"resourceMetrics":[{"scopeMetrics":[{"metrics":[{"gauge":{"dataPoints":[{"asInt":"1.5"}]}}]}]}]}`),
		"metric attribute":                 []byte(`{"resourceMetrics":[{"scopeMetrics":[{"metrics":[{"gauge":{"dataPoints":[{"attributes":[{"key":"k","value":{"intValue":"1.5"}}]}]}}]}]}]}`),
		"metric resource":                  []byte(`{"resourceMetrics":[{"resource":{"attributes":[{"key":"k","value":{"intValue":"1.5"}}]}}]}`),
		"span start time":                  []byte(`{"resourceSpans":[{"scopeSpans":[{"spans":[{"startTimeUnixNano":"-1"}]}]}]}`),
		"span end time":                    []byte(`{"resourceSpans":[{"scopeSpans":[{"spans":[{"endTimeUnixNano":"-1"}]}]}]}`),
		"span attribute":                   []byte(`{"resourceSpans":[{"scopeSpans":[{"spans":[{"attributes":[{"key":"k","value":{"intValue":"1.5"}}]}]}]}]}`),
		"span resource":                    []byte(`{"resourceSpans":[{"resource":{"attributes":[{"key":"k","value":{"intValue":"1.5"}}]}}]}`),
		"one bad record in batch":          logsWith(`{"timeUnixNano":"1"},{"timeUnixNano":"-1"}`),
		"observed timestamp abc":           logsWith(`{"observedTimeUnixNano":"-1"}`),
		"severity number as string":        logsWith(`{"severityNumber":"9"}`),
		"span kind as name":                []byte(`{"resourceSpans":[{"scopeSpans":[{"spans":[{"kind":"SPAN_KIND_SERVER"}]}]}]}`),
		"status code as name":              []byte(`{"resourceSpans":[{"scopeSpans":[{"spans":[{"status":{"code":"STATUS_CODE_OK"}}]}]}]}`),
		"bytes mixed alphabets":            logAttr(`{"bytesValue":"+_8="}`),
	}
	for name, body := range bodies {
		for _, sig := range []store.Signal{store.SignalLogs, store.SignalMetrics, store.SignalTraces} {
			key := map[store.Signal]string{store.SignalLogs: "resourceLogs", store.SignalMetrics: "resourceMetrics", store.SignalTraces: "resourceSpans"}[sig]
			if !strings.Contains(string(body), key) {
				continue
			}
			if records, err := decodeSignal(sig, body); err == nil {
				t.Errorf("%s: want error, got %d records", name, len(records))
			}
		}
	}
}

func TestDecode_AttributeCoercion(t *testing.T) {
	for _, tt := range []struct {
		value, want string
	}{
		{`{"stringValue":"s"}`, "s"},
		{`{"intValue":3}`, "3"},
		{`{"intValue":"200"}`, "200"},
		{`{"intValue":200}`, "200"},
		{`{"intValue":"2e2"}`, "200"},
		{`{"intValue":-1.0}`, "-1"},
		{`{"intValue":"-0"}`, "0"},
		{`{"doubleValue":"0.5"}`, "0.5"},
		{`{"doubleValue":0.5}`, "0.5"},
		{`{"doubleValue":"NaN"}`, "NaN"},
		{`{"boolValue":false}`, "false"},
	} {
		r, _ := decodeOneLog(t, logAttr(tt.value))
		if got := r.Attributes["k"]; got != tt.want {
			t.Errorf("%s: k = %q, want %q", tt.value, got, tt.want)
		}
	}
	for _, value := range []string{
		`{"arrayValue":{"values":[{"stringValue":"a"}]}}`,
		`{"kvlistValue":{"values":[{"key":"a","value":{"stringValue":"b"}}]}}`,
		`{"bytesValue":"aGk="}`,
		`{}`,
	} {
		r, _ := decodeOneLog(t, logAttr(value))
		if got, ok := r.Attributes["k"]; ok {
			t.Errorf("%s: non-scalar k = %q, want no attribute", value, got)
		}
	}
}

// The protobuf JSON mapping accepts standard or URL-safe base64, with or
// without padding.
func TestDecode_Base64Forms(t *testing.T) {
	for _, in := range []string{`+/8=`, `+/8`, `-_8=`, `-_8`} {
		_, lr := decodeOneLog(t, logAttr(`{"bytesValue":"`+in+`"}`))
		if got := lr.RecordAttributes[0].Value.Bytes; string(got) != "\xfb\xff" {
			t.Errorf("%s: bytes = %x, want fbff", in, got)
		}
	}
	_, lr := decodeOneLog(t, logAttr(`{"bytesValue":""}`))
	if b := lr.RecordAttributes[0].Value.Bytes; b == nil || len(b) != 0 {
		t.Errorf("empty bytesValue = %#v, want non-nil and empty", b)
	}
}

func TestDecode_TypedValues(t *testing.T) {
	_, lr := decodeOneLog(t, logAttr(`{"kvlistValue":{"values":[
 {"key":"arr","value":{"arrayValue":{"values":[{"intValue":"1"},{"doubleValue":"-Infinity"}]}}},
 {"key":"empty","value":{"arrayValue":{}}},
 {"key":"b","value":{"bytesValue":"aGk="}}
]}}`))
	kv := lr.RecordAttributes[0].Value.KVList
	if len(kv) != 3 {
		t.Fatalf("kvlist = %#v", kv)
	}
	arr := kv[0].Value.Array
	if len(arr) != 2 || *arr[0].Int != 1 || !math.IsInf(float64(*arr[1].Double), -1) {
		t.Errorf("array = %#v", arr)
	}
	if kv[1].Value.Array == nil || len(kv[1].Value.Array) != 0 {
		t.Errorf("empty array = %#v, want non-nil and empty", kv[1].Value.Array)
	}
	if string(kv[2].Value.Bytes) != "hi" {
		t.Errorf("bytes = %q, want hi", kv[2].Value.Bytes)
	}
}

func TestDecodeLogs_Fixture(t *testing.T) {
	body, err := os.ReadFile("testdata/logs.json")
	if err != nil {
		t.Fatal(err)
	}
	records, typed, err := decodeLogs(body)
	if err != nil {
		t.Fatalf("decodeLogs: %v", err)
	}
	if len(records) != 4 || len(typed) != 4 {
		t.Fatalf("want 4 records and 4 typed entries, got %d and %d", len(records), len(typed))
	}
	for i, r := range records {
		if r.Signal != store.SignalLogs {
			t.Errorf("records[%d].Signal = %q", i, r.Signal)
		}
		if r.Attributes == nil {
			t.Errorf("records[%d].Attributes is nil", i)
		}
	}

	first := records[0].Attributes
	want := map[string]string{
		"service.name":            "record-wins", // record attribute beats resource attribute
		"host.cpu.count":          "8",           // quoted intValue
		"retries":                 "3",           // numeric intValue
		"ratio":                   "0.5",
		"ok":                      "false",
		"source":                  "from-record", // the body is not parsed
		"time_unix_nano":          "1790755918424000000",
		"observed_time_unix_nano": "1790755918424575488",
		"trace_id":                "5b8efff798038103d269b633813fc60c",
		"span_id":                 "eee19b7ec3c1b174",
	}
	for k, v := range want {
		if got := first[k]; got != v {
			t.Errorf("attrs[%q] = %q, want %q", k, got, v)
		}
	}
	if len(first) != len(want) {
		t.Errorf("attrs = %v, want exactly %v", first, want)
	}

	if typed[0].ScopeName != "mock-service" || typed[0].SeverityNumber != 9 || typed[0].SeverityText != "INFO" {
		t.Errorf("typed[0] scope/severity = %q %d %q", typed[0].ScopeName, typed[0].SeverityNumber, typed[0].SeverityText)
	}
	if typed[1].Body.Int == nil || *typed[1].Body.Int != 42 {
		t.Errorf("typed[1].Body = %#v, want int 42", typed[1].Body)
	}
	if got := records[1].Attributes["time_unix_nano"]; got != "1790755918425000000" {
		t.Errorf("numeric timeUnixNano = %q", got)
	}
	if _, ok := records[2].Attributes["time_unix_nano"]; ok {
		t.Error("missing timestamp must not produce time_unix_nano")
	}
	if got := records[2].Attributes["service.name"]; got != "mock-service" {
		t.Errorf("resource attribute on third record = %q, want mock-service", got)
	}
	if got := records[3].Attributes["time_unix_nano"]; got != "0" {
		t.Errorf("explicit zero timeUnixNano = %q, want 0", got)
	}
}

func TestDecodeLogs_ResourceAttrsNotShared(t *testing.T) {
	body := []byte(`{"resourceLogs":[{"resource":{"attributes":[{"key":"r","value":{"stringValue":"1"}}]},
"scopeLogs":[{"logRecords":[{"attributes":[{"key":"x","value":{"stringValue":"a"}}]},{}]}]}]}`)
	records, _, err := decodeLogs(body)
	if err != nil || len(records) != 2 {
		t.Fatalf("decode: %v, %d records", err, len(records))
	}
	if _, ok := records[1].Attributes["x"]; ok {
		t.Error("record attribute leaked into a sibling record")
	}
}

// A batched push can carry several resources, each with several scopes.
// Every record keeps its own resource and scope.
func TestDecodeLogs_MultipleResourcesAndScopes(t *testing.T) {
	body := []byte(`{"resourceLogs":[
 {"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"a"}},{"key":"only.a","value":{"stringValue":"x"}}]},
  "scopeLogs":[{"scope":{"name":"s1","version":"1"},"logRecords":[{"body":{"stringValue":"a1"}}]},{"scope":{"name":"s2"},"logRecords":[{"body":{"stringValue":"a2"}}]}]},
 {"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"b"}}]},
  "scopeLogs":[{"logRecords":[{"body":{"stringValue":"b1"}},{"body":{"stringValue":"b2"}}]}]}
]}`)
	records, typed, err := decodeLogs(body)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	want := []struct{ body, service, scope string }{{"a1", "a", "s1"}, {"a2", "a", "s2"}, {"b1", "b", ""}, {"b2", "b", ""}}
	if len(records) != len(want) || len(typed) != len(want) {
		t.Fatalf("want %d records, got %d and %d typed", len(want), len(records), len(typed))
	}
	for i, w := range want {
		if got := *typed[i].Body.String; got != w.body {
			t.Errorf("typed[%d].Body = %q, want %q", i, got, w.body)
		}
		if got := records[i].Attributes["service.name"]; got != w.service {
			t.Errorf("records[%d] service.name = %q, want %q", i, got, w.service)
		}
		if typed[i].ScopeName != w.scope {
			t.Errorf("typed[%d].ScopeName = %q, want %q", i, typed[i].ScopeName, w.scope)
		}
	}
	if typed[0].ScopeVersion != "1" {
		t.Errorf("typed[0].ScopeVersion = %q", typed[0].ScopeVersion)
	}
	if _, ok := records[2].Attributes["only.a"]; ok {
		t.Error("resource attribute leaked into a record of another resource")
	}
}

func TestDecodeLogs_BodyNotParsed(t *testing.T) {
	r, lr := decodeOneLog(t, logsWith(`{"body":{"stringValue":"{\"source\":\"from-body\",\"extra\":1}"},
"attributes":[{"key":"source","value":{"stringValue":"from-record"}}]}`))
	if len(r.Attributes) != 1 || r.Attributes["source"] != "from-record" {
		t.Errorf("attributes = %v, want only source=from-record", r.Attributes)
	}
	if lr.Body.String == nil || !strings.Contains(*lr.Body.String, "from-body") {
		t.Errorf("typed body = %#v", lr.Body)
	}
}

func TestDecode_EmptyRequests(t *testing.T) {
	for sig, bodies := range map[store.Signal][]string{
		store.SignalLogs:    {`{}`, `{"resourceLogs":[]}`, `{"resourceLogs":[{"scopeLogs":[{"logRecords":[]}]}]}`},
		store.SignalMetrics: {`{}`, `{"resourceMetrics":[{"scopeMetrics":[{"metrics":[{"name":"m"}]}]}]}`},
		store.SignalTraces:  {`{}`, `{"resourceSpans":[{"scopeSpans":[{"spans":[]}]}]}`},
	} {
		for _, body := range bodies {
			records, err := decodeSignal(sig, []byte(body))
			if err != nil || len(records) != 0 {
				t.Errorf("%s %s: want 0 records and nil error, got %d, %v", sig, body, len(records), err)
			}
		}
	}
}

func TestDecode_InvalidJSON(t *testing.T) {
	for _, sig := range []store.Signal{store.SignalLogs, store.SignalMetrics, store.SignalTraces} {
		for _, body := range []string{`{not json`, `[]`, `"text"`, `{"resourceLogs":{}, "resourceMetrics":{}, "resourceSpans":{}}`} {
			if _, err := decodeSignal(sig, []byte(body)); err == nil {
				t.Errorf("%s %s: want error", sig, body)
			}
		}
	}
}

func TestDecodeMetrics_OneRecordPerDataPoint(t *testing.T) {
	body := []byte(`{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"svc"}},{"key":"cpu.state","value":{"stringValue":"resource"}}]},
"scopeMetrics":[{"scope":{"name":"hostmetrics","version":"0.1"},"metrics":[
 {"name":"system.cpu.utilization","unit":"1","gauge":{"dataPoints":[
  {"attributes":[{"key":"cpu.state","value":{"stringValue":"user"}}],"timeUnixNano":"10","asDouble":0.43},
  {"attributes":[{"key":"cpu.state","value":{"stringValue":"idle"}}],"timeUnixNano":"0","asDouble":"NaN"}]}},
 {"name":"requests","sum":{"isMonotonic":true,"aggregationTemporality":2,"dataPoints":[{"startTimeUnixNano":"5","asInt":"7"}]}},
 {"name":"latency","histogram":{"dataPoints":[{"count":"3","sum":1.5,"asInt":"9"},{},{}]}},
 {"name":"exp","exponentialHistogram":{"dataPoints":[{"scale":1}]}},
 {"name":"quantiles","summary":{"dataPoints":[{"quantileValues":[]}]}}
]}]}]}`)
	records, typed, err := decodeMetrics(body)
	if err != nil {
		t.Fatalf("decodeMetrics: %v", err)
	}
	wantKinds := []OTLPMetricKind{
		OTLPMetricKindGauge, OTLPMetricKindGauge, OTLPMetricKindSum,
		OTLPMetricKindHistogram, OTLPMetricKindHistogram, OTLPMetricKindHistogram,
		OTLPMetricKindExponentialHistogram, OTLPMetricKindSummary,
	}
	if len(records) != len(wantKinds) || len(typed) != len(wantKinds) {
		t.Fatalf("want %d records, got %d and %d typed", len(wantKinds), len(records), len(typed))
	}
	for i, k := range wantKinds {
		if typed[i].MetricKind != k || records[i].Signal != store.SignalMetrics {
			t.Errorf("entry %d: kind %v signal %q, want %v", i, typed[i].MetricKind, records[i].Signal, k)
		}
		if typed[i].ScopeName != "hostmetrics" || typed[i].ScopeVersion != "0.1" || len(typed[i].ResourceAttributes) != 2 {
			t.Errorf("entry %d: scope or resource missing: %#v", i, typed[i])
		}
	}

	// The data point attribute wins over the resource attribute.
	if got := records[0].Attributes; got["cpu.state"] != "user" || got["service.name"] != "svc" || got["time_unix_nano"] != "10" {
		t.Errorf("records[0] attributes = %v", got)
	}
	if got := records[1].Attributes; got["cpu.state"] != "idle" || got["time_unix_nano"] != "0" {
		t.Errorf("records[1] attributes = %v", got)
	}
	if _, ok := records[2].Attributes["time_unix_nano"]; ok {
		t.Error("absent timeUnixNano must not produce time_unix_nano")
	}
	g := typed[0]
	if g.MetricName != "system.cpu.utilization" || g.MetricUnit != "1" || g.AsDouble == nil || *g.AsDouble != 0.43 || g.AsInt != nil {
		t.Errorf("gauge typed entry = %#v", g)
	}
	if typed[1].AsDouble == nil || !math.IsNaN(float64(*typed[1].AsDouble)) {
		t.Errorf("NaN gauge = %v", typed[1].AsDouble)
	}
	s := typed[2]
	if s.AsInt == nil || *s.AsInt != 7 || !s.IsMonotonic || s.StartTimeUnixNano != 5 {
		t.Errorf("sum typed entry = %#v", s)
	}
	if typed[3].AsInt != nil || typed[3].AsDouble != nil || typed[3].IsMonotonic {
		t.Errorf("histogram must carry no measurement: %#v", typed[3])
	}
}

func TestDecodeTraces_OneRecordPerSpan(t *testing.T) {
	body := []byte(`{"resourceSpans":[{"resource":{"attributes":[{"key":"r","value":{"stringValue":"1"}}]},
"scopeSpans":[{"scope":{"name":"tracer"},"spans":[
 {"traceId":"5b8efff798038103d269b633813fc60c","spanId":"eee19b7ec3c1b174","parentSpanId":"aaaaaaaaaaaaaaaa",
  "name":"POST /api/checkout","kind":2,"startTimeUnixNano":"1","endTimeUnixNano":"2",
  "attributes":[{"key":"http.status","value":{"intValue":200}},{"key":"r","value":{"stringValue":"span"}}],
  "status":{"code":1,"message":"fine"},"events":[{"name":"e"}],"links":[{"traceId":"x"}]},
 {"traceId":"5b8efff798038103d269b633813fc60c","spanId":"1111111111111111","name":"db"},
 {"traceId":"0af7651916cd43dd8448eb211c80319c","spanId":"2222222222222222","name":"other"}
]}]}]}`)
	records, typed, err := decodeTraces(body)
	if err != nil {
		t.Fatalf("decodeTraces: %v", err)
	}
	if len(records) != 3 || len(typed) != 3 {
		t.Fatalf("want 3 records, got %d and %d typed", len(records), len(typed))
	}
	wantTrace := []string{"5b8efff798038103d269b633813fc60c", "5b8efff798038103d269b633813fc60c", "0af7651916cd43dd8448eb211c80319c"}
	for i, tr := range wantTrace {
		if records[i].Signal != store.SignalTraces || records[i].Attributes["trace_id"] != tr {
			t.Errorf("records[%d] = %q %v, want trace %s", i, records[i].Signal, records[i].Attributes, tr)
		}
	}
	a := records[0].Attributes
	if a["span_id"] != "eee19b7ec3c1b174" || a["http.status"] != "200" || a["r"] != "span" {
		t.Errorf("records[0] attributes = %v", a)
	}
	sp := typed[0]
	if sp.Name != "POST /api/checkout" || sp.Kind != OTLPSpanKindServer || sp.StatusCode != OTLPStatusCodeOK ||
		sp.StatusMessage != "fine" || sp.ParentSpanID != "aaaaaaaaaaaaaaaa" || sp.StartTimeUnixNano != 1 ||
		sp.EndTimeUnixNano != 2 || sp.ScopeName != "tracer" || len(sp.ResourceAttributes) != 1 {
		t.Errorf("typed span = %#v", sp)
	}
}

func TestDecodeMetrics_MultipleResourcesAndScopes(t *testing.T) {
	// Before this change, attributes from every resource merged into one record.
	body := []byte(`{"resourceMetrics":[
 {"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"a"}},{"key":"only.a","value":{"stringValue":"x"}}]},
  "scopeMetrics":[
   {"scope":{"name":"s1","version":"1"},"metrics":[{"name":"m1","gauge":{"dataPoints":[{"asInt":"1"},{"asInt":"2"}]}}]},
   {"scope":{"name":"s2"},"metrics":[{"name":"m2","sum":{"isMonotonic":true,"dataPoints":[{"asInt":"3"}]}}]}]},
 {"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"b"}}]},
  "scopeMetrics":[{"scope":{"name":"s3"},"metrics":[{"name":"m3","gauge":{"dataPoints":[{"asInt":"4"}]}}]}]}
]}`)
	records, typed, err := decodeMetrics(body)
	if err != nil {
		t.Fatalf("decodeMetrics: %v", err)
	}
	want := []struct {
		value                  int64
		service, scope, metric string
	}{{1, "a", "s1", "m1"}, {2, "a", "s1", "m1"}, {3, "a", "s2", "m2"}, {4, "b", "s3", "m3"}}
	if len(records) != len(want) || len(typed) != len(want) {
		t.Fatalf("want %d records, got %d and %d typed", len(want), len(records), len(typed))
	}
	for i, w := range want {
		if typed[i].AsInt == nil || *typed[i].AsInt != w.value || typed[i].ScopeName != w.scope || typed[i].MetricName != w.metric {
			t.Errorf("typed[%d] = value %v scope %q metric %q, want %d %q %q", i, typed[i].AsInt, typed[i].ScopeName, typed[i].MetricName, w.value, w.scope, w.metric)
		}
		if got := records[i].Attributes["service.name"]; got != w.service {
			t.Errorf("records[%d] service.name = %q, want %q", i, got, w.service)
		}
		if !strings.Contains(string(records[i].Payload), `"scopeName":"`+w.scope+`"`) {
			t.Errorf("records[%d] payload has the wrong scope: %s", i, records[i].Payload)
		}
	}
	if typed[0].ScopeVersion != "1" || !typed[2].IsMonotonic {
		t.Errorf("scope version %q, monotonic %v", typed[0].ScopeVersion, typed[2].IsMonotonic)
	}
	if _, ok := records[3].Attributes["only.a"]; ok {
		t.Error("resource attribute leaked into a record of another resource")
	}
	if strings.Contains(string(records[3].Payload), "only.a") {
		t.Error("resource attribute leaked into the payload of another resource")
	}
}

func TestDecodeTraces_MultipleResourcesAndScopes(t *testing.T) {
	body := []byte(`{"resourceSpans":[
 {"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"a"}},{"key":"only.a","value":{"stringValue":"x"}}]},
  "scopeSpans":[
   {"scope":{"name":"s1"},"spans":[{"spanId":"0000000000000001","name":"a1"},{"spanId":"0000000000000002","name":"a2"}]},
   {"scope":{"name":"s2"},"spans":[{"spanId":"0000000000000003","name":"a3"}]}]},
 {"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"b"}}]},
  "scopeSpans":[{"scope":{"name":"s3"},"spans":[{"spanId":"0000000000000004","name":"b1"}]}]}
]}`)
	records, typed, err := decodeTraces(body)
	if err != nil {
		t.Fatalf("decodeTraces: %v", err)
	}
	want := []struct{ span, name, service, scope string }{
		{"0000000000000001", "a1", "a", "s1"},
		{"0000000000000002", "a2", "a", "s1"},
		{"0000000000000003", "a3", "a", "s2"},
		{"0000000000000004", "b1", "b", "s3"},
	}
	if len(records) != len(want) || len(typed) != len(want) {
		t.Fatalf("want %d records, got %d and %d typed", len(want), len(records), len(typed))
	}
	for i, w := range want {
		if typed[i].Name != w.name || typed[i].ScopeName != w.scope {
			t.Errorf("typed[%d] = %q in scope %q, want %q in %q", i, typed[i].Name, typed[i].ScopeName, w.name, w.scope)
		}
		if a := records[i].Attributes; a["span_id"] != w.span || a["service.name"] != w.service {
			t.Errorf("records[%d] attributes = %v, want span %s and service %s", i, a, w.span, w.service)
		}
	}
	if _, ok := records[3].Attributes["only.a"]; ok {
		t.Error("resource attribute leaked into a record of another resource")
	}
}

func TestDecodeTraces_NoIDs(t *testing.T) {
	records, _, err := decodeTraces([]byte(`{"resourceSpans":[{"scopeSpans":[{"spans":[{"name":"op"}]}]}]}`))
	if err != nil || len(records) != 1 {
		t.Fatalf("decode: %v, %d records", err, len(records))
	}
	if records[0].Attributes == nil || len(records[0].Attributes) != 0 {
		t.Errorf("want empty non-nil attributes, got %#v", records[0].Attributes)
	}
}

const (
	payloadLogsBody = `{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"svc"}}],"droppedAttributesCount":1},
"scopeLogs":[{"scope":{"name":"s","version":"1","attributes":[{"key":"x","value":{"stringValue":"y"}}]},"schemaUrl":"u","logRecords":[
 {"timeUnixNano":1790755918425000000,"observedTimeUnixNano":"0","severityNumber":9,"severityText":"INFO","eventName":"e","flags":1,
  "body":{"intValue":42},"attributes":[{"key":"n","value":{"intValue":200}},{"key":"d","value":{"doubleValue":"NaN"}},{"key":"b","value":{"bytesValue":"aGk="}},
  {"key":"l","value":{"kvlistValue":{}}},{"key":"a","value":{"arrayValue":{"values":[{"boolValue":false}]}}}],
  "traceId":"5b8efff798038103d269b633813fc60c","spanId":"eee19b7ec3c1b174"},
 {}
]}]}]}`

	payloadMetricsBody = `{"resourceMetrics":[{"scopeMetrics":[{"metrics":[
 {"name":"g","description":"d","unit":"1","gauge":{"dataPoints":[{"attributes":[{"key":"k","value":{"stringValue":"v"}}],"startTimeUnixNano":"1","timeUnixNano":"2","asDouble":"Infinity","exemplars":[{}],"flags":1}]}},
 {"name":"s","sum":{"aggregationTemporality":2,"isMonotonic":false,"dataPoints":[{"asInt":7}]}},
 {"name":"h","histogram":{"aggregationTemporality":2,"dataPoints":[{"timeUnixNano":"3","count":"4","sum":1.5,"bucketCounts":["1"]}]}},
 {"name":"e","exponentialHistogram":{"dataPoints":[{}]}},
 {"name":"q","summary":{"dataPoints":[{}]}}
]}]}]}`

	payloadTracesBody = `{"resourceSpans":[{"resource":{"attributes":[{"key":"r","value":{"stringValue":"1"}}]},"scopeSpans":[{"scope":{"name":"t"},"spans":[
 {"traceId":"5b8efff798038103d269b633813fc60c","spanId":"eee19b7ec3c1b174","parentSpanId":"aaaaaaaaaaaaaaaa","traceState":"x=1","flags":1,
  "name":"POST /api/checkout","kind":2,"startTimeUnixNano":"1","endTimeUnixNano":"2",
  "attributes":[{"key":"http.status","value":{"intValue":200}}],"droppedAttributesCount":1,
  "events":[{"name":"exception"}],"links":[{"traceId":"x"}],"status":{"code":2,"message":"boom"}},
 {"name":"bare"}
]}]}]}`
)

func payloads(t *testing.T, sig store.Signal, body string) []string {
	t.Helper()
	records, err := decodeSignal(sig, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(records))
	for i, r := range records {
		out[i] = string(r.Payload)
	}
	return out
}

func assertPayloads(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d payloads, want %d:\n%v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("payload %d:\n got %s\nwant %s", i, got[i], want[i])
		}
	}
}

func TestPayload_Logs(t *testing.T) {
	const resource = `"resourceAttributes":[{"key":"service.name","value":{"string":"svc"}}],"scopeName":"s","scopeVersion":"1"`
	assertPayloads(t, payloads(t, store.SignalLogs, payloadLogsBody),
		`{`+resource+`,"timeUnixNano":"1790755918425000000","observedTimeUnixNano":"0","severityNumber":9,"severityText":"INFO",`+
			`"body":{"int":"42"},"recordAttributes":[{"key":"n","value":{"int":"200"}},{"key":"d","value":{"double":"NaN"}},`+
			`{"key":"b","value":{"bytes":"aGk="}},{"key":"l","value":{}},{"key":"a","value":{"array":[{"bool":false}]}}],`+
			`"traceId":"5b8efff798038103d269b633813fc60c","spanId":"eee19b7ec3c1b174"}`,
		`{`+resource+`,"body":{}}`,
	)
}

func TestPayload_Metrics(t *testing.T) {
	assertPayloads(t, payloads(t, store.SignalMetrics, payloadMetricsBody),
		`{"metricName":"g","metricDescription":"d","metricUnit":"1","metricKind":1,`+
			`"dataPointAttributes":[{"key":"k","value":{"string":"v"}}],"timeUnixNano":"2","startTimeUnixNano":"1","asDouble":"Infinity"}`,
		`{"metricName":"s","metricKind":2,"asInt":"7"}`,
		`{"metricName":"h","metricKind":3,"timeUnixNano":"3"}`,
		`{"metricName":"e","metricKind":4}`,
		`{"metricName":"q","metricKind":5}`,
	)
}

func TestPayload_Traces(t *testing.T) {
	const resource = `"resourceAttributes":[{"key":"r","value":{"string":"1"}}],"scopeName":"t"`
	assertPayloads(t, payloads(t, store.SignalTraces, payloadTracesBody),
		`{`+resource+`,"traceId":"5b8efff798038103d269b633813fc60c","spanId":"eee19b7ec3c1b174","parentSpanId":"aaaaaaaaaaaaaaaa",`+
			`"name":"POST /api/checkout","kind":2,"startTimeUnixNano":"1","endTimeUnixNano":"2",`+
			`"spanAttributes":[{"key":"http.status","value":{"int":"200"}}],"statusCode":2,"statusMessage":"boom"}`,
		`{`+resource+`,"name":"bare"}`,
	)
}

// roundTrip unmarshals a payload into T and marshals it again.
func roundTrip[T any](payload []byte) (string, error) {
	var v T
	if err := json.Unmarshal(payload, &v); err != nil {
		return "", err
	}
	b, err := json.Marshal(v)
	return string(b), err
}

// An observer can json.Unmarshal each payload into the typed entry the
// processor saw, without losing anything the payload holds.
func TestPayload_RoundTrip(t *testing.T) {
	check := func(sig store.Signal, body string, rt func([]byte) (string, error)) {
		for i, p := range payloads(t, sig, body) {
			got, err := rt([]byte(p))
			if err != nil || got != p {
				t.Errorf("%s payload %d: round trip = %s, %v; want %s", sig, i, got, err, p)
			}
		}
	}
	check(store.SignalLogs, payloadLogsBody, roundTrip[OTLPLogRecord])
	check(store.SignalMetrics, payloadMetricsBody, roundTrip[OTLPMetricDataPoint])
	check(store.SignalTraces, payloadTracesBody, roundTrip[OTLPSpan])

	_, typed, err := decodeLogs([]byte(payloadLogsBody))
	if err != nil {
		t.Fatal(err)
	}
	var lr OTLPLogRecord
	if err := json.Unmarshal([]byte(payloads(t, store.SignalLogs, payloadLogsBody)[0]), &lr); err != nil {
		t.Fatal(err)
	}
	if *lr.TimeUnixNano != *typed[0].TimeUnixNano || *lr.Body.Int != 42 || lr.SeverityText != "INFO" {
		t.Errorf("unmarshaled payload = %#v, want the typed entry %#v", lr, typed[0])
	}
}
