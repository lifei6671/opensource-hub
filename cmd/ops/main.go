package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/lifei6671/opensource-hub/internal/backup"
	"github.com/lifei6671/opensource-hub/internal/config"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/objectstore"
	"github.com/lifei6671/opensource-hub/internal/ops"
	"github.com/lifei6671/opensource-hub/internal/search"
	"github.com/lifei6671/opensource-hub/internal/security"
)

var version = "development"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	if len(os.Args) < 2 {
		return errors.New("usage: ops init|migrate|snapshot|export|restore-check|restore|replay-events|enable-downloads|replicate|healthcheck|reindex|monitor")
	}
	command := os.Args[1]
	f := flag.NewFlagSet(command, flag.ContinueOnError)
	out := f.String("out", "exports", "local export directory")
	manifest := f.String("manifest", "", "snapshot manifest path")
	recordStatus := f.Bool("record-status", false, "record restore-check result for the installed instance")
	latest := f.Bool("latest", false, "read the last uploaded snapshot using configured snapshot reader")
	temporary := f.Bool("temporary", false, "remove this snapshot job's local scratch files after upload")
	testNotification := f.Bool("test-notification", false, "send a monitor test without changing alert history")
	monitorOptions := ops.DefaultMonitorOptions()
	f.DurationVar(&monitorOptions.Repeat, "alert-repeat", monitorOptions.Repeat, "repeat active alerts after this interval")
	f.DurationVar(&monitorOptions.SnapshotMaxAge, "snapshot-max-age", monitorOptions.SnapshotMaxAge, "maximum snapshot success age")
	f.DurationVar(&monitorOptions.CheckMaxAge, "check-max-age", monitorOptions.CheckMaxAge, "maximum restore-check success age")
	f.Int64Var(&monitorOptions.WALMaxBytes, "wal-max-bytes", monitorOptions.WALMaxBytes, "WAL warning threshold")
	f.Float64Var(&monitorOptions.DiskWarningPercent, "disk-warning-percent", monitorOptions.DiskWarningPercent, "filesystem unavailable capacity percentage warning")
	username := f.String("username", "admin", "initial single administrator")
	passwordStdin := f.Bool("password-stdin", false, "read initial password from standard input")
	stopped := f.Bool("stopped-old-writer", false, "acknowledge the former app and replicator are stopped")
	reviewed := f.Bool("reviewed", false, "acknowledge manual security and media review")
	configPath := f.String("litestream-config", "/etc/litestream.yml", "Litestream config for source replica")
	sourceDB := f.String("source-db", "", "database path in the source Litestream config")
	timestamp := f.String("timestamp", "", "optional RFC3339 restore boundary")
	timeout := f.Duration("timeout", 10*time.Minute, "maximum maintenance duration")
	if err := f.Parse(os.Args[2:]); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	if (*latest && command != "restore-check") || (*temporary && command != "snapshot") || (*testNotification && command != "monitor") || (*latest && *manifest != "") {
		return errors.New("invalid command/option combination")
	}
	c, err := config.Load()
	if err != nil {
		return err
	}
	if command == "healthcheck" {
		client := http.Client{Timeout: 3 * time.Second}
		resp, err := client.Get("http://127.0.0.1:" + addressPort(c.Address) + "/readyz")
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return errors.New("application not ready")
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	if command == "monitor" {
		monitorOptions.WebhookURL = os.Getenv("ALERT_WEBHOOK_URL")
		monitorOptions.BearerToken = os.Getenv("ALERT_WEBHOOK_BEARER_TOKEN")
		var replica objectstore.Store
		if store, e := objectstore.New(c.Backup); e == nil {
			replica = store
		}
		n, e := ops.Monitor(ctx, c, monitorOptions, replica, *testNotification)
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(n)
	}
	if command == "snapshot" || (command == "restore-check" && *latest) {
		db, e := database.Open(c.SQLitePath, false)
		if e != nil {
			return e
		}
		defer db.Close()
		storage := c.Snapshot
		if *latest {
			storage = c.SnapshotRead
		}
		store, e := objectstore.New(storage)
		if e != nil {
			s, se := ops.CheckState(ctx, c, db)
			if se != nil {
				return se
			}
			return errors.Join(e, ops.RecordOperation(c.StatePath, command, s, e))
		}
		if *latest {
			return ops.VerifyLatest(ctx, c, db, store, *out)
		}
		path, e := ops.Snapshot(ctx, c, db, store, *out, version, *temporary)
		if e != nil {
			return e
		}
		if *temporary {
			return json.NewEncoder(os.Stdout).Encode(map[string]any{"succeeded": true, "manifest": filepath.Base(path)})
		}
		fmt.Fprintln(os.Stdout, path)
		return nil
	}
	if command == "restore-check" {
		if *manifest == "" {
			return errors.New("--manifest required")
		}
		verify := backup.Verify
		var installed ops.State
		if *recordStatus {
			installed, err = ops.LoadState(c.StatePath)
			if err != nil {
				return err
			}
			verify = func(ctx context.Context, path string) (backup.Manifest, error) {
				return backup.VerifyInstance(ctx, path, installed.InstanceUID, installed.ReplicaPrefix)
			}
			lock, e := ops.Lock(c.StatePath + ".restore-check-job.lock")
			if e != nil {
				return e
			}
			defer lock.Close()
			if e = ops.BeginOperation(c.StatePath, "restore-check", installed); e != nil {
				return e
			}
		}
		m, err := verify(ctx, *manifest)
		if *recordStatus {
			err = errors.Join(err, ops.RecordOperation(c.StatePath, "restore-check", installed, err))
		}
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(m)
	}
	if command == "init" {
		if !*passwordStdin {
			return errors.New("init requires --password-stdin; no default password")
		}
		b, err := io.ReadAll(io.LimitReader(os.Stdin, 1025))
		if err != nil {
			return err
		}
		password := strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
		store, err := objectstore.New(c.Backup)
		if err != nil {
			return err
		}
		if err = ops.Init(ctx, c, store, *username, password); err != nil {
			return err
		}
		return replayEvents(ctx, c)
	}
	if command == "restore" {
		if !*stopped {
			return errors.New("restore requires --stopped-old-writer")
		}
		if err = os.MkdirAll(filepath.Dir(c.SQLitePath), 0700); err != nil {
			return err
		}
		dir, err := os.MkdirTemp(filepath.Dir(c.SQLitePath), ".recovery-*")
		if err != nil {
			return err
		}
		// Keep failed recovery files for diagnosis. Remove only after successful installation.
		stage := filepath.Join(dir, "app.db")
		if *manifest != "" {
			if _, err = backup.Extract(ctx, *manifest, stage); err != nil {
				return fmt.Errorf("preserved recovery directory %s: %w", dir, err)
			}
		} else {
			if *sourceDB == "" {
				return errors.New("restore requires --manifest or --source-db with --litestream-config")
			}
			args := []string{"restore", "-config", *configPath, "-o", stage}
			if *timestamp != "" {
				if _, err = time.Parse(time.RFC3339, *timestamp); err != nil {
					return err
				}
				args = append(args, "-timestamp", *timestamp)
			}
			args = append(args, *sourceDB)
			cmd := exec.CommandContext(ctx, "litestream", args...)
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			if err = cmd.Run(); err != nil {
				return fmt.Errorf("Litestream restore (preserved %s): %w", dir, err)
			}
		}
		replica, err := objectstore.New(c.Backup)
		if err != nil {
			return err
		}
		events, err := objectstore.New(c.SecurityEvent)
		if err != nil {
			return err
		}
		if err = ops.Restore(ctx, c, replica, events, stage, *stopped); err != nil {
			return fmt.Errorf("preserved recovery directory %s: %w", dir, err)
		}
		return os.Remove(dir)
	}
	if command == "replicate" {
		return replicate(c, *configPath)
	}
	if command == "replay-events" {
		return replayEvents(ctx, c)
	}
	switch command {
	case "migrate", "export", "enable-downloads", "reindex":
	default:
		return errors.New("unknown ops command")
	}
	var unlock func()
	if command == "migrate" || command == "enable-downloads" || command == "reindex" {
		lock, err := ops.Lock(c.SQLitePath + ".writer.lock")
		if err != nil {
			return err
		}
		unlock = func() { lock.Close() }
		defer unlock()
	}
	if command == "migrate" {
		// Migrations must not race the replicator's SQLite checkpoint/metadata operations.
		lock, err := ops.Lock(c.SQLitePath + ".replicator.lock")
		if err != nil {
			return err
		}
		defer lock.Close()
	}
	db, err := database.Open(c.SQLitePath, false)
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = ops.CheckState(ctx, c, db)
	if err != nil {
		return err
	}
	switch command {
	case "reindex":
		tokenizer, err := search.New(c.DictionaryDir)
		if err != nil {
			return err
		}
		defer tokenizer.Close()
		tx, err := db.Write.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err = tokenizer.RebuildTx(ctx, tx); err != nil {
			return err
		}
		return tx.Commit()
	case "export":
		path, err := backup.Export(ctx, db, *out, version)
		if err != nil {
			return err
		}
		fmt.Fprintln(os.Stdout, path)
		return nil
	case "migrate":
		// Independent local snapshot before any schema changes. Never rebuild existing data.
		if _, err = backup.Export(ctx, db, *out, version); err != nil {
			return err
		}
		return db.Migrate(ctx)
	case "enable-downloads":
		return ops.EnableDownloads(ctx, c, db, *reviewed)
	}
	return nil
}

func replayEvents(ctx context.Context, c config.Config) error {
	unlock, err := ops.Maintenance(c.SQLitePath)
	if err != nil {
		return err
	}
	defer unlock()
	db, err := database.Open(c.SQLitePath, false)
	if err != nil {
		return err
	}
	defer db.Close()
	s, err := ops.CheckState(ctx, c, db)
	if err != nil {
		return err
	}
	s.DownloadsEnabled = false
	s.ReplayComplete = false
	if err = ops.SaveState(c.StatePath, s); err != nil {
		return err
	}
	store, err := objectstore.New(c.SecurityEvent)
	if err != nil {
		return err
	}
	if err = security.Replay(ctx, db.Write, store); err != nil {
		return err
	}
	s.ReplayComplete = true
	return ops.SaveState(c.StatePath, s)
}
func addressPort(address string) string {
	i := strings.LastIndexByte(address, ':')
	return address[i+1:]
}

func replicate(c config.Config, path string) error {
	if err := ops.ValidateLitestream(c, path); err != nil {
		return err
	}
	output, err := exec.Command("litestream", "version").Output()
	if err != nil {
		return err
	}
	if strings.TrimPrefix(strings.TrimSpace(string(output)), "v") != "0.5.18" {
		return errors.New("Litestream 0.5.18 is required")
	}
	lock, err := ops.Lock(c.SQLitePath + ".replicator.lock")
	if err != nil {
		return err
	}
	defer lock.Close()
	db, err := database.Open(c.SQLitePath, false)
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err = db.CheckVersion(ctx); err != nil {
		return err
	}
	if err = db.CheckFeatures(ctx); err != nil {
		return err
	}
	if err = db.Integrity(ctx); err != nil {
		return err
	}
	s, err := ops.CheckState(ctx, c, db)
	if err != nil {
		return err
	}
	store, err := objectstore.New(c.Backup)
	if err != nil {
		return err
	}
	if err = ops.CheckRemoteOwner(ctx, store, s); err != nil {
		return err
	}
	if err = db.Close(); err != nil {
		return err
	}
	// Forward termination and allow Litestream its 30s final sync instead of killing it.
	cmd := exec.Command("litestream", "replicate", "-config", path)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		return err
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err = <-done:
		return err
	case sig := <-signals:
		return stopReplicator(cmd, done, sig)
	}
}

func stopReplicator(cmd *exec.Cmd, done <-chan error, sig os.Signal) error {
	if err := cmd.Process.Signal(sig); err != nil {
		// Windows cannot forward os.Interrupt through os.Process. Never release
		// the replica lock while the child might still be replicating.
		killErr := cmd.Process.Kill()
		waitErr := <-done
		return errors.Join(fmt.Errorf("cannot forward shutdown signal: %w", err), killErr, waitErr)
	}
	select {
	case err := <-done:
		return err
	case <-time.After(40 * time.Second):
		killErr := cmd.Process.Kill()
		waitErr := <-done
		return errors.Join(errors.New("Litestream shutdown exceeded 40s"), killErr, waitErr)
	}
}
