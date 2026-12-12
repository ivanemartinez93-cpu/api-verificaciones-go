package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ivanemartinez93-cpu/api-verificaciones-go/internal/config"
	"github.com/ivanemartinez93-cpu/api-verificaciones-go/internal/handler"
	"github.com/ivanemartinez93-cpu/api-verificaciones-go/internal/repository"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if err := run(); err != nil {
		slog.Error("server stopped", "reason", err.Error())
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return errors.New("invalid DATABASE_URL")
	}
	poolCfg.MaxConns = cfg.PoolSize
	poolCfg.ConnConfig.ConnectTimeout = 4 * time.Second
	root, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	startup, cancel := context.WithTimeout(root, 15*time.Second)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(startup, poolCfg)
	if err != nil {
		return errors.New("could not initialize PostgreSQL pool")
	}
	defer pool.Close()
	store := repository.New(pool)
	if err := pool.Ping(startup); err != nil {
		return errors.New("could not connect to PostgreSQL")
	}
	if _, err := pool.Exec(startup, "SELECT 1 FROM verifications LIMIT 1"); err != nil {
		return errors.New("migration 001_verifications.sql must be applied")
	}
	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler.Routes(store, cfg.LookupTimeout, min(4, int(cfg.PoolSize))),
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      8 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
	result := make(chan error, 1)
	go func() { result <- server.ListenAndServe() }()
	slog.Info("verification API listening", "port", cfg.Port)
	select {
	case err := <-result:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-root.Done():
		ctx, finish := context.WithTimeout(context.Background(), 9*time.Second)
		defer finish()
		return server.Shutdown(ctx)
	}
}
