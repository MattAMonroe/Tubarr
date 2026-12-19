package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/psyonixmonroe/tubarr/internal/api"
	"github.com/psyonixmonroe/tubarr/internal/auth"
	"github.com/psyonixmonroe/tubarr/internal/config"
	"github.com/psyonixmonroe/tubarr/internal/db"
	"github.com/psyonixmonroe/tubarr/internal/worker"
	"github.com/psyonixmonroe/tubarr/internal/ytdlp"

	"github.com/gin-gonic/gin"
)

func main() {
	configPath := flag.String("config", "", "path to config file (yaml)")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(log)

	// A missing -config file is not fatal: defaults and env vars apply.
	if *configPath != "" {
		if _, err := os.Stat(*configPath); err != nil {
			log.Info("config file not found, using defaults and env",
				"path", *configPath)
			*configPath = ""
		}
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(1)
	}
	if cfg.Auth.SessionSecretGenerated {
		log.Warn("no auth.session_secret configured; generated an ephemeral " +
			"one. Sessions will not survive restarts. Set it for persistence.")
	}

	database, err := db.Open(cfg.Database.Driver, cfg.Database.DSN)
	if err != nil {
		log.Error("database", "err", err)
		os.Exit(1)
	}
	defer func() { _ = database.Close() }()

	if err := db.Migrate(database); err != nil {
		log.Error("migrate", "err", err)
		os.Exit(1)
	}
	log.Info("database ready", "driver", cfg.Database.Driver)

	yt := ytdlp.New(cfg.Ytdlp.Path, log)
	w := worker.New(database, yt, cfg, log)

	sessions := auth.NewSessions(cfg.Auth.SessionSecret, cfg.Auth.SessionTTL)
	server := api.NewServer(database, cfg, log, sessions, w)

	gin.SetMode(gin.ReleaseMode)
	router := server.Handler()

	httpServer := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.App.Port),
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(),
		syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		if err := w.Run(ctx); err != nil {
			// Run only returns an error before serving (resetStale,
			// downloads dir); the app is non-functional without the
			// worker, so fail loudly instead of limping on.
			log.Error("worker", "err", err)
			os.Exit(1)
		}
	}()

	go func() {
		<-ctx.Done()
		log.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			log.Error("http shutdown", "err", err)
		}
		<-workerDone
	}()

	log.Info("tubarr listening", "port", cfg.App.Port,
		"downloads_dir", cfg.Downloads.Dir, "ytdlp", cfg.Ytdlp.Path)
	if err := httpServer.ListenAndServe(); err != nil &&
		!errors.Is(err, http.ErrServerClosed) {
		log.Error("http server", "err", err)
		os.Exit(1)
	}
	log.Info("bye")
}
