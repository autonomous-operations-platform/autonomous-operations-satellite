package store

import (
	"fmt"
	"time"
)

// TelemetryTimeField selects which timestamp column a time-range query filters and orders by
type TelemetryTimeField string

const (
	// ByReceivedAt filters by when the framework ingested the record.
	ByReceivedAt TelemetryTimeField = "received_at"
	// BySourceTime filters by when the source observed the event.
	BySourceTime TelemetryTimeField = "source_time"
)

type TelemetryTimeRangeQuery struct {
	Start      time.Time
	End        time.Time
	Attributes map[string]string
	TimeField  TelemetryTimeField
}

// ValidatedTelemetryTimeRangeQuery is the proof that Validate was called.
// It can only be constructed via TelemetryTimeRangeQuery.Validate.
type ValidatedTelemetryTimeRangeQuery struct {
	q TelemetryTimeRangeQuery
}

func (v ValidatedTelemetryTimeRangeQuery) Inner() TelemetryTimeRangeQuery { return v.q }

func (q TelemetryTimeRangeQuery) Validate() (ValidatedTelemetryTimeRangeQuery, error) {
	if q.Start.IsZero() && q.End.IsZero() {
		return ValidatedTelemetryTimeRangeQuery{}, fmt.Errorf("TelemetryTimeRangeQuery: both Start and End are zero")
	}
	if !q.End.IsZero() && q.Start.After(q.End) {
		return ValidatedTelemetryTimeRangeQuery{}, fmt.Errorf("TelemetryTimeRangeQuery: Start (%v) is after End (%v)", q.Start, q.End)
	}
	switch q.TimeField {
	case ByReceivedAt, BySourceTime:
	default:
		return ValidatedTelemetryTimeRangeQuery{}, fmt.Errorf("TelemetryTimeRangeQuery: unknown TimeField %q", q.TimeField)
	}
	return ValidatedTelemetryTimeRangeQuery{q}, nil
}

type TelemetryCursorQuery struct {
	AfterID    RecordID
	Count      int
	Attributes map[string]string
}

// ValidatedTelemetryCursorQuery is the proof that Validate was called.
// It can only be constructed via TelemetryCursorQuery.Validate.
type ValidatedTelemetryCursorQuery struct {
	q TelemetryCursorQuery
}

func (v ValidatedTelemetryCursorQuery) Inner() TelemetryCursorQuery { return v.q }

func (q TelemetryCursorQuery) Validate() (ValidatedTelemetryCursorQuery, error) {
	if q.Count <= 0 {
		return ValidatedTelemetryCursorQuery{}, fmt.Errorf("TelemetryCursorQuery: Count must be > 0, got %d", q.Count)
	}
	return ValidatedTelemetryCursorQuery{q}, nil
}

type QueryResult[T any] struct {
	Records    []T      `json:"records"`
	NextCursor RecordID `json:"next_cursor,omitempty"`
}
