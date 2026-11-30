package otlp

// OTLPAnyValue is a decoded OTLP AnyValue. At most one field is set.
type OTLPAnyValue struct {
	String *string
	Int    *int64
	Double *float64 // may be NaN or ±Inf
	Bool   *bool
	Array  []OTLPAnyValue // non-nil for an arrayValue, even when empty
	KVList []OTLPKeyValue // non-nil for a kvlistValue, even when empty
	Bytes  []byte         // decoded from base64; non-nil for a bytesValue
}

// OTLPKeyValue is one OTLP attribute.
type OTLPKeyValue struct {
	Key   string
	Value OTLPAnyValue
}

// OTLPLogRecord is one log record with its resource and scope.
// It shares ResourceAttributes with its resource's other entries, so it is
// read-only.
type OTLPLogRecord struct {
	ResourceAttributes   []OTLPKeyValue
	ScopeName            string
	ScopeVersion         string
	TimeUnixNano         *uint64 // nil when absent
	ObservedTimeUnixNano *uint64 // nil when absent
	SeverityNumber       int32
	SeverityText         string
	Body                 OTLPAnyValue
	RecordAttributes     []OTLPKeyValue
	TraceID              string
	SpanID               string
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
	ResourceAttributes  []OTLPKeyValue
	ScopeName           string
	ScopeVersion        string
	MetricName          string
	MetricDescription   string
	MetricUnit          string
	MetricKind          OTLPMetricKind
	DataPointAttributes []OTLPKeyValue
	TimeUnixNano        *uint64 // nil when absent
	StartTimeUnixNano   uint64
	AsDouble            *float64 // gauge and sum only; may be NaN or ±Inf
	AsInt               *int64   // gauge and sum only
	IsMonotonic         bool     // sum only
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
	ResourceAttributes []OTLPKeyValue
	ScopeName          string
	ScopeVersion       string
	TraceID            string
	SpanID             string
	ParentSpanID       string
	Name               string
	Kind               OTLPSpanKind
	StartTimeUnixNano  uint64
	EndTimeUnixNano    uint64
	SpanAttributes     []OTLPKeyValue
	StatusCode         OTLPStatusCode
	StatusMessage      string
}
