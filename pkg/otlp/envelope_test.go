package otlp

import (
	"testing"
)

func payloads(t *testing.T, sig string, body string) []string {
	t.Helper()
	var out []string
	switch sig {
	case "logs":
		records, _, err := decodeLogs([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range records {
			out = append(out, string(r.Payload))
		}
	case "metrics":
		records, _, err := decodeMetrics([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range records {
			out = append(out, string(r.Payload))
		}
	default:
		records, _, err := decodeTraces([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range records {
			out = append(out, string(r.Payload))
		}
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

func TestEnvelope_Logs(t *testing.T) {
	got := payloads(t, "logs", `{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"svc"}}],"droppedAttributesCount":1},
"scopeLogs":[{"scope":{"name":"s","version":"1","attributes":[{"key":"x","value":{"stringValue":"y"}}]},"schemaUrl":"u","logRecords":[
 {"timeUnixNano":1790755918425000000,"observedTimeUnixNano":"0","severityNumber":9,"severityText":"INFO","eventName":"e","flags":1,
  "body":{"intValue":42},"attributes":[{"key":"n","value":{"intValue":200}},{"key":"d","value":{"doubleValue":"NaN"}},{"key":"b","value":{"bytesValue":"aGk="}},
  {"key":"l","value":{"kvlistValue":{}}},{"key":"a","value":{"arrayValue":{"values":[{"boolValue":false}]}}}],
  "traceId":"5b8efff798038103d269b633813fc60c","spanId":"eee19b7ec3c1b174"},
 {}
]}]}]}`)
	assertPayloads(t, got,
		`{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"svc"}}]},"scope":{"name":"s","version":"1"},`+
			`"logRecord":{"timeUnixNano":"1790755918425000000","observedTimeUnixNano":"0","severityNumber":9,"severityText":"INFO",`+
			`"body":{"intValue":"42"},"attributes":[{"key":"n","value":{"intValue":"200"}},{"key":"d","value":{"doubleValue":"NaN"}},`+
			`{"key":"b","value":{"bytesValue":"aGk="}},{"key":"l","value":{"kvlistValue":{"values":[]}}},`+
			`{"key":"a","value":{"arrayValue":{"values":[{"boolValue":false}]}}}],`+
			`"traceId":"5b8efff798038103d269b633813fc60c","spanId":"eee19b7ec3c1b174"}}`,
		`{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"svc"}}]},"scope":{"name":"s","version":"1"},"logRecord":{"body":{}}}`,
	)
}

func TestEnvelope_Metrics(t *testing.T) {
	got := payloads(t, "metrics", `{"resourceMetrics":[{"scopeMetrics":[{"metrics":[
 {"name":"g","description":"d","unit":"1","gauge":{"dataPoints":[{"attributes":[{"key":"k","value":{"stringValue":"v"}}],"startTimeUnixNano":"1","timeUnixNano":"2","asDouble":"Infinity","exemplars":[{}],"flags":1}]}},
 {"name":"s","sum":{"aggregationTemporality":2,"isMonotonic":false,"dataPoints":[{"asInt":7}]}},
 {"name":"h","histogram":{"aggregationTemporality":2,"dataPoints":[{"timeUnixNano":"3","count":"4","sum":1.5,"bucketCounts":["1"]}]}},
 {"name":"e","exponentialHistogram":{"dataPoints":[{}]}},
 {"name":"q","summary":{"dataPoints":[{}]}}
]}]}]}`)
	assertPayloads(t, got,
		`{"resource":{},"scope":{},"metric":{"name":"g","description":"d","unit":"1","gauge":{"dataPoint":`+
			`{"attributes":[{"key":"k","value":{"stringValue":"v"}}],"startTimeUnixNano":"1","timeUnixNano":"2","asDouble":"Infinity"}}}}`,
		`{"resource":{},"scope":{},"metric":{"name":"s","sum":{"dataPoint":{"asInt":"7"},"isMonotonic":false}}}`,
		`{"resource":{},"scope":{},"metric":{"name":"h","histogram":{"dataPoint":{"timeUnixNano":"3"}}}}`,
		`{"resource":{},"scope":{},"metric":{"name":"e","exponentialHistogram":{"dataPoint":{}}}}`,
		`{"resource":{},"scope":{},"metric":{"name":"q","summary":{"dataPoint":{}}}}`,
	)
}

func TestEnvelope_Traces(t *testing.T) {
	got := payloads(t, "traces", `{"resourceSpans":[{"resource":{"attributes":[{"key":"r","value":{"stringValue":"1"}}]},"scopeSpans":[{"scope":{"name":"t"},"spans":[
 {"traceId":"5b8efff798038103d269b633813fc60c","spanId":"eee19b7ec3c1b174","parentSpanId":"aaaaaaaaaaaaaaaa","traceState":"x=1","flags":1,
  "name":"POST /api/checkout","kind":2,"startTimeUnixNano":"1","endTimeUnixNano":"2",
  "attributes":[{"key":"http.status","value":{"intValue":200}}],"droppedAttributesCount":1,
  "events":[{"name":"exception"}],"links":[{"traceId":"x"}],"status":{"code":2,"message":"boom"}},
 {"name":"bare"}
]}]}]}`)
	assertPayloads(t, got,
		`{"resource":{"attributes":[{"key":"r","value":{"stringValue":"1"}}]},"scope":{"name":"t"},"span":`+
			`{"traceId":"5b8efff798038103d269b633813fc60c","spanId":"eee19b7ec3c1b174","parentSpanId":"aaaaaaaaaaaaaaaa",`+
			`"name":"POST /api/checkout","kind":2,"startTimeUnixNano":"1","endTimeUnixNano":"2",`+
			`"attributes":[{"key":"http.status","value":{"intValue":"200"}}],"status":{"message":"boom","code":2}}}`,
		`{"resource":{"attributes":[{"key":"r","value":{"stringValue":"1"}}]},"scope":{"name":"t"},"span":{"name":"bare","status":{}}}`,
	)
}
