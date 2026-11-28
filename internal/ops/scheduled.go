package ops

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/lifei6671/opensource-hub/internal/backup"
	"github.com/lifei6671/opensource-hub/internal/config"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/objectstore"
)

var snapshotName = regexp.MustCompile(`^[A-Za-z0-9_-]+\.db\.gz\.json$`)
var snapshotHash = regexp.MustCompile(`^[0-9a-f]{64}$`)

func Snapshot(ctx context.Context, c config.Config, db *database.DB, store objectstore.Store, out, version string, temporary bool) (string, error) {
	s, err := CheckState(ctx, c, db)
	if err != nil {
		return "", err
	}
	lock, err := Lock(c.StatePath + ".snapshot-job.lock")
	if err != nil {
		return "", err
	}
	defer lock.Close()
	if err = BeginOperation(c.StatePath, "snapshot", s); err != nil {
		return "", err
	}
	var path string
	var target *SnapshotReference
	operationErr := func() error {
		if temporary {
			root, e := filepath.Abs(out)
			if e != nil {
				return e
			}
			if e = os.MkdirAll(root, 0700); e != nil {
				return e
			}
			dir, e := os.MkdirTemp(root, "snapshot-job-")
			if e != nil {
				return e
			}
			defer os.RemoveAll(dir)
			out = dir
		}
		var e error
		path, e = backup.Export(ctx, db, out, version)
		if e != nil {
			return e
		}
		m, e := backup.VerifyInstance(ctx, path, s.InstanceUID, s.ReplicaPrefix)
		if e != nil {
			return e
		}
		if e = backup.Upload(ctx, store, path); e != nil {
			return e
		}
		target = &SnapshotReference{Manifest: m.File + ".json", SHA256: m.SHA256}
		return nil
	}()
	return path, errors.Join(operationErr, recordOperation(c.StatePath, "snapshot", s, operationErr, false, target))
}

// VerifyLatest reads exactly the last successful upload through the configured
// reader; it never chooses an arbitrary newest object or installs a DB.
func VerifyLatest(ctx context.Context, c config.Config, db *database.DB, reader objectstore.Store, out string) error {
	s, err := CheckState(ctx, c, db)
	if err != nil {
		return err
	}
	lock, err := Lock(c.StatePath + ".restore-check-job.lock")
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = BeginOperation(c.StatePath, "restore-check", s); err != nil {
		return err
	}
	var target *SnapshotReference
	operationErr := func() error {
		r, e := LoadReceipt(c.StatePath, "snapshot", s)
		if e != nil {
			return e
		}
		if r == nil || r.LastSuccess == nil || r.Snapshot == nil {
			return errors.New("no uploaded snapshot target; run snapshot first")
		}
		target = r.Snapshot
		if !snapshotName.MatchString(target.Manifest) || !snapshotHash.MatchString(target.SHA256) {
			return errors.New("invalid snapshot reference")
		}
		root, e := filepath.Abs(out)
		if e != nil {
			return e
		}
		if e = os.MkdirAll(root, 0700); e != nil {
			return e
		}
		dir, e := os.MkdirTemp(root, "restore-check-job-")
		if e != nil {
			return e
		}
		defer os.RemoveAll(dir)
		download := func(key string) error {
			body, e := reader.Get(ctx, key)
			if e != nil {
				return e
			}
			f, e := os.OpenFile(filepath.Join(dir, key), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e != nil {
				body.Close()
				return e
			}
			_, e = io.Copy(f, body)
			return errors.Join(e, body.Close(), f.Close())
		}
		if e = download(target.Manifest); e != nil {
			return e
		}
		path := filepath.Join(dir, target.Manifest)
		m, e := backup.ReadManifest(path)
		if e != nil {
			return e
		}
		if m.File+".json" != target.Manifest || m.SHA256 != target.SHA256 {
			return errors.New("remote snapshot target/hash differs from uploaded receipt")
		}
		if e = download(strings.TrimSuffix(target.Manifest, ".json")); e != nil {
			return e
		}
		_, e = backup.VerifyInstance(ctx, path, s.InstanceUID, s.ReplicaPrefix)
		return e
	}()
	return errors.Join(operationErr, recordOperation(c.StatePath, "restore-check", s, operationErr, false, target))
}
