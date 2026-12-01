package otlp_test

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/store"
	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/otlp"
)

// exampleCollector shows the intended use from a collector's Setup.
type exampleCollector struct {
	addr string
	srv  *otlp.Server
}

func (c *exampleCollector) Setup(ctx context.Context, logger *slog.Logger, s store.CollectorStore) error {
	srv, err := otlp.Start(ctx, otlp.Config{
		Logger: logger,
		Store:  s,
		Endpoints: []otlp.Endpoint{{
			Name:    "device",
			Addr:    c.addr,
			Signals: []store.Signal{store.SignalLogs, store.SignalMetrics},
			// records[i] and typed[i] describe the same log record.
			LogsProcessor: func(_ context.Context, _ otlp.Request, records []store.NewTelemetryRecord, typed []otlp.OTLPLogRecord) ([]store.NewTelemetryRecord, error) {
				for i := range records {
					records[i].Attributes["source"] = "device"
					records[i].Attributes["severity"] = typed[i].SeverityText
				}
				return records, nil
			},
			// Records carry no metric name. Add it, so an attribute filter
			// such as cpu.state=user matches only this metric.
			MetricsProcessor: func(_ context.Context, _ otlp.Request, records []store.NewTelemetryRecord, typed []otlp.OTLPMetricDataPoint) ([]store.NewTelemetryRecord, error) {
				for i := range records {
					records[i].Attributes["metric.name"] = typed[i].MetricName
				}
				return records, nil
			},
		}},
	})
	c.srv = srv
	return err
}

func Example() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st := &fakeStore{}
	c := &exampleCollector{addr: "127.0.0.1:0"}
	if err := c.Setup(ctx, slog.New(slog.DiscardHandler), st); err != nil {
		fmt.Println("setup:", err)
		return
	}

	base := "http://" + c.srv.Addr("device").String() + "/v1/"
	for _, p := range []struct{ signal, body string }{
		{"logs", `{"resourceLogs":[{"scopeLogs":[{"logRecords":[{"severityText":"WARN","body":{"stringValue":"disk low"}}]}]}]}`},
		{"metrics", `{"resourceMetrics":[{"scopeMetrics":[{"metrics":[{"name":"system.cpu.time","sum":{"isMonotonic":true,"dataPoints":[
			{"attributes":[{"key":"cpu.state","value":{"stringValue":"user"}}],"asDouble":12.5},
			{"attributes":[{"key":"cpu.state","value":{"stringValue":"idle"}}],"asDouble":80}]}}]}]}]}`},
	} {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+p.signal, strings.NewReader(p.body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			fmt.Println("post:", err)
			return
		}
		_ = resp.Body.Close()
		fmt.Println(p.signal, resp.StatusCode)
	}

	_, records := st.snapshot()
	for _, r := range records {
		fmt.Println(r.Signal, r.Attributes)
	}

	cancel()
	fmt.Println("wait:", c.srv.Wait())
	// Output:
	// logs 200
	// metrics 200
	// logs map[severity:WARN source:device]
	// metrics map[cpu.state:user metric.name:system.cpu.time]
	// metrics map[cpu.state:idle metric.name:system.cpu.time]
	// wait: <nil>
}
