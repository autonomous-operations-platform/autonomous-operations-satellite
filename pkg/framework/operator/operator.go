package operator

import (
	"context"
	"log/slog"

	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/secrets"
	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/store"
)

type Operator interface {
	secrets.SecretRequestor
	Name() string
	Filter() store.InsightFilter
	// The logger is pre-scoped with component=operator and name=Name(); use it
	// in preference to slog.Default(). sec returns only the secrets declared by
	// RequiredSecretIds; every request is audited.
	Execute(ctx context.Context, logger *slog.Logger, insight store.Insight, s store.OperatorStore, sec secrets.Getter) error
}
