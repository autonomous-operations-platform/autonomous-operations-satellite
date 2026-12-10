package collector

import (
	"context"
	"log/slog"

	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/secrets"
	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/store"
)

type Collector interface {
	secrets.SecretRequestor
	Name() string
	// Setup starts the collector's ingestion mechanism and returns immediately.
	// Push-based collectors register HTTP handlers; pull-based collectors start
	// a scheduled goroutine. The collector owns its lifecycle until ctx is cancelled.
	// The logger is pre-scoped with component=collector and name=Name(); use it
	// in preference to slog.Default(). sec returns only the secrets declared by
	// RequiredSecretIds; every request is audited.
	Setup(ctx context.Context, logger *slog.Logger, s store.CollectorStore, sec secrets.Getter)
}
