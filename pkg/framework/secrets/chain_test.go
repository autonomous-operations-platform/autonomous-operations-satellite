package secrets_test

import (
	"context"
	"errors"
	"testing"

	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/secrets"
)

type stubSource struct {
	val string
	err error
}

func (s stubSource) Fetch(context.Context, string) (string, error) {
	return s.val, s.err
}

func TestChain_FirstSucceeds(t *testing.T) {
	c := secrets.Chain{stubSource{val: "first"}, stubSource{val: "second"}}
	v, err := c.Fetch(context.Background(), "id")
	if err != nil || v != "first" {
		t.Fatalf("got %q %v", v, err)
	}
}

func TestChain_FallsThrough(t *testing.T) {
	c := secrets.Chain{stubSource{err: errors.New("down")}, stubSource{val: "fallback"}}
	v, err := c.Fetch(context.Background(), "id")
	if err != nil || v != "fallback" {
		t.Fatalf("got %q %v", v, err)
	}
}

func TestChain_AllFail_LastError(t *testing.T) {
	last := errors.New("last")
	c := secrets.Chain{stubSource{err: errors.New("first")}, stubSource{err: last}}
	if _, err := c.Fetch(context.Background(), "id"); !errors.Is(err, last) {
		t.Fatalf("want last error, got %v", err)
	}
}

func TestChain_Empty_ErrNoSource(t *testing.T) {
	if _, err := (secrets.Chain{}).Fetch(context.Background(), "id"); !errors.Is(err, secrets.ErrNoSource) {
		t.Fatalf("want ErrNoSource, got %v", err)
	}
}
