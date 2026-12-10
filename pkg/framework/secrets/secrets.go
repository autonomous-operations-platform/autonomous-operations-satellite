package secrets

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
)

// SecretRequestor is implemented by every component. It declares the secret
// IDs the component may request. Requests for any other ID are denied.
type SecretRequestor interface {
	RequiredSecretIds() []string
}

// SecretSource is the privileged secret backend. Downstream satellites
// implement it (for example for OpenBao, HashiCorp Vault, or an encrypted
// file). Only the satellite wiring holds a SecretSource. Components MUST NOT
// receive one. Implementations MUST be safe for concurrent use.
type SecretSource interface {
	Fetch(ctx context.Context, id string) (string, error)
}

// Getter is the narrow interface components receive to read their declared secrets.
type Getter interface {
	Get(ctx context.Context, id string) (string, error)
}

var (
	// ErrNotDeclared means the component requested an ID that is not in its RequiredSecretIds list.
	ErrNotDeclared = errors.New("secrets: secret not declared in RequiredSecretIds")
	// ErrNoSource means no SecretSource is configured.
	ErrNoSource = errors.New("secrets: no secret source configured")
)

// SecretScope is a Getter bound to one component. It allows only the IDs the
// component declared when the scope was created. It audits every request and
// never logs secret values. It is safe for concurrent use.
type SecretScope struct {
	allowed map[string]struct{}
	src     SecretSource
	log     *slog.Logger
}

var _ Getter = (*SecretScope)(nil)

// NewSecretScope snapshots req.RequiredSecretIds() once, so the component cannot
// widen its allowlist later. A nil src is allowed: every permitted Get then
// returns ErrNoSource. A nil log falls back to slog.Default().
func NewSecretScope(kind, name string, req SecretRequestor, src SecretSource, log *slog.Logger) *SecretScope {
	if log == nil {
		log = slog.Default()
	}
	ids := req.RequiredSecretIds()
	allowed := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		allowed[id] = struct{}{}
	}
	return &SecretScope{
		allowed: allowed,
		src:     src,
		log:     log.With("component", kind, "name", name),
	}
}

// Get returns the secret with the given ID. It denies IDs that the component
// did not declare. The framework does not cache values.
func (s *SecretScope) Get(ctx context.Context, id string) (string, error) {
	if _, ok := s.allowed[id]; !ok {
		s.log.WarnContext(ctx, "secret access denied", "secret_id", id)
		return "", fmt.Errorf("%w: %q", ErrNotDeclared, id)
	}

	s.log.InfoContext(ctx, "secret requested", "secret_id", id)
	if s.src == nil {
		msg := fmt.Errorf("secret %q: %w", id, ErrNoSource)
		s.log.ErrorContext(ctx, msg.Error())
		return "", msg
	}
	v, err := s.src.Fetch(ctx, id)
	if err != nil {
		msg := fmt.Errorf("secret %q: %w", id, err)
		s.log.ErrorContext(ctx, msg.Error())
		return "", msg
	}
	s.log.InfoContext(ctx, "secret provided", "secret_id", id)
	return v, nil
}
