package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/lifei6671/opensource-hub/internal/admin"
	"github.com/lifei6671/opensource-hub/internal/auth"
	"github.com/lifei6671/opensource-hub/internal/catalog"
	"github.com/lifei6671/opensource-hub/internal/config"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/download"
	"github.com/lifei6671/opensource-hub/internal/editorial"
	"github.com/lifei6671/opensource-hub/internal/media"
	"github.com/lifei6671/opensource-hub/internal/objectstore"
	"github.com/lifei6671/opensource-hub/internal/ops"
	"github.com/lifei6671/opensource-hub/internal/release"
	"github.com/lifei6671/opensource-hub/internal/scheduler"
	"github.com/lifei6671/opensource-hub/internal/search"
	"github.com/lifei6671/opensource-hub/internal/security"
	"github.com/lifei6671/opensource-hub/internal/stats"
	"github.com/lifei6671/opensource-hub/internal/taxonomy"
	"github.com/lifei6671/opensource-hub/internal/upstream/github"
	"github.com/lifei6671/opensource-hub/internal/web"
	"go.uber.org/zap"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	c, err := config.Load()
	if err != nil {
		return err
	}
	log, err := zap.NewProduction()
	if err != nil {
		return err
	}
	defer log.Sync()
	lock, err := ops.Lock(c.SQLitePath + ".writer.lock")
	if err != nil {
		return err
	}
	defer lock.Close()
	db, err := database.Open(c.SQLitePath, false)
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	for _, check := range []func(context.Context) error{db.CheckVersion, db.CheckFeatures, db.Integrity} {
		if err = check(ctx); err != nil {
			return err
		}
	}
	if _, err = ops.CheckState(ctx, c, db); err != nil {
		return err
	}
	tokenizer, err := search.New(c.DictionaryDir)
	if err != nil {
		return err
	}
	defer tokenizer.Close()
	sessions, err := auth.New(db, c.AdminPassword)
	if err != nil {
		return err
	}
	var mediaStorage *media.Storage
	if c.Media.Bucket != "" && c.Media.AccessKey != "" {
		mediaStorage, err = media.New(c.Media, c.MediaBaseURL)
		if err != nil {
			return err
		}
	} else if c.Environment == "production" {
		return errors.New("production media R2 configuration is required")
	}
	handler := &admin.Handler{Config: c, Auth: sessions, Catalog: &catalog.Service{DB: db, Tokenizer: tokenizer, GitHub: github.New(c.GitHubToken)}, Media: media.NewUploader(db, mediaStorage), Taxonomy: &taxonomy.Service{DB: db, Tokenizer: tokenizer}, Articles: &editorial.Articles{DB: db}, Log: log}
	handler.Sync = scheduler.New(db, handler.Catalog.GitHub, log)
	if err = handler.Catalog.GitHub.ConfigureRate(c.GitHubRequestsPerSecond); err != nil {
		return err
	}
	handler.Releases = &release.Store{DB: db}
	handler.Prober = download.NewProber()
	handler.StartedAt = time.Now().UTC()
	handler.Stats = &stats.Counter{DB: db}
	events, err := objectstore.New(c.SecurityEvent)
	if err != nil {
		return fmt.Errorf("security event storage: %w", err)
	}
	workerCtx, stopWorker := context.WithCancel(context.Background())
	workerDone := make(chan struct{})
	defer func() { stopWorker(); <-workerDone }()
	go func() {
		defer close(workerDone)
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			flushCtx, flushCancel := context.WithTimeout(workerCtx, 60*time.Second)
			err := security.Flush(flushCtx, db.Write, events)
			flushCancel()
			if err != nil {
				log.Error("security outbox upload failed", zap.Error(err))
			}
			select {
			case <-workerCtx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	syncDone := make(chan struct{})
	defer func() { stopWorker(); <-syncDone }()
	go func() { defer close(syncDone); handler.Sync.Run(workerCtx) }()
	publicDone := make(chan struct{})
	statsDone := make(chan struct{})
	defer func() { stopWorker(); <-publicDone; <-statsDone }()
	go func() { defer close(publicDone); handler.DownloadService().Run(workerCtx, log) }()
	go func() { defer close(statsDone); handler.Stats.Run(workerCtx, log) }()
	if c.SourceHealthChecks {
		healthDone := make(chan struct{})
		defer func() { stopWorker(); <-healthDone }()
		go func() { defer close(healthDone); handler.DownloadService().RunHealth(workerCtx, log) }()
	}
	server := &http.Server{Addr: c.Address, Handler: web.Router(c, db, log, handler), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
	stopped := make(chan error, 1)
	go func() { stopped <- server.ListenAndServe() }()
	log.Info("server started", zap.String("address", c.Address))
	select {
	case err = <-stopped:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
	}
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer shutdownCancel()
	return server.Shutdown(shutdownCtx)
}
