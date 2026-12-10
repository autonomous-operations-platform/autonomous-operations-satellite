package vault_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	vaultapi "github.com/hashicorp/vault/api"

	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/secrets"
	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/secrets/vault"
)

const testToken = "test-token"

// fakeVault serves the KV v2 read endpoint: GET /v1/<mount>/data/<path>.
type fakeVault struct {
	mu      sync.Mutex
	secrets map[string]map[string]any // "mount/path" -> data
	tokens  []string
	paths   []string
}

func (f *fakeVault) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.tokens = append(f.tokens, r.Header.Get("X-Vault-Token"))
	f.paths = append(f.paths, r.URL.Path)
	f.mu.Unlock()

	rest, ok := strings.CutPrefix(r.URL.Path, "/v1/")
	if !ok {
		http.NotFound(w, r)
		return
	}
	mount, path, _ := strings.Cut(rest, "/data/")
	data, ok := f.secrets[mount+"/"+path]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"errors":[]}`))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	body := `{"data":{"data":{`
	first := true
	for k, v := range data {
		if !first {
			body += ","
		}
		first = false
		switch val := v.(type) {
		case string:
			body += `"` + k + `":"` + val + `"`
		default:
			body += `"` + k + `":42`
		}
	}
	body += `},"metadata":{"version":1}}}`
	_, _ = w.Write([]byte(body))
}

func newSource(t *testing.T, fv *fakeVault) *vault.Source {
	t.Helper()
	srv := httptest.NewServer(fv)
	t.Cleanup(srv.Close)

	cfg := vaultapi.DefaultConfig()
	cfg.Address = srv.URL
	cfg.MaxRetries = 0
	client, err := vaultapi.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	client.SetToken(testToken)
	return vault.New(client, "secret")
}

func TestFetch(t *testing.T) {
	fv := &fakeVault{secrets: map[string]map[string]any{
		"secret/db/prod":  {"password": "hunter2", "user": "app"},
		"secret/api/key":  {"value": "default-field"},
		"secret/numeric":  {"n": 42},
		"secret/with/dir": {"value": "x"},
	}}
	src := newSource(t, fv)
	ctx := context.Background()

	tests := []struct {
		name    string
		id      string
		want    string
		wantErr error
	}{
		{name: "explicit field", id: "db/prod#password", want: "hunter2"},
		{name: "other field", id: "db/prod#user", want: "app"},
		{name: "default field", id: "api/key", want: "default-field"},
		{name: "empty field suffix uses default", id: "api/key#", want: "default-field"},
		{name: "slashes trimmed", id: "/with/dir/", want: "x"},
		{name: "missing field", id: "db/prod#nope", wantErr: vault.ErrFieldNotFound},
		{name: "non-string field", id: "numeric#n", wantErr: vault.ErrFieldNotString},
		{name: "missing secret", id: "does/not/exist", wantErr: vaultapi.ErrSecretNotFound},
		{name: "empty id", id: "", wantErr: vault.ErrInvalidID},
		{name: "only field", id: "#password", wantErr: vault.ErrInvalidID},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := src.Fetch(ctx, tt.id)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				if got != "" {
					t.Errorf("value = %q, want empty on error", got)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("Fetch = (%q, %v), want (%q, nil)", got, err, tt.want)
			}
		})
	}

	fv.mu.Lock()
	defer fv.mu.Unlock()
	for _, tok := range fv.tokens {
		if tok != testToken {
			t.Errorf("request sent token %q, want %q", tok, testToken)
		}
	}
}

func TestFetch_ErrorsNeverContainValue(t *testing.T) {
	fv := &fakeVault{secrets: map[string]map[string]any{
		"secret/db": {"password": "hunter2-very-secret"},
	}}
	src := newSource(t, fv)

	_, err := src.Fetch(context.Background(), "db#missing")
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "hunter2-very-secret") {
		t.Errorf("error leaks the secret value: %v", err)
	}
}

func TestFetch_ServerError_Wrapped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"errors":["permission denied"]}`))
	}))
	t.Cleanup(srv.Close)

	cfg := vaultapi.DefaultConfig()
	cfg.Address = srv.URL
	cfg.MaxRetries = 0
	client, err := vaultapi.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	src := vault.New(client, "secret")

	_, err = src.Fetch(context.Background(), "db#password")
	var respErr *vaultapi.ResponseError
	if !errors.As(err, &respErr) || respErr.StatusCode != http.StatusForbidden {
		t.Fatalf("err = %v, want a wrapped 403 ResponseError", err)
	}
}

func TestFetch_ContextCanceled(t *testing.T) {
	src := newSource(t, &fakeVault{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := src.Fetch(ctx, "db#password"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestNewFromEnv(t *testing.T) {
	t.Setenv("VAULT_ADDR", "http://127.0.0.1:1")
	t.Setenv("VAULT_TOKEN", testToken)

	src, err := vault.NewFromEnv("secret")
	if err != nil || src == nil {
		t.Fatalf("NewFromEnv = (%v, %v), want a Source", src, err)
	}
}

func TestNewFromEnv_InvalidAddress(t *testing.T) {
	t.Setenv("VAULT_ADDR", "://bad")

	if _, err := vault.NewFromEnv("secret"); err == nil {
		t.Fatal("expected error for invalid VAULT_ADDR")
	}
}

// TestSourceWorksAsSecretScopeBackend wires the Vault source behind a real
// SecretScope, as satellite.Run does.
func TestSourceWorksAsSecretScopeBackend(t *testing.T) {
	fv := &fakeVault{secrets: map[string]map[string]any{
		"secret/db":    {"password": "hunter2"},
		"secret/other": {"value": "not-yours"},
	}}
	src := newSource(t, fv)

	scope := secrets.NewSecretScope("operator", "op", declares{"db#password"}, src, nil)

	if got, err := scope.Get(context.Background(), "db#password"); err != nil || got != "hunter2" {
		t.Fatalf("Get declared = (%q, %v), want (\"hunter2\", nil)", got, err)
	}
	if _, err := scope.Get(context.Background(), "other"); !errors.Is(err, secrets.ErrNotDeclared) {
		t.Fatalf("Get undeclared err = %v, want ErrNotDeclared", err)
	}

	fv.mu.Lock()
	defer fv.mu.Unlock()
	for _, p := range fv.paths {
		if strings.Contains(p, "other") {
			t.Errorf("Vault was asked for an undeclared secret: %s", p)
		}
	}
}

type declares []string

func (d declares) RequiredSecretIds() []string { return d }
