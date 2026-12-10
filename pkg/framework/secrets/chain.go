package secrets

import "context"

// Chain is a SecretSource that tries each backend in order and returns the
// first successful Fetch. When every backend fails it returns the last error,
// or ErrNoSource when the chain is empty. Put the primary source first (for
// example Vault) and a fallback last (for example an encrypted file).
type Chain []SecretSource

var _ SecretSource = (Chain)(nil)

func (c Chain) Fetch(ctx context.Context, id string) (string, error) {
	var last error = ErrNoSource
	for _, s := range c {
		v, err := s.Fetch(ctx, id)
		if err == nil {
			return v, nil
		}
		last = err
	}
	return "", last
}
