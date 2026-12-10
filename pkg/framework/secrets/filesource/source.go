// Package filesource is a secrets.SecretSource backed by a local JSON file.
// Values are base64-encoded; the file itself may be AES-256-GCM encrypted
// (see Encrypt and LoadEncrypted) so secrets are protected at rest.
//
// # File format
//
// A JSON object whose keys are secret IDs and whose values are base64:
//
//	{
//	  "aos/doris#password": "czNjcjN0",
//	  "aos/doris#user":     "cm9vdA=="
//	}
//
// It lives in its own package so importing the core secrets package stays
// dependency-light. Only satellite wiring (main) imports this package.
package filesource

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/secrets"
)

// ErrNotFound means the file has no entry for the requested ID. A Chain uses it
// to fall through to the next source.
var ErrNotFound = errors.New("filesource: id not found")

// Source reads secrets from a pre-loaded file.
type Source struct {
	secrets map[string]string
}

var _ secrets.SecretSource = (*Source)(nil)

// Load reads a plaintext secret file and returns a Source.
func Load(path string) (*Source, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("filesource: read %q: %w", path, err)
	}
	return parse(data)
}

// LoadEncrypted reads an AES-256-GCM envelope produced by Encrypt, decrypts it
// with passphrase, and returns a Source. The passphrase is typically supplied
// from an environment variable at bootup.
func LoadEncrypted(path string, passphrase []byte) (*Source, error) {
	blob, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("filesource: read %q: %w", path, err)
	}
	data, err := decrypt(blob, passphrase)
	if err != nil {
		return nil, err
	}
	return parse(data)
}

func parse(data []byte) (*Source, error) {
	var raw map[string]string
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("filesource: decode secrets: %w", err)
	}
	secretsMap := make(map[string]string, len(raw))
	for id, encoded := range raw {
		decoded, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return nil, fmt.Errorf("filesource: decode value for %q: %w", id, err)
		}
		secretsMap[id] = string(decoded)
	}
	return &Source{secrets: secretsMap}, nil
}

// Fetch implements secrets.SecretSource. It returns ErrNotFound when the ID is
// absent. Errors never contain a secret value.
func (s *Source) Fetch(_ context.Context, id string) (string, error) {
	v, ok := s.secrets[id]
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrNotFound, id)
	}
	return v, nil
}
