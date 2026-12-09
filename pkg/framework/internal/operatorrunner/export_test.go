package operatorrunner

import (
	"log/slog"

	wrapperbase "github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/internal"
	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/operator"
	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/store"
)

func NewStoreWrapper(inner store.Store) store.OperatorStore {
	return &storeWrapper{WrapperBase: wrapperbase.WrapperBase{Inner: inner}, logger: slog.Default()}
}

func NewStoreWrapperWithIDGenerator(inner store.Store, idGen func() store.RecordID) store.OperatorStore {
	return &storeWrapper{WrapperBase: wrapperbase.WrapperBase{Inner: inner, IDGen: idGen}, logger: slog.Default()}
}

func NewWithIDGenerator(s store.Store, op operator.Operator, idGen func() store.RecordID) *Runner {
	r := New(s, op)
	r.idGen = idGen
	return r
}
