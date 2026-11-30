package otlp

import (
	"encoding/json"
	"errors"
	"math"
)

// The OTLP types are the library's schema. A processor receives them, and
// each record's payload is the JSON encoding of one of them, so an observer
// can json.Unmarshal the payload back into the same type. 64-bit integers
// are encoded as quoted strings.

// OTLPAnyValue is a decoded OTLP AnyValue. At most one field is set.
type OTLPAnyValue struct {
	String *string        `json:"string,omitempty"`
	Int    *int64         `json:"int,omitempty,string"`
	Double *OTLPDouble    `json:"double,omitempty"`
	Bool   *bool          `json:"bool,omitempty"`
	Array  []OTLPAnyValue `json:"array,omitempty"`  // non-nil for an arrayValue, even when empty
	KVList []OTLPKeyValue `json:"kvList,omitempty"` // non-nil for a kvlistValue, even when empty
	Bytes  []byte         `json:"bytes,omitempty"`  // decoded from base64; non-nil for a bytesValue
}

// OTLPKeyValue is one OTLP attribute.
type OTLPKeyValue struct {
	Key   string       `json:"key"`
	Value OTLPAnyValue `json:"value"`
}

// OTLPDouble is a double that may be NaN or ±Inf. In JSON it reads a
// number, a quoted number, "NaN", "Infinity", or "-Infinity", as the
// protobuf JSON mapping allows, and writes non-finite values as those
// strings.
type OTLPDouble float64

var errInvalidDouble = errors.New("otlp: invalid double")

func (d *OTLPDouble) UnmarshalJSON(b []byte) error {
	switch string(b) {
	case `"NaN"`:
		*d = OTLPDouble(math.NaN())
	case `"Infinity"`:
		*d = OTLPDouble(math.Inf(1))
	case `"-Infinity"`:
		*d = OTLPDouble(math.Inf(-1))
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
		*d = OTLPDouble(f)
	}
	return nil
}

func (d OTLPDouble) MarshalJSON() ([]byte, error) {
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

// OTLPLogRecord is one log record with its resource and scope.
// It shares ResourceAttributes with its resource's other entries, so it is
// read-only.
type OTLPLogRecord struct {
	ResourceAttributes   []OTLPKeyValue `json:"resourceAttributes,omitempty"`
	ScopeName            string         `json:"scopeName,omitempty"`
	ScopeVersion         string         `json:"scopeVersion,omitempty"`
	TimeUnixNano         *uint64        `json:"timeUnixNano,omitempty,string"`         // nil when absent
	ObservedTimeUnixNano *uint64        `json:"observedTimeUnixNano,omitempty,string"` // nil when absent
	SeverityNumber       int32          `json:"severityNumber,omitempty"`
	SeverityText         string         `json:"severityText,omitempty"`
	Body                 OTLPAnyValue   `json:"body"`
	RecordAttributes     []OTLPKeyValue `json:"recordAttributes,omitempty"`
	TraceID              string         `json:"traceId,omitempty"`
	SpanID               string         `json:"spanId,omitempty"`
}

// OTLPMetricKind is the data kind of a metric.
type OTLPMetricKind int

// Metric kinds. The zero value is not a valid kind.
const (
	OTLPMetricKindGauge OTLPMetricKind = iota + 1
	OTLPMetricKindSum
	OTLPMetricKindHistogram
	OTLPMetricKindExponentialHistogram
	OTLPMetricKindSummary
)

// OTLPMetricDataPoint is one metric data point with its metric, resource,
// and scope. Histogram, exponential histogram, and summary points carry no
// value.
// It shares ResourceAttributes with its resource's other entries, so it is
// read-only.
type OTLPMetricDataPoint struct {
	ResourceAttributes  []OTLPKeyValue `json:"resourceAttributes,omitempty"`
	ScopeName           string         `json:"scopeName,omitempty"`
	ScopeVersion        string         `json:"scopeVersion,omitempty"`
	MetricName          string         `json:"metricName"`
	MetricDescription   string         `json:"metricDescription,omitempty"`
	MetricUnit          string         `json:"metricUnit,omitempty"`
	MetricKind          OTLPMetricKind `json:"metricKind"`
	DataPointAttributes []OTLPKeyValue `json:"dataPointAttributes,omitempty"`
	TimeUnixNano        *uint64        `json:"timeUnixNano,omitempty,string"` // nil when absent
	StartTimeUnixNano   uint64         `json:"startTimeUnixNano,omitempty,string"`
	AsDouble            *OTLPDouble    `json:"asDouble,omitempty"`     // gauge and sum only
	AsInt               *int64         `json:"asInt,omitempty,string"` // gauge and sum only
	IsMonotonic         bool           `json:"isMonotonic,omitempty"`  // sum only
}

// OTLPSpanKind is the OTLP span kind. Values match the OTLP enum.
type OTLPSpanKind int32

// Span kinds.
const (
	OTLPSpanKindUnspecified OTLPSpanKind = 0
	OTLPSpanKindInternal    OTLPSpanKind = 1
	OTLPSpanKindServer      OTLPSpanKind = 2
	OTLPSpanKindClient      OTLPSpanKind = 3
	OTLPSpanKindProducer    OTLPSpanKind = 4
	OTLPSpanKindConsumer    OTLPSpanKind = 5
)

// OTLPStatusCode is the OTLP span status code. Values match the OTLP enum.
type OTLPStatusCode int32

// Status codes.
const (
	OTLPStatusCodeUnset OTLPStatusCode = 0
	OTLPStatusCodeOK    OTLPStatusCode = 1
	OTLPStatusCodeError OTLPStatusCode = 2
)

// OTLPSpan is one span with its resource and scope.
// It shares ResourceAttributes with its resource's other entries, so it is
// read-only.
type OTLPSpan struct {
	ResourceAttributes []OTLPKeyValue `json:"resourceAttributes,omitempty"`
	ScopeName          string         `json:"scopeName,omitempty"`
	ScopeVersion       string         `json:"scopeVersion,omitempty"`
	TraceID            string         `json:"traceId,omitempty"`
	SpanID             string         `json:"spanId,omitempty"`
	ParentSpanID       string         `json:"parentSpanId,omitempty"`
	Name               string         `json:"name"`
	Kind               OTLPSpanKind   `json:"kind,omitempty"`
	StartTimeUnixNano  uint64         `json:"startTimeUnixNano,omitempty,string"`
	EndTimeUnixNano    uint64         `json:"endTimeUnixNano,omitempty,string"`
	SpanAttributes     []OTLPKeyValue `json:"spanAttributes,omitempty"`
	StatusCode         OTLPStatusCode `json:"statusCode,omitempty"`
	StatusMessage      string         `json:"statusMessage,omitempty"`
}
