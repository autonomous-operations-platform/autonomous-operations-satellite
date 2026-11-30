// Package otlp lets satellite collectors ingest OpenTelemetry Protocol (OTLP)
// telemetry over HTTP with one call.
//
// A collector calls Start from its Setup with the collector store and one or
// more endpoints. Each endpoint serves POST <BasePath>/<signal> for its
// signals, decodes OTLP JSON bodies into store.NewTelemetryRecord values,
// runs the signal's optional processor, and writes the result to the store.
//
// # Records
//
// Each record is one data point: a log record, a metric data point, or a
// span. Attributes are the resource's scalar attributes, overridden by the
// data point's own, plus these fields when present:
//
//   - logs: time_unix_nano, observed_time_unix_nano, trace_id, span_id
//   - metrics: time_unix_nano
//   - traces: trace_id, span_id
//
// Log bodies are not parsed, and no metric name, span name, or severity is
// added.
//
// The payload is a JSON envelope with keys resource, scope, and logRecord,
// metric, or span. It uses OTLP JSON encoding but holds one data point, so
// OTLP parsers cannot read it. A metric holds its kind key, such as gauge,
// with a single dataPoint. The envelope drops what the OTLP types here do
// not model: span events and links, aggregationTemporality, exemplars,
// flags, dropped counts, traceState, histogram and summary values, scope
// attributes, schemaUrl, and eventName.
//
// Values follow OTLP/JSON, the protobuf JSON mapping with integer enums.
// Any other value, such as a fractional integer or an enum name, rejects the
// whole request with 400.
//
// # Processors
//
// Each signal has an optional processor: LogsProcessor, MetricsProcessor,
// or TracesProcessor. It gets the records and a typed slice with the fields
// attributes lack, such as the log body or the metric value.
//
// Processors MUST add metric name, span name, and severity attributes when
// observers filter on them. Otherwise cpu.state=user matches every metric
// with that dimension.
//
// # Listeners and responses
//
// Separate Start calls MAY use the same Addr string. They share one listener
// when their signal paths differ and their timeouts match. Different strings
// for one port, such as "localhost:4318" and "127.0.0.1:4318", do not share.
//
// Responses follow OTLP/HTTP: 200 with body {} on success, 400 for invalid
// bodies, 404 for unknown paths, 405 for wrong methods, 413 for oversized
// bodies, 415 for unsupported content types or encodings, 500 for processor
// errors, and 503 for store errors and stopping endpoints so exporters
// retry. Error bodies are JSON-encoded google.rpc.Status messages with a
// fixed message. They never carry internal error text, and the library
// never logs headers or payloads.
//
// Only OTLP JSON is supported, optionally gzip-encoded.
package otlp
