package wrapperbase_test

import (
	"context"
	"errors"
	"testing"
	"time"

	wrapperbase "github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/internal"
	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/store"
)

// ---------------------------------------------------------------------------
// Minimal store.Store stub — only the two query methods matter here.
// ---------------------------------------------------------------------------

type stubStore struct {
	timeResult  store.QueryResult[store.TelemetryRecord]
	timeErr     error
	cursorResult store.QueryResult[store.TelemetryRecord]
	cursorErr   error

	gotTimeQuery   store.ValidatedTelemetryTimeRangeQuery
	gotCursorQuery store.ValidatedTelemetryCursorQuery
}

func (s *stubStore) QueryTelemetryByTime(_ context.Context, q store.ValidatedTelemetryTimeRangeQuery) (store.QueryResult[store.TelemetryRecord], error) {
	s.gotTimeQuery = q
	return s.timeResult, s.timeErr
}
func (s *stubStore) QueryTelemetryFromCursor(_ context.Context, q store.ValidatedTelemetryCursorQuery) (store.QueryResult[store.TelemetryRecord], error) {
	s.gotCursorQuery = q
	return s.cursorResult, s.cursorErr
}
func (s *stubStore) AddTelemetry(context.Context, []store.TelemetryRecord) error  { return nil }
func (s *stubStore) SubscribeTelemetry(context.Context, store.TelemetryFilter) (<-chan store.TelemetryRecord, error) {
	return nil, nil
}
func (s *stubStore) AddInsight(context.Context, store.Insight) error { return nil }
func (s *stubStore) SubscribeInsights(context.Context, store.InsightFilter) (<-chan store.Insight, error) {
	return nil, nil
}
func (s *stubStore) AddActionLog(context.Context, store.ActionLog) error           { return nil }
func (s *stubStore) AddRecordedAction(context.Context, store.RecordedAction) error { return nil }
func (s *stubStore) Close()                                                        {}

// ---------------------------------------------------------------------------
// NewID
// ---------------------------------------------------------------------------

func TestNewID_DefaultsToUUIDv7(t *testing.T) {
	w := wrapperbase.WrapperBase{Inner: &stubStore{}}
	id := w.NewID()
	if id == "" {
		t.Fatal("NewID returned empty ID")
	}
}

func TestNewID_UsesIDGenWhenSet(t *testing.T) {
	const fixed store.RecordID = "fixed-id"
	w := wrapperbase.WrapperBase{
		Inner: &stubStore{},
		IDGen: func() store.RecordID { return fixed },
	}
	if got := w.NewID(); got != fixed {
		t.Fatalf("want %q, got %q", fixed, got)
	}
}

// ---------------------------------------------------------------------------
// QueryTelemetryByTime
// ---------------------------------------------------------------------------

func TestQueryTelemetryByTime_ForwardsToInner(t *testing.T) {
	want := store.QueryResult[store.TelemetryRecord]{Records: []store.TelemetryRecord{{ID: "r1"}}}
	stub := &stubStore{timeResult: want}
	w := wrapperbase.WrapperBase{Inner: stub}

	q, err := store.TelemetryTimeRangeQuery{
		Start:     time.UnixMilli(1),
		End:       time.UnixMilli(2),
		TimeField: store.ByReceivedAt,
	}.Validate()
	if err != nil {
		t.Fatal(err)
	}

	got, err := w.QueryTelemetryByTime(context.Background(), q)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got.Records) != 1 || got.Records[0].ID != "r1" {
		t.Errorf("result not forwarded: got %+v", got)
	}
	if !stub.gotTimeQuery.Inner().Start.Equal(q.Inner().Start) {
		t.Errorf("inner did not receive the query")
	}
}

func TestQueryTelemetryByTime_ForwardsError(t *testing.T) {
	sentinel := errors.New("store error")
	w := wrapperbase.WrapperBase{Inner: &stubStore{timeErr: sentinel}}

	q, _ := store.TelemetryTimeRangeQuery{Start: time.UnixMilli(1), TimeField: store.BySourceTime}.Validate()
	if _, err := w.QueryTelemetryByTime(context.Background(), q); !errors.Is(err, sentinel) {
		t.Fatalf("want sentinel error, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// QueryTelemetryFromCursor
// ---------------------------------------------------------------------------

func TestQueryTelemetryFromCursor_ForwardsToInner(t *testing.T) {
	want := store.QueryResult[store.TelemetryRecord]{Records: []store.TelemetryRecord{{ID: "r2"}}}
	stub := &stubStore{cursorResult: want}
	w := wrapperbase.WrapperBase{Inner: stub}

	q, err := store.TelemetryCursorQuery{Count: 5}.Validate()
	if err != nil {
		t.Fatal(err)
	}

	got, err := w.QueryTelemetryFromCursor(context.Background(), q)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got.Records) != 1 || got.Records[0].ID != "r2" {
		t.Errorf("result not forwarded: got %+v", got)
	}
	if stub.gotCursorQuery.Inner().Count != q.Inner().Count {
		t.Errorf("inner did not receive the query")
	}
}

func TestQueryTelemetryFromCursor_ForwardsError(t *testing.T) {
	sentinel := errors.New("store error")
	w := wrapperbase.WrapperBase{Inner: &stubStore{cursorErr: sentinel}}

	q, _ := store.TelemetryCursorQuery{Count: 1}.Validate()
	if _, err := w.QueryTelemetryFromCursor(context.Background(), q); !errors.Is(err, sentinel) {
		t.Fatalf("want sentinel error, got %v", err)
	}
}
