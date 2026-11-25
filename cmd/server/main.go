// Command server runs the Go Fiber URL shortener.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/clicks"
	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/config"
	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/store"
	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/web"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "GET http://127.0.0.1:$PORT/health and exit 0 when it answers 200 (for Docker HEALTHCHECK)")
	flag.Parse()
	if *healthcheck {
		os.Exit(probe())
	}
	if err := run(); err != nil {
		slog.Error("fatal", "error", err.Error())
		os.Exit(1)
	}
}

// probe is the distroless-friendly health check: the image has no shell or wget.
func probe() int {
	port := os.Getenv("PORT")
	if _, err := strconv.Atoi(port); err != nil {
		port = "8080"
	}
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + net.JoinHostPort("127.0.0.1", port) + "/health")
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck:", err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "healthcheck: status", resp.StatusCode)
		return 1
	}
	return 0
}

func run() error {
	cfg, err := config.FromEnv()
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(log)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	startCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	pool, err := connectWithRetry(startCtx, cfg, log)
	if err != nil {
		return err
	}
	defer pool.Close()
	st := &store.Store{Pool: pool}

	if err := store.Migrate(startCtx, pool, log); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	if cfg.SeedDemoData {
		if err := store.SeedDemoData(startCtx, st, time.Now(), log); err != nil {
			return fmt.Errorf("seed demo data: %w", err)
		}
	}

	rec := clicks.New(st, log, 1024, 200)
	app, err := web.New(web.Deps{Config: cfg, Store: st, Clicks: rec, Log: log})
	if err != nil {
		return err
	}

	listenErr := make(chan error, 1)
	go func() {
		addr := ":" + strconv.Itoa(cfg.Port)
		log.Info("listening", "addr", addr, "base_url", cfg.BaseURL)
		listenErr <- app.Listen(addr)
	}()

	select {
	case err := <-listenErr:
		return fmt.Errorf("listen: %w", err)
	case <-ctx.Done():
	}
	stop()
	log.Info("shutting down")
	if err := app.ShutdownWithTimeout(10 * time.Second); err != nil {
		log.Error("http shutdown", "error", err.Error())
	}
	drainCtx, cancelDrain := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelDrain()
	if err := rec.Close(drainCtx); err != nil {
		log.Error("click drain incomplete", "error", err.Error())
	}
	log.Info("stopped")
	return nil
}

// connectWithRetry waits for the database to accept connections (it may still be starting).
func connectWithRetry(ctx context.Context, cfg config.Config, log *slog.Logger) (*pgxpool.Pool, error) {
	pool, err := store.Connect(ctx, cfg.DatabaseURL, cfg.DBMaxConns)
	if err != nil {
		return nil, err
	}
	st := &store.Store{Pool: pool}
	for attempt := 1; ; attempt++ {
		pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		err := st.Ping(pingCtx)
		cancel()
		if err == nil {
			return pool, nil
		}
		if errors.Is(ctx.Err(), context.Canceled) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			pool.Close()
			return nil, fmt.Errorf("database not reachable: %w", err)
		}
		log.Warn("database not ready, retrying", "attempt", attempt, "error", err.Error())
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}
