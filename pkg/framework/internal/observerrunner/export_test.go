package observerrunner

import (
	"log/slog"

	wrapperbase "github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/internal"
	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/store"
)

func NewStoreWrapper(inner store.Store, observerName string) store.ObserverStore {
	return &storeWrapper{WrapperBase: wrapperbase.WrapperBase{Inner: inner}, observerName: observerName, logger: slog.Default()}
}

func NewStoreWrapperWithIDGenerator(inner store.Store, observerName string, idGen func() store.RecordID) store.ObserverStore {
	return &storeWrapper{WrapperBase: wrapperbase.WrapperBase{Inner: inner, IDGen: idGen}, observerName: observerName, logger: slog.Default()}
}
