package storebase

import (
	"context"

	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/store"
)

// Wrapper holds the fields and query methods shared by all store wrappers.
// Embed it in a wrapper struct and call NewWrapper to initialise it.
type Wrapper struct {
	Inner store.Store
	IDGen func() store.RecordID
}

func (w *Wrapper) NewID() store.RecordID {
	if w.IDGen != nil {
		return w.IDGen()
	}
	return store.NewID()
}

func (w *Wrapper) QueryTelemetryByTime(ctx context.Context, q store.ValidatedTelemetryTimeRangeQuery) (store.QueryResult[store.TelemetryRecord], error) {
	return w.Inner.QueryTelemetryByTime(ctx, q)
}

func (w *Wrapper) QueryTelemetryFromCursor(ctx context.Context, q store.ValidatedTelemetryCursorQuery) (store.QueryResult[store.TelemetryRecord], error) {
	return w.Inner.QueryTelemetryFromCursor(ctx, q)
}
