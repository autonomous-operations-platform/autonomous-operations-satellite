// Command satellite-data-api serves satellite records over gRPC.
//
// Configuration:
//
//	-listen      gRPC listen address (default "127.0.0.1:8080")
//	-doris-addr  Doris host:port
//	-doris-user  Doris user
//	-doris-db    Doris database name
//	-log-source  repeatable component:format=path (format: slog|log4j)
//	-rate-limit  max Fetch requests per second, global (default 50; 0 disables)
//	-rate-burst  token-bucket burst size (default 100)
//	-reflection  enable gRPC server reflection (dev only)
//
// The Doris password is read from DORIS_PASSWORD only; it is never a flag.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/satellite-data-api/logs"
	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/satellite-data-api/server"
	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/satellite-data-api/srs"
	satellitedataaiv1 "github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/satellite-data-api/v1"
	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/store/doris"

	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

const shutdownTimeout = 10 * time.Second

type config struct {
	listen     string
	doris      doris.Params
	logSources []logs.Source
	rateLimit  float64
	rateBurst  int
	reflection bool
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("satellite-data-api exited", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := parseConfig(os.Args[1:], os.Getenv)
	if err != nil {
		return err
	}

	db, err := doris.OpenReadDB(cfg.doris)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()

	var logStore server.LogStore
	if len(cfg.logSources) > 0 {
		s := logs.New(cfg.logSources, logger)
		defer func() { _ = s.Close() }()
		logStore = s
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	srv := server.New(srs.NewReader(db), logStore, logger)

	var opts []grpc.ServerOption
	if limiter := server.NewLimiter(cfg.rateLimit, cfg.rateBurst); limiter != nil {
		opts = append(opts, grpc.ChainUnaryInterceptor(server.UnaryRateLimitInterceptor(limiter)))
		logger.InfoContext(ctx, "request rate limiting enabled", "per_second", cfg.rateLimit, "burst", cfg.rateBurst)
	}

	return serve(ctx, cfg.listen, cfg.reflection, srv, logger, opts...)
}

func serve(ctx context.Context, listen string, enableReflection bool, srv *server.Server, logger *slog.Logger, opts ...grpc.ServerOption) error {
	lis, err := net.Listen("tcp", listen)
	if err != nil {
		return fmt.Errorf("listen %q: %w", listen, err)
	}

	grpcServer := grpc.NewServer(opts...)
	satellitedataaiv1.RegisterSatelliteDataAPIServiceServer(grpcServer, srv)
	if enableReflection {
		reflection.Register(grpcServer)
	}

	errCh := make(chan error, 1)
	go func() {
		logger.InfoContext(ctx, "satellite-data-api listening", "addr", listen)
		errCh <- grpcServer.Serve(lis)
	}()

	select {
	case <-ctx.Done():
		stopped := make(chan struct{})
		go func() {
			grpcServer.GracefulStop()
			close(stopped)
		}()
		select {
		case <-stopped:
		case <-time.After(shutdownTimeout):
			grpcServer.Stop()
		}
		return nil
	case err := <-errCh:
		return err
	}
}

func parseConfig(args []string, getenv func(string) string) (config, error) {
	fs := flag.NewFlagSet("satellite-data-api", flag.ContinueOnError)
	listen := fs.String("listen", "127.0.0.1:8080", "gRPC listen address (no TLS/auth; see package docs before exposing beyond localhost)")
	dorisAddr := fs.String("doris-addr", "127.0.0.1:9030", "Doris host:port")
	dorisUser := fs.String("doris-user", "root", "Doris user")
	dorisDB := fs.String("doris-db", "aos", "Doris database name")
	rateLimit := fs.Float64("rate-limit", 50, "max Fetch requests per second (0 disables rate limiting)")
	rateBurst := fs.Int("rate-burst", 100, "token-bucket burst size for rate limiting")
	enableReflection := fs.Bool("reflection", false, "enable gRPC server reflection (dev only)")
	var sources logSourceFlag
	fs.Var(&sources, "log-source", "repeatable component:format=path log source")
	if err := fs.Parse(args); err != nil {
		return config{}, err
	}

	return config{
		listen: *listen,
		doris: doris.Params{
			Addr:     *dorisAddr,
			User:     *dorisUser,
			Password: getenv("DORIS_PASSWORD"),
			DB:       *dorisDB,
		},
		logSources: sources,
		rateLimit:  *rateLimit,
		rateBurst:  *rateBurst,
		reflection: *enableReflection,
	}, nil
}

type logSourceFlag []logs.Source

func (f *logSourceFlag) String() string { return fmt.Sprintf("%d sources", len(*f)) }

func (f *logSourceFlag) Set(v string) error {
	compAndRest, path, ok := strings.Cut(v, "=")
	if !ok || path == "" {
		return fmt.Errorf("log source %q must be component:format=path", v)
	}
	component, format, ok := strings.Cut(compAndRest, ":")
	if !ok || component == "" || format == "" {
		return fmt.Errorf("log source %q must be component:format=path", v)
	}
	var parser func([]byte) time.Time
	switch format {
	case "slog":
		parser = logs.SlogParser
	case "log4j":
		parser = logs.Log4jParser
	default:
		return fmt.Errorf("log source %q: unknown format %q (known: slog, log4j)", v, format)
	}
	*f = append(*f, logs.Source{Component: component, Path: path, ParseTime: parser})
	return nil
}
