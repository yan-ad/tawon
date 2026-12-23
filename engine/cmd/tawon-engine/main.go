package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/driver/clickhouse"
	"github.com/tawon-app/tawon/engine/internal/driver/elasticsearch"
	"github.com/tawon-app/tawon/engine/internal/driver/mongodb"
	"github.com/tawon-app/tawon/engine/internal/driver/mysql"
	"github.com/tawon-app/tawon/engine/internal/driver/oracle"
	"github.com/tawon-app/tawon/engine/internal/driver/postgres"
	"github.com/tawon-app/tawon/engine/internal/driver/redis"
	"github.com/tawon-app/tawon/engine/internal/driver/sqlite"
	"github.com/tawon-app/tawon/engine/internal/driver/sqlserver"
	"github.com/tawon-app/tawon/engine/internal/rpc"
	"github.com/tawon-app/tawon/engine/internal/service"
	"github.com/tawon-app/tawon/engine/internal/store"
)

func main() {
	var (
		socketPath = flag.String("socket", "", "Unix domain socket path to listen on")
		dataDir    = flag.String("data-dir", defaultDataDir(), "Directory for local workspace metadata")
		token      = flag.String("token", "", "Optional ephemeral session auth token")
		stdioMode  = flag.Bool("stdio", false, "Serve JSON-RPC 2.0 over stdin/stdout instead of Unix socket")
	)
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))

	if err := run(*socketPath, *dataDir, *token, *stdioMode, logger); err != nil {
		logger.Error("tawon-engine exited with error", "err", err)
		os.Exit(1)
	}
}

func run(socketPath, dataDir, token string, stdioMode bool, logger *slog.Logger) error {
	st, err := store.Open(dataDir)
	if err != nil {
		return fmt.Errorf("open workspace store: %w", err)
	}
	defer st.Close()

	reg := driver.NewRegistry()
	reg.Register(sqlite.New())
	reg.Register(postgres.New())
	reg.Register(mysql.New())
	reg.Register(sqlserver.New())
	reg.Register(clickhouse.New())
	reg.Register(oracle.New())
	reg.Register(elasticsearch.New())
	reg.Register(redis.New())
	reg.Register(mongodb.New())

	svc := service.New(reg, st, logger)
	defer svc.Close()

	srv := rpc.NewServer(svc, token, logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if stdioMode {
		srv.ServeStdio(ctx, os.Stdin, os.Stdout)
		return nil
	}

	if socketPath == "" {
		socketPath = filepath.Join(os.TempDir(), fmt.Sprintf("tawon-engine-%d.sock", os.Getpid()))
	}
	return srv.ServeUnix(ctx, socketPath)
}

func defaultDataDir() string {
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, "Library", "Application Support", "Tawon")
	}
	return filepath.Join(os.TempDir(), "tawon-data")
}
