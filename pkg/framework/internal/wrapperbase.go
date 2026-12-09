package wrapperbase

import (
	"context"

	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/store"
)

// WrapperBase holds the fields and query methods shared by all store wrappers.
// Embed it in a wrapper struct and call NewWrapper to initialise it.
type WrapperBase struct {
	Inner store.Store
	IDGen func() store.RecordID
}

func (w *WrapperBase) NewID() store.RecordID {
	if w.IDGen != nil {
		return w.IDGen()
	}
	return store.NewID()
}

func (w *WrapperBase) QueryTelemetryByTime(ctx context.Context, q store.ValidatedTelemetryTimeRangeQuery) (store.QueryResult[store.TelemetryRecord], error) {
	return w.Inner.QueryTelemetryByTime(ctx, q)
}

func (w *WrapperBase) QueryTelemetryFromCursor(ctx context.Context, q store.ValidatedTelemetryCursorQuery) (store.QueryResult[store.TelemetryRecord], error) {
	return w.Inner.QueryTelemetryFromCursor(ctx, q)
}
