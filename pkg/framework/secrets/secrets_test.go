package secrets_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/secrets"
)

type requestor struct{ ids []string }

func (r *requestor) RequiredSecretIds() []string { return r.ids }

type source struct {
	mu     sync.Mutex
	values map[string]string
	err    error
	calls  []string
}

func (s *source) Fetch(_ context.Context, id string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, id)
	if s.err != nil {
		return "", s.err
	}
	return s.values[id], nil
}

func (s *source) fetched() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.calls...)
}

// logBuf is a mutex-guarded buffer so concurrent Get calls can log safely.
type logBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *logBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func newLogger(b *logBuf) *slog.Logger { return slog.New(slog.NewTextHandler(b, nil)) }

func TestGet_DeclaredID_ReturnsValue(t *testing.T) {
	src := &source{values: map[string]string{"db": "s3cret"}}
	sc := secrets.NewSecretScope("operator", "op", &requestor{[]string{"db"}}, src, newLogger(&logBuf{}))

	got, err := sc.Get(context.Background(), "db")
	if err != nil || got != "s3cret" {
		t.Fatalf("Get = (%q, %v), want (\"s3cret\", nil)", got, err)
	}
}

func TestGet_UndeclaredID_DeniedWithoutFetch(t *testing.T) {
	src := &source{values: map[string]string{"other": "x"}}
	var lb logBuf
	sc := secrets.NewSecretScope("observer", "obs", &requestor{[]string{"db"}}, src, newLogger(&lb))

	got, err := sc.Get(context.Background(), "other")
	if !errors.Is(err, secrets.ErrNotDeclared) {
		t.Fatalf("err = %v, want ErrNotDeclared", err)
	}
	if got != "" {
		t.Errorf("value = %q, want empty on denial", got)
	}
	if calls := src.fetched(); len(calls) != 0 {
		t.Errorf("source called for denied ID: %v", calls)
	}
	log := lb.String()
	for _, want := range []string{"level=WARN", "secret access denied", "secret_id=other", "component=observer", "name=obs"} {
		if !strings.Contains(log, want) {
			t.Errorf("audit log missing %q:\n%s", want, log)
		}
	}
}

func TestGet_NoDeclaredIDs_DeniesEverything(t *testing.T) {
	src := &source{}
	sc := secrets.NewSecretScope("collector", "c", &requestor{}, src, newLogger(&logBuf{}))

	if _, err := sc.Get(context.Background(), "anything"); !errors.Is(err, secrets.ErrNotDeclared) {
		t.Fatalf("err = %v, want ErrNotDeclared", err)
	}
}

func TestGet_FetchError_WrappedAndAudited(t *testing.T) {
	boom := errors.New("backend down")
	src := &source{err: boom}
	var lb logBuf
	sc := secrets.NewSecretScope("operator", "op", &requestor{[]string{"db"}}, src, newLogger(&lb))

	_, err := sc.Get(context.Background(), "db")
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want it to wrap the source error", err)
	}
	if !strings.Contains(err.Error(), `"db"`) {
		t.Errorf("err = %q, want it to name the secret ID", err)
	}
	if !strings.Contains(lb.String(), "secret requested") {
		t.Errorf("failed fetch was not audited:\n%s", lb.String())
	}
}

func TestGet_NilSource_ReturnsErrNoSource(t *testing.T) {
	sc := secrets.NewSecretScope("operator", "op", &requestor{[]string{"db"}}, nil, newLogger(&logBuf{}))

	if _, err := sc.Get(context.Background(), "db"); !errors.Is(err, secrets.ErrNoSource) {
		t.Fatalf("err = %v, want ErrNoSource", err)
	}
}

func TestNewSecretScope_NilLogger_UsesDefault(t *testing.T) {
	src := &source{values: map[string]string{"db": "v"}}
	sc := secrets.NewSecretScope("operator", "op", &requestor{[]string{"db"}}, src, nil)

	if got, err := sc.Get(context.Background(), "db"); err != nil || got != "v" {
		t.Fatalf("Get = (%q, %v), want (\"v\", nil)", got, err)
	}
}

func TestSecretScope_SnapshotsDeclaredIDs(t *testing.T) {
	src := &source{values: map[string]string{"db": "v", "extra": "e"}}
	req := &requestor{[]string{"db"}}
	sc := secrets.NewSecretScope("operator", "op", req, src, newLogger(&logBuf{}))

	// The component widens its list after the scope was built.
	req.ids = append(req.ids, "extra")

	if _, err := sc.Get(context.Background(), "extra"); !errors.Is(err, secrets.ErrNotDeclared) {
		t.Fatalf("err = %v, want ErrNotDeclared for ID added after construction", err)
	}
}

func TestGet_AuditLogNeverContainsValue(t *testing.T) {
	const value = "hunter2-very-secret"
	src := &source{values: map[string]string{"db": value}}
	var lb logBuf
	sc := secrets.NewSecretScope("operator", "op", &requestor{[]string{"db"}}, src, newLogger(&lb))

	if _, err := sc.Get(context.Background(), "db"); err != nil {
		t.Fatal(err)
	}
	_, _ = sc.Get(context.Background(), "nope")

	log := lb.String()
	if !strings.Contains(log, "secret_id=db") {
		t.Errorf("audit log missing secret ID:\n%s", log)
	}
	if strings.Contains(log, value) {
		t.Errorf("audit log leaks the secret value:\n%s", log)
	}
}

func TestGet_Concurrent(t *testing.T) {
	src := &source{values: map[string]string{"db": "v"}}
	sc := secrets.NewSecretScope("operator", "op", &requestor{[]string{"db"}}, src, newLogger(&logBuf{}))

	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			if got, err := sc.Get(context.Background(), "db"); err != nil || got != "v" {
				t.Errorf("Get = (%q, %v)", got, err)
			}
			if _, err := sc.Get(context.Background(), "nope"); !errors.Is(err, secrets.ErrNotDeclared) {
				t.Errorf("err = %v, want ErrNotDeclared", err)
			}
		})
	}
	wg.Wait()
}
