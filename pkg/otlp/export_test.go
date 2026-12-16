package otlp

import (
	"log/slog"
	"net/http"

	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/store"
)

// NewHandler exposes newHandler to the otlp_test package.
func NewHandler(ep Endpoint, st store.CollectorStore, logger *slog.Logger) http.Handler {
	return newHandler(ep, st, logger)
}
