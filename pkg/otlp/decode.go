package otlp

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"strconv"
	"strings"

	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/store"
)

// json.Unmarshal fills the wire structs below in one pass, then convert*
// validates them into the public OTLP types. Recursive types MUST NOT define
// UnmarshalJSON: each nested call would re-scan its subtree.

type anyValue struct {
	StringValue *string      `json:"stringValue"`
	IntValue    *json.Number `json:"intValue"`
	DoubleValue *otlpDouble  `json:"doubleValue"`
	BoolValue   *bool        `json:"boolValue"`
	ArrayValue  *struct {
		Values []anyValue `json:"values"`
	} `json:"arrayValue"`
	KvlistValue *struct {
		Values []keyValue `json:"values"`
	} `json:"kvlistValue"`
	BytesValue *string `json:"bytesValue"`
}

type keyValue struct {
	Key   string   `json:"key"`
	Value anyValue `json:"value"`
}

type resource struct {
	Attributes []keyValue `json:"attributes"`
}

type scope struct {
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
}

type logRecord struct {
	TimeUnixNano         json.Number `json:"timeUnixNano"`
	ObservedTimeUnixNano json.Number `json:"observedTimeUnixNano"`
	SeverityNumber       int32       `json:"severityNumber"`
	SeverityText         string      `json:"severityText"`
	Body                 anyValue    `json:"body"`
	Attributes           []keyValue  `json:"attributes"`
	TraceID              string      `json:"traceId"`
	SpanID               string      `json:"spanId"`
}

// dataPoint holds the fields the typed model keeps, for every metric kind.
type dataPoint struct {
	Attributes        []keyValue   `json:"attributes"`
	StartTimeUnixNano json.Number  `json:"startTimeUnixNano"`
	TimeUnixNano      json.Number  `json:"timeUnixNano"`
	AsDouble          *otlpDouble  `json:"asDouble"`
	AsInt             *json.Number `json:"asInt"`
}

type dataPoints struct {
	DataPoints  []dataPoint `json:"dataPoints"`
	IsMonotonic bool        `json:"isMonotonic"` // sum only
}

type metric struct {
	Name                 string      `json:"name"`
	Description          string      `json:"description"`
	Unit                 string      `json:"unit"`
	Gauge                *dataPoints `json:"gauge"`
	Sum                  *dataPoints `json:"sum"`
	Histogram            *dataPoints `json:"histogram"`
	ExponentialHistogram *dataPoints `json:"exponentialHistogram"`
	Summary              *dataPoints `json:"summary"`
}

type span struct {
	TraceID           string      `json:"traceId"`
	SpanID            string      `json:"spanId"`
	ParentSpanID      string      `json:"parentSpanId"`
	Name              string      `json:"name"`
	Kind              int32       `json:"kind"`
	StartTimeUnixNano json.Number `json:"startTimeUnixNano"`
	EndTimeUnixNano   json.Number `json:"endTimeUnixNano"`
	Attributes        []keyValue  `json:"attributes"`
	Status            struct {
		Message string `json:"message"`
		Code    int32  `json:"code"`
	} `json:"status"`
}

// otlpDouble reads a number, a quoted number, "NaN", "Infinity", or
// "-Infinity", as the protobuf JSON mapping allows.
type otlpDouble float64

var errInvalidDouble = errors.New("otlp: invalid double")

func (d *otlpDouble) UnmarshalJSON(b []byte) error {
	switch string(b) {
	case `"NaN"`:
		*d = otlpDouble(math.NaN())
	case `"Infinity"`:
		*d = otlpDouble(math.Inf(1))
	case `"-Infinity"`:
		*d = otlpDouble(math.Inf(-1))
	default:
		// json.Number takes only JSON number syntax; ParseFloat alone
		// would also take "inf" or "0x1p3".
		var n json.Number
		if json.Unmarshal(b, &n) != nil {
			return errInvalidDouble
		}
		f, err := n.Float64()
		if err != nil {
			return errInvalidDouble
		}
		*d = otlpDouble(f)
	}
	return nil
}

func (d otlpDouble) MarshalJSON() ([]byte, error) {
	f := float64(d)
	switch {
	case math.IsNaN(f):
		return []byte(`"NaN"`), nil
	case math.IsInf(f, 1):
		return []byte(`"Infinity"`), nil
	case math.IsInf(f, -1):
		return []byte(`"-Infinity"`), nil
	}
	return json.Marshal(f)
}

var errInvalidInteger = errors.New("otlp: invalid integer")

// integerDigits rewrites a JSON number such as "1e3" or "10.0" as plain
// digits, as the protobuf JSON mapping allows. Fractions fail. More than 20
// digits cannot fit a uint64, so a huge exponent fails before it allocates.
func integerDigits(n json.Number) (string, error) {
	s, neg := strings.CutPrefix(string(n), "-")
	mantissa, exp := s, 0
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e, err := strconv.Atoi(s[i+1:])
		if err != nil {
			return "", errInvalidInteger
		}
		mantissa, exp = s[:i], e
	}
	digits := mantissa
	if i := strings.IndexByte(mantissa, '.'); i >= 0 {
		digits = mantissa[:i] + mantissa[i+1:]
		exp -= len(mantissa) - i - 1
	}
	digits = strings.TrimLeft(digits, "0")
	switch {
	case digits == "":
	case exp < 0:
		keep := max(len(digits)+exp, 0)
		if strings.Trim(digits[keep:], "0") != "" {
			return "", errInvalidInteger
		}
		digits = digits[:keep]
	case exp > 0:
		if exp > 20 || len(digits)+exp > 20 {
			return "", errInvalidInteger
		}
		digits += strings.Repeat("0", exp)
	}
	if digits == "" {
		digits = "0"
	}
	if neg {
		digits = "-" + digits
	}
	return digits, nil
}

// parseTime returns nil for an absent timestamp.
func parseTime(n json.Number) (*uint64, error) {
	if n == "" {
		return nil, nil
	}
	digits, err := integerDigits(n)
	if err != nil {
		return nil, err
	}
	v, err := strconv.ParseUint(digits, 10, 64)
	if err != nil {
		return nil, errInvalidInteger
	}
	return &v, nil
}

func parseTimeOrZero(n json.Number) (uint64, error) {
	t, err := parseTime(n)
	if t == nil {
		return 0, err
	}
	return *t, nil
}

func parseInt(n *json.Number) (*int64, error) {
	if n == nil {
		return nil, nil
	}
	digits, err := integerDigits(*n)
	if err != nil {
		return nil, err
	}
	v, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return nil, errInvalidInteger
	}
	return &v, nil
}

// decodeBase64 accepts standard or URL-safe base64, padded or not, as the
// protobuf JSON mapping does.
func decodeBase64(s string) ([]byte, error) {
	enc := base64.StdEncoding
	if strings.ContainsAny(s, "-_") {
		enc = base64.URLEncoding
	}
	if len(s)%4 != 0 {
		enc = enc.WithPadding(base64.NoPadding)
	}
	b, err := enc.DecodeString(s)
	if err != nil {
		return nil, errors.New("otlp: invalid bytesValue")
	}
	return b, nil
}

func convertValue(wire anyValue) (OTLPAnyValue, error) {
	v := OTLPAnyValue{
		String: wire.StringValue,
		Double: (*float64)(wire.DoubleValue),
		Bool:   wire.BoolValue,
	}
	var err error
	if v.Int, err = parseInt(wire.IntValue); err != nil {
		return v, err
	}
	if wire.BytesValue != nil {
		if v.Bytes, err = decodeBase64(*wire.BytesValue); err != nil {
			return v, err
		}
	}
	if wire.ArrayValue != nil {
		v.Array = make([]OTLPAnyValue, len(wire.ArrayValue.Values))
		for i, e := range wire.ArrayValue.Values {
			if v.Array[i], err = convertValue(e); err != nil {
				return v, err
			}
		}
	}
	if wire.KvlistValue != nil {
		if v.KVList, err = convertKVs(wire.KvlistValue.Values); err != nil {
			return v, err
		}
	}
	return v, nil
}

// convertKVs returns a non-nil slice, so an empty kvlistValue stays set.
func convertKVs(wire []keyValue) ([]OTLPKeyValue, error) {
	kvs := make([]OTLPKeyValue, len(wire))
	for i, kv := range wire {
		v, err := convertValue(kv.Value)
		if err != nil {
			return nil, err
		}
		kvs[i] = OTLPKeyValue{Key: kv.Key, Value: v}
	}
	return kvs, nil
}

// scalarString reports false for arrays, key-value lists, bytes, and empty values.
func scalarString(v OTLPAnyValue) (string, bool) {
	switch {
	case v.String != nil:
		return *v.String, true
	case v.Int != nil:
		return strconv.FormatInt(*v.Int, 10), true
	case v.Double != nil:
		return strconv.FormatFloat(*v.Double, 'g', -1, 64), true
	case v.Bool != nil:
		return strconv.FormatBool(*v.Bool), true
	}
	return "", false
}

func mergeAttrs(dst map[string]string, kvs []OTLPKeyValue) {
	for _, kv := range kvs {
		if s, ok := scalarString(kv.Value); ok {
			dst[kv.Key] = s
		}
	}
}

func setTime(dst map[string]string, key string, t uint64) {
	if t != 0 {
		dst[key] = strconv.FormatUint(t, 10)
	}
}

func setNonEmpty(dst map[string]string, key, value string) {
	if value != "" {
		dst[key] = value
	}
}

// resourceContext is decoded and encoded once and shared by all data points
// of one resource.
type resourceContext struct {
	kvs     []OTLPKeyValue
	attrs   map[string]string
	encoded json.RawMessage
}

func newResourceContext(r resource) (resourceContext, error) {
	kvs, err := convertKVs(r.Attributes)
	if err != nil {
		return resourceContext{}, err
	}
	attrs := make(map[string]string, len(kvs))
	mergeAttrs(attrs, kvs)
	encoded, err := json.Marshal(jsonResource{Attributes: toJSONKVs(kvs)})
	if err != nil {
		return resourceContext{}, err
	}
	return resourceContext{kvs: kvs, attrs: attrs, encoded: encoded}, nil
}

// recordAttrs returns a new map in which the data point's attributes
// override the resource's.
func (res resourceContext) recordAttrs(own []OTLPKeyValue) map[string]string {
	attrs := make(map[string]string, len(res.attrs)+len(own))
	maps.Copy(attrs, res.attrs)
	mergeAttrs(attrs, own)
	return attrs
}

// decodeLogs returns one record and one typed entry per log record.
func decodeLogs(body []byte) ([]store.NewTelemetryRecord, []OTLPLogRecord, error) {
	var data struct {
		ResourceLogs []struct {
			Resource  resource `json:"resource"`
			ScopeLogs []struct {
				Scope      scope       `json:"scope"`
				LogRecords []logRecord `json:"logRecords"`
			} `json:"scopeLogs"`
		} `json:"resourceLogs"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, nil, err
	}

	var records []store.NewTelemetryRecord
	var typed []OTLPLogRecord
	for _, rl := range data.ResourceLogs {
		res, err := newResourceContext(rl.Resource)
		if err != nil {
			return nil, nil, err
		}
		for _, sl := range rl.ScopeLogs {
			for _, wire := range sl.LogRecords {
				lr := OTLPLogRecord{
					ResourceAttributes: res.kvs,
					ScopeName:          sl.Scope.Name,
					ScopeVersion:       sl.Scope.Version,
					SeverityNumber:     wire.SeverityNumber,
					SeverityText:       wire.SeverityText,
					TraceID:            wire.TraceID,
					SpanID:             wire.SpanID,
				}
				if lr.TimeUnixNano, err = parseTimeOrZero(wire.TimeUnixNano); err != nil {
					return nil, nil, err
				}
				if lr.ObservedTimeUnixNano, err = parseTimeOrZero(wire.ObservedTimeUnixNano); err != nil {
					return nil, nil, err
				}
				if lr.Body, err = convertValue(wire.Body); err != nil {
					return nil, nil, err
				}
				if lr.RecordAttributes, err = convertKVs(wire.Attributes); err != nil {
					return nil, nil, err
				}

				attrs := res.recordAttrs(lr.RecordAttributes)
				setTime(attrs, "time_unix_nano", lr.TimeUnixNano)
				setTime(attrs, "observed_time_unix_nano", lr.ObservedTimeUnixNano)
				setNonEmpty(attrs, "trace_id", lr.TraceID)
				setNonEmpty(attrs, "span_id", lr.SpanID)

				payload, err := json.Marshal(envelope{Resource: res.encoded, Scope: sl.Scope, LogRecord: toJSONLogRecord(lr)})
				if err != nil {
					return nil, nil, err
				}
				records = append(records, store.NewTelemetryRecord{Signal: store.SignalLogs, Payload: payload, Attributes: attrs})
				typed = append(typed, lr)
			}
		}
	}
	return records, typed, nil
}

// decodeMetrics returns one record and one typed entry per data point.
func decodeMetrics(body []byte) ([]store.NewTelemetryRecord, []OTLPMetricDataPoint, error) {
	var data struct {
		ResourceMetrics []struct {
			Resource     resource `json:"resource"`
			ScopeMetrics []struct {
				Scope   scope    `json:"scope"`
				Metrics []metric `json:"metrics"`
			} `json:"scopeMetrics"`
		} `json:"resourceMetrics"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, nil, err
	}

	var records []store.NewTelemetryRecord
	var typed []OTLPMetricDataPoint
	for _, rm := range data.ResourceMetrics {
		res, err := newResourceContext(rm.Resource)
		if err != nil {
			return nil, nil, err
		}
		for _, sm := range rm.ScopeMetrics {
			for _, m := range sm.Metrics {
				kinds := []struct {
					kind OTLPMetricKind
					dps  *dataPoints
				}{
					{OTLPMetricKindGauge, m.Gauge},
					{OTLPMetricKindSum, m.Sum},
					{OTLPMetricKindHistogram, m.Histogram},
					{OTLPMetricKindExponentialHistogram, m.ExponentialHistogram},
					{OTLPMetricKindSummary, m.Summary},
				}
				for _, k := range kinds {
					if k.dps == nil {
						continue
					}
					for _, wire := range k.dps.DataPoints {
						dp := OTLPMetricDataPoint{
							ResourceAttributes: res.kvs,
							ScopeName:          sm.Scope.Name,
							ScopeVersion:       sm.Scope.Version,
							MetricName:         m.Name,
							MetricDescription:  m.Description,
							MetricUnit:         m.Unit,
							MetricKind:         k.kind,
							IsMonotonic:        k.kind == OTLPMetricKindSum && k.dps.IsMonotonic,
						}
						if dp.DataPointAttributes, err = convertKVs(wire.Attributes); err != nil {
							return nil, nil, err
						}
						if dp.TimeUnixNano, err = parseTimeOrZero(wire.TimeUnixNano); err != nil {
							return nil, nil, err
						}
						if dp.StartTimeUnixNano, err = parseTimeOrZero(wire.StartTimeUnixNano); err != nil {
							return nil, nil, err
						}
						if k.kind == OTLPMetricKindGauge || k.kind == OTLPMetricKindSum {
							dp.AsDouble = (*float64)(wire.AsDouble)
							if dp.AsInt, err = parseInt(wire.AsInt); err != nil {
								return nil, nil, err
							}
						}

						attrs := res.recordAttrs(dp.DataPointAttributes)
						setTime(attrs, "time_unix_nano", dp.TimeUnixNano)

						payload, err := json.Marshal(envelope{Resource: res.encoded, Scope: sm.Scope, Metric: toJSONMetric(dp)})
						if err != nil {
							return nil, nil, err
						}
						records = append(records, store.NewTelemetryRecord{Signal: store.SignalMetrics, Payload: payload, Attributes: attrs})
						typed = append(typed, dp)
					}
				}
			}
		}
	}
	return records, typed, nil
}

// decodeTraces returns one record and one typed entry per span.
func decodeTraces(body []byte) ([]store.NewTelemetryRecord, []OTLPSpan, error) {
	var data struct {
		ResourceSpans []struct {
			Resource   resource `json:"resource"`
			ScopeSpans []struct {
				Scope scope  `json:"scope"`
				Spans []span `json:"spans"`
			} `json:"scopeSpans"`
		} `json:"resourceSpans"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, nil, err
	}

	var records []store.NewTelemetryRecord
	var typed []OTLPSpan
	for _, rs := range data.ResourceSpans {
		res, err := newResourceContext(rs.Resource)
		if err != nil {
			return nil, nil, err
		}
		for _, ss := range rs.ScopeSpans {
			for _, wire := range ss.Spans {
				sp := OTLPSpan{
					ResourceAttributes: res.kvs,
					ScopeName:          ss.Scope.Name,
					ScopeVersion:       ss.Scope.Version,
					TraceID:            wire.TraceID,
					SpanID:             wire.SpanID,
					ParentSpanID:       wire.ParentSpanID,
					Name:               wire.Name,
					Kind:               OTLPSpanKind(wire.Kind),
					StatusCode:         OTLPStatusCode(wire.Status.Code),
					StatusMessage:      wire.Status.Message,
				}
				if sp.StartTimeUnixNano, err = parseTimeOrZero(wire.StartTimeUnixNano); err != nil {
					return nil, nil, err
				}
				if sp.EndTimeUnixNano, err = parseTimeOrZero(wire.EndTimeUnixNano); err != nil {
					return nil, nil, err
				}
				if sp.SpanAttributes, err = convertKVs(wire.Attributes); err != nil {
					return nil, nil, err
				}

				attrs := res.recordAttrs(sp.SpanAttributes)
				setNonEmpty(attrs, "trace_id", sp.TraceID)
				setNonEmpty(attrs, "span_id", sp.SpanID)

				payload, err := json.Marshal(envelope{Resource: res.encoded, Scope: ss.Scope, Span: toJSONSpan(sp)})
				if err != nil {
					return nil, nil, err
				}
				records = append(records, store.NewTelemetryRecord{Signal: store.SignalTraces, Payload: payload, Attributes: attrs})
				typed = append(typed, sp)
			}
		}
	}
	return records, typed, nil
}
