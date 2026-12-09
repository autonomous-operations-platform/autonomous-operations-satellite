package observerrunner

import (
	"context"
	"fmt"
	"log/slog"

	wrapperbase "github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/internal"
	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/observer"
	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/store"
)

type Runner struct {
	observer observer.Observer
	store    store.Store
	logger   *slog.Logger
	ready    chan struct{}
}

func New(s store.Store, obs observer.Observer) *Runner {
	if s == nil {
		panic("observerrunner: store must not be nil")
	}
	if obs == nil {
		panic("observerrunner: observer must not be nil")
	}
	return &Runner{
		store:    s,
		observer: obs,
		logger:   slog.Default().With("component", "observer", "name", obs.Name()),
		ready:    make(chan struct{}),
	}
}

// Ready returns a channel that is closed once the runner has completed its
// subscribe call, successfully or not.
func (r *Runner) Ready() <-chan struct{} { return r.ready }

func (r *Runner) Run(ctx context.Context) error {
	f := r.observer.Filter()
	ch, err := r.store.SubscribeTelemetry(ctx, f)
	close(r.ready)
	if err != nil {
		return fmt.Errorf("observer %q: subscribe: %w", r.observer.Name(), err)
	}
	r.logger.InfoContext(ctx, "subscribed — waiting for telemetry", "signal", f.Signal, "attrs", f.Attributes)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case rec, ok := <-ch:
			if !ok {
				return nil
			}
			wrapped := &storeWrapper{
				WrapperBase:  wrapperbase.WrapperBase{Inner: r.store},
				observerName: r.observer.Name(),
				logger:       r.logger,
			}
			if err := r.observer.Detect(ctx, r.logger, rec, wrapped); err != nil {
				r.logger.ErrorContext(ctx, "detect error", "err", err)
			}
		}
	}
}

type storeWrapper struct {
	wrapperbase.WrapperBase
	observerName string
	logger       *slog.Logger
}

func (w *storeWrapper) AddInsight(ctx context.Context, ni store.NewInsight) (store.RecordID, error) {
	id := w.NewID()
	err := w.Inner.AddInsight(ctx, store.Insight{
		ID:              id,
		ObserverName:    w.observerName,
		Pattern:         ni.Pattern,
		Severity:        ni.Severity,
		Summary:         ni.Summary,
		WindowStart:     ni.WindowStart,
		WindowEnd:       ni.WindowEnd,
		SourceRecordIDs: ni.SourceRecordIDs,
		CreatedAt:       id.Time(),
	})
	if err == nil {
		w.logger.InfoContext(ctx, "Insight written",
			"insight_id", id, "pattern", ni.Pattern, "severity", ni.Severity, "summary", ni.Summary)
	}
	return id, err
}
