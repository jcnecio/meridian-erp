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

	"erp/internal/blob"
	"erp/internal/config"
	"erp/internal/store"
	"erp/internal/web"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg := config.FromEnv()
	ctx := context.Background()

	var (
		st          store.Store
		blobs       blob.Store
		backend     string
		blobBackend string
	)
	if cfg.DatabaseURL == "" {
		log.Info("no DATABASE_URL set, using in-memory demo store", "seed", cfg.Seed)
		st = store.NewMemory(cfg.Seed)
		backend = "In-memory demo"
	} else {
		pg, err := store.OpenPostgres(ctx, cfg.DatabaseURL, cfg.Seed)
		if err != nil {
			log.Error("open postgres", "err", err)
			os.Exit(1)
		}
		st = pg
		backend = "PostgreSQL"
	}
	defer st.Close()

	if cfg.S3.Enabled() {
		s3, err := blob.NewS3(ctx, blob.S3Config{
			Endpoint:     cfg.S3.Endpoint,
			Region:       cfg.S3.Region,
			Bucket:       cfg.S3.Bucket,
			AccessKey:    cfg.S3.AccessKey,
			SecretKey:    cfg.S3.SecretKey,
			UsePathStyle: cfg.S3.UsePathStyle,
		})
		if err != nil {
			log.Error("init s3 blob store", "err", err)
			os.Exit(1)
		}
		blobs = s3
		blobBackend = "S3 / MinIO"
		log.Info("using object storage", "endpoint", cfg.S3.Endpoint, "bucket", cfg.S3.Bucket)
	} else {
		fs, err := blob.NewFS(cfg.DataDir)
		if err != nil {
			log.Error("init filesystem blob store", "err", err)
			os.Exit(1)
		}
		blobs = fs
		blobBackend = "Local filesystem"
		log.Info("using filesystem blob store", "dir", cfg.DataDir)
	}

	srv, err := web.New(st, blobs, log, backend, blobBackend, cfg.Modules, cfg.Currency.Symbol)
	if err != nil {
		log.Error("build server", "err", err)
		os.Exit(1)
	}

	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Info("listening", "addr", cfg.Addr, "backend", backend)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server", "err", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Error("shutdown", "err", err)
	}
}
