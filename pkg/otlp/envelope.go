package otlp

import "encoding/json"

// envelope is one record's payload. It uses OTLP JSON names and encodings,
// but the singular logRecord, span, and dataPoint keys are our own shape.
type envelope struct {
	Resource  json.RawMessage `json:"resource"`
	Scope     scope           `json:"scope"`
	LogRecord *jsonLogRecord  `json:"logRecord,omitempty"`
	Metric    *jsonMetric     `json:"metric,omitempty"`
	Span      *jsonSpan       `json:"span,omitempty"`
}

type jsonResource struct {
	Attributes []jsonKeyValue `json:"attributes,omitempty"`
}

type jsonAnyValue struct {
	StringValue *string          `json:"stringValue,omitempty"`
	IntValue    *int64           `json:"intValue,omitempty,string"`
	DoubleValue *otlpDouble      `json:"doubleValue,omitempty"`
	BoolValue   *bool            `json:"boolValue,omitempty"`
	ArrayValue  *jsonArrayValue  `json:"arrayValue,omitempty"`
	KvlistValue *jsonKVListValue `json:"kvlistValue,omitempty"`
	BytesValue  *[]byte          `json:"bytesValue,omitempty"`
}

type jsonArrayValue struct {
	Values []jsonAnyValue `json:"values"`
}

type jsonKVListValue struct {
	Values []jsonKeyValue `json:"values"`
}

type jsonKeyValue struct {
	Key   string       `json:"key"`
	Value jsonAnyValue `json:"value"`
}

type jsonLogRecord struct {
	TimeUnixNano         uint64         `json:"timeUnixNano,omitempty,string"`
	ObservedTimeUnixNano uint64         `json:"observedTimeUnixNano,omitempty,string"`
	SeverityNumber       int32          `json:"severityNumber,omitempty"`
	SeverityText         string         `json:"severityText,omitempty"`
	Body                 jsonAnyValue   `json:"body"`
	Attributes           []jsonKeyValue `json:"attributes,omitempty"`
	TraceID              string         `json:"traceId,omitempty"`
	SpanID               string         `json:"spanId,omitempty"`
}

// jsonMetric sets exactly one kind field.
type jsonMetric struct {
	Name                 string          `json:"name"`
	Description          string          `json:"description,omitempty"`
	Unit                 string          `json:"unit,omitempty"`
	Gauge                *jsonMetricData `json:"gauge,omitempty"`
	Sum                  *jsonMetricData `json:"sum,omitempty"`
	Histogram            *jsonMetricData `json:"histogram,omitempty"`
	ExponentialHistogram *jsonMetricData `json:"exponentialHistogram,omitempty"`
	Summary              *jsonMetricData `json:"summary,omitempty"`
}

type jsonMetricData struct {
	DataPoint   jsonDataPoint `json:"dataPoint"`
	IsMonotonic *bool         `json:"isMonotonic,omitempty"` // sum only
}

type jsonDataPoint struct {
	Attributes        []jsonKeyValue `json:"attributes,omitempty"`
	StartTimeUnixNano uint64         `json:"startTimeUnixNano,omitempty,string"`
	TimeUnixNano      uint64         `json:"timeUnixNano,omitempty,string"`
	AsDouble          *otlpDouble    `json:"asDouble,omitempty"`
	AsInt             *int64         `json:"asInt,omitempty,string"`
}

type jsonSpan struct {
	TraceID           string         `json:"traceId,omitempty"`
	SpanID            string         `json:"spanId,omitempty"`
	ParentSpanID      string         `json:"parentSpanId,omitempty"`
	Name              string         `json:"name"`
	Kind              OTLPSpanKind   `json:"kind,omitempty"`
	StartTimeUnixNano uint64         `json:"startTimeUnixNano,omitempty,string"`
	EndTimeUnixNano   uint64         `json:"endTimeUnixNano,omitempty,string"`
	Attributes        []jsonKeyValue `json:"attributes,omitempty"`
	Status            jsonStatus     `json:"status"`
}

type jsonStatus struct {
	Message string         `json:"message,omitempty"`
	Code    OTLPStatusCode `json:"code,omitempty"`
}

func toJSONValue(v OTLPAnyValue) jsonAnyValue {
	j := jsonAnyValue{
		StringValue: v.String,
		IntValue:    v.Int,
		DoubleValue: (*otlpDouble)(v.Double),
		BoolValue:   v.Bool,
	}
	if v.Array != nil {
		j.ArrayValue = &jsonArrayValue{Values: make([]jsonAnyValue, len(v.Array))}
		for i, e := range v.Array {
			j.ArrayValue.Values[i] = toJSONValue(e)
		}
	}
	if v.KVList != nil {
		j.KvlistValue = &jsonKVListValue{Values: toJSONKVs(v.KVList)}
	}
	if v.Bytes != nil {
		j.BytesValue = &v.Bytes
	}
	return j
}

// toJSONKVs returns a non-nil slice, so an empty kvlistValue encodes as
// "values":[]. Attribute fields use omitempty, which skips empty slices.
func toJSONKVs(kvs []OTLPKeyValue) []jsonKeyValue {
	out := make([]jsonKeyValue, len(kvs))
	for i, kv := range kvs {
		out[i] = jsonKeyValue{Key: kv.Key, Value: toJSONValue(kv.Value)}
	}
	return out
}

func toJSONLogRecord(lr OTLPLogRecord) *jsonLogRecord {
	return &jsonLogRecord{
		TimeUnixNano:         lr.TimeUnixNano,
		ObservedTimeUnixNano: lr.ObservedTimeUnixNano,
		SeverityNumber:       lr.SeverityNumber,
		SeverityText:         lr.SeverityText,
		Body:                 toJSONValue(lr.Body),
		Attributes:           toJSONKVs(lr.RecordAttributes),
		TraceID:              lr.TraceID,
		SpanID:               lr.SpanID,
	}
}

func toJSONMetric(dp OTLPMetricDataPoint) *jsonMetric {
	of := &jsonMetricData{DataPoint: jsonDataPoint{
		Attributes:        toJSONKVs(dp.DataPointAttributes),
		StartTimeUnixNano: dp.StartTimeUnixNano,
		TimeUnixNano:      dp.TimeUnixNano,
		AsDouble:          (*otlpDouble)(dp.AsDouble),
		AsInt:             dp.AsInt,
	}}
	m := &jsonMetric{Name: dp.MetricName, Description: dp.MetricDescription, Unit: dp.MetricUnit}
	switch dp.MetricKind {
	case OTLPMetricKindGauge:
		m.Gauge = of
	case OTLPMetricKindSum:
		of.IsMonotonic = &dp.IsMonotonic
		m.Sum = of
	case OTLPMetricKindHistogram:
		m.Histogram = of
	case OTLPMetricKindExponentialHistogram:
		m.ExponentialHistogram = of
	case OTLPMetricKindSummary:
		m.Summary = of
	}
	return m
}

func toJSONSpan(sp OTLPSpan) *jsonSpan {
	return &jsonSpan{
		TraceID:           sp.TraceID,
		SpanID:            sp.SpanID,
		ParentSpanID:      sp.ParentSpanID,
		Name:              sp.Name,
		Kind:              sp.Kind,
		StartTimeUnixNano: sp.StartTimeUnixNano,
		EndTimeUnixNano:   sp.EndTimeUnixNano,
		Attributes:        toJSONKVs(sp.SpanAttributes),
		Status:            jsonStatus{Message: sp.StatusMessage, Code: sp.StatusCode},
	}
}
