// Package vault is a sample secrets.SecretSource backed by the HashiCorp Vault
// KV version 2 secrets engine. It also works with OpenBao, which keeps the same API.
//
// It lives in its own package so that importing the core secrets package does
// not pull in the Vault client. Only satellite wiring (main) imports this
// package. Components MUST NOT.
package vault

import (
	"context"
	"errors"
	"fmt"
	"strings"

	vaultapi "github.com/hashicorp/vault/api"

	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/secrets"
)

// DefaultField is the KV field read when a secret ID has no "#field" suffix.
const DefaultField = "value"

var (
	// ErrInvalidID means the secret ID has no usable KV path.
	ErrInvalidID = errors.New("vault: invalid secret ID")
	// ErrFieldNotFound means the KV secret exists but does not have the requested field.
	ErrFieldNotFound = errors.New("vault: field not found in secret")
	// ErrFieldNotString means the requested field exists but is not a string.
	ErrFieldNotString = errors.New("vault: field is not a string")
)

// Source reads secrets from one KV v2 mount.
//
// A secret ID has the form "path/in/mount" or "path/in/mount#field". Without a
// field it reads DefaultField. For example, with mount "secret", the ID
// "db/prod#password" reads the "password" field of the KV secret at "db/prod".
//
// Source does not cache values: every Fetch calls Vault. It is safe for
// concurrent use because the underlying client is.
type Source struct {
	kv *vaultapi.KVv2
}

var _ secrets.SecretSource = (*Source)(nil)

// New returns a Source that uses client to read from the KV v2 engine mounted
// at mount. The caller owns authentication: set the token or run a login on
// the client before use, and renew it as your Vault auth method requires.
func New(client *vaultapi.Client, mount string) *Source {
	return &Source{kv: client.KVv2(mount)}
}

// NewFromEnv builds a client from the standard Vault environment variables
// (VAULT_ADDR, VAULT_TOKEN, VAULT_CACERT, and so on) and returns a Source for
// the given KV v2 mount. Never hardcode a token. Supply it from the environment
// or from another auth method.
func NewFromEnv(mount string) (*Source, error) {
	client, err := vaultapi.NewClient(vaultapi.DefaultConfig())
	if err != nil {
		return nil, fmt.Errorf("vault: create client: %w", err)
	}
	return New(client, mount), nil
}

// Fetch implements secrets.SecretSource. Errors never contain the secret value.
func (s *Source) Fetch(ctx context.Context, id string) (string, error) {
	path, field := splitID(id)
	if path == "" {
		return "", fmt.Errorf("%w: %q", ErrInvalidID, id)
	}

	secret, err := s.kv.Get(ctx, path)
	if err != nil {
		return "", fmt.Errorf("vault: read %q: %w", path, err)
	}

	raw, ok := secret.Data[field]
	if !ok {
		return "", fmt.Errorf("%w: %q in %q", ErrFieldNotFound, field, path)
	}
	value, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("%w: %q in %q", ErrFieldNotString, field, path)
	}
	return value, nil
}

// splitID splits "path#field" at the first '#'. The field defaults to DefaultField.
func splitID(id string) (path, field string) {
	path, field, found := strings.Cut(id, "#")
	if !found || field == "" {
		field = DefaultField
	}
	return strings.Trim(path, "/"), field
}
