package observer

import (
	"context"
	"log/slog"

	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/secrets"
	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/store"
)

type Observer interface {
	secrets.SecretRequestor
	Name() string
	Filter() store.TelemetryFilter
	// The logger is pre-scoped with component=observer and name=Name(); use it
	// in preference to slog.Default(). sec returns only the secrets declared by
	// RequiredSecretIds; every request is audited.
	Detect(ctx context.Context, logger *slog.Logger, trigger store.TelemetryRecord, s store.ObserverStore, sec secrets.Getter) error
}
