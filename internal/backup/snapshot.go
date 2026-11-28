package backup

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/objectstore"
)

type Manifest struct {
	Schema         int              `json:"manifest_schema"`
	CreatedAt      time.Time        `json:"created_at"`
	SchemaVersion  int64            `json:"schema_version"`
	AppVersion     string           `json:"app_version"`
	SQLiteVersion  string           `json:"sqlite_version"`
	File           string           `json:"file"`
	Size           int64            `json:"compressed_size"`
	DatabaseSize   int64            `json:"database_size"`
	SHA256         string           `json:"sha256"`
	DatabaseSHA256 string           `json:"database_sha256"`
	Counts         map[string]int64 `json:"counts"`
}

var countTables = []string{"apps", "app_upstreams", "releases", "release_assets", "media", "app_media", "download_providers", "asset_sources", "security_event_outbox", "security_restrictions"}

func tablesForSchema(version int64) []string {
	if version < 4 {
		return countTables
	}
	return append(append([]string{}, countTables...), "collections", "collection_apps", "collection_slug_aliases", "alternatives", "app_alternatives", "alternative_slug_aliases", "articles", "app_articles", "settings", "daily_site_stats", "daily_app_stats", "daily_source_stats")
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, err
}

// Export creates an independently verifiable compressed online backup and manifest.
func Export(ctx context.Context, db *database.DB, dir, version string) (string, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	temp, err := os.MkdirTemp(dir, ".snapshot-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(temp)
	raw := filepath.Join(temp, "app.db")
	if err = db.Snapshot(ctx, raw); err != nil {
		return "", err
	}
	check, err := database.Open(raw, false)
	if err != nil {
		return "", err
	}
	m := Manifest{Schema: 1, CreatedAt: time.Now().UTC(), AppVersion: version, Counts: map[string]int64{}}
	inspectErr := func() error {
		if err := check.Integrity(ctx); err != nil {
			return err
		}
		var err error
		m.SchemaVersion, err = check.Version(ctx)
		if err != nil {
			return err
		}
		if err = check.Read.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&m.SQLiteVersion); err != nil {
			return err
		}
		for _, table := range tablesForSchema(m.SchemaVersion) {
			var count int64
			if err = check.Read.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count); err != nil {
				return err
			}
			m.Counts[table] = count
		}
		return nil
	}()
	closeErr := check.Close()
	if inspectErr != nil {
		return "", inspectErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	m.DatabaseSHA256, m.DatabaseSize, err = hashFile(raw)
	if err != nil {
		return "", err
	}
	m.File = m.CreatedAt.Format("20060102T150405Z") + "-" + uuid.NewString() + ".db.gz"
	compressed := filepath.Join(temp, m.File)
	if err = compressFile(raw, compressed); err != nil {
		return "", err
	}
	m.SHA256, m.Size, err = hashFile(compressed)
	if err != nil {
		return "", err
	}
	// A manifest is published last. Partial exports are never advertised as valid.
	if err = os.Rename(compressed, filepath.Join(dir, m.File)); err != nil {
		return "", err
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return "", err
	}
	manifest := filepath.Join(dir, m.File+".json")
	if err = writeExclusive(manifest, b); err != nil {
		return "", err
	}
	return manifest, nil
}

func compressFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	z := gzip.NewWriter(out)
	_, copyErr := io.Copy(z, in)
	zipErr := z.Close()
	syncErr := out.Sync()
	closeErr := out.Close()
	return errors.Join(copyErr, zipErr, syncErr, closeErr)
}
func writeExclusive(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(b)
	return errors.Join(writeErr, f.Sync(), f.Close())
}

func ReadManifest(path string) (Manifest, error) {
	var m Manifest
	f, err := os.Open(path)
	if err != nil {
		return m, err
	}
	defer f.Close()
	dec := json.NewDecoder(io.LimitReader(f, 1<<20))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&m); err != nil {
		return m, err
	}
	if m.Schema != 1 || m.File == "" || filepath.Base(m.File) != m.File || m.Size <= 0 || m.DatabaseSize <= 0 || len(m.SHA256) != 64 || len(m.DatabaseSHA256) != 64 {
		return m, errors.New("invalid snapshot manifest")
	}
	return m, nil
}

// Extract validates both hashes before the database can be installed. Destination must be new.
func Extract(ctx context.Context, manifest, destination string) (Manifest, error) {
	m, err := ReadManifest(manifest)
	if err != nil {
		return m, err
	}
	src := filepath.Join(filepath.Dir(manifest), m.File)
	hash, size, err := hashFile(src)
	if err != nil {
		return m, err
	}
	if size != m.Size || hash != m.SHA256 {
		return m, errors.New("snapshot compressed hash or size mismatch")
	}
	in, err := os.Open(src)
	if err != nil {
		return m, err
	}
	defer in.Close()
	z, err := gzip.NewReader(in)
	if err != nil {
		return m, err
	}
	defer z.Close()
	out, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return m, err
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(out, h), io.LimitReader(z, m.DatabaseSize+1))
	closeErr := errors.Join(out.Sync(), out.Close())
	if copyErr != nil {
		return m, copyErr
	}
	if closeErr != nil {
		return m, closeErr
	}
	if n != m.DatabaseSize || hex.EncodeToString(h.Sum(nil)) != m.DatabaseSHA256 {
		return m, errors.New("snapshot database hash or size mismatch")
	}
	if err = ctx.Err(); err != nil {
		return m, err
	}
	return m, nil
}

func Verify(ctx context.Context, manifest string) (Manifest, error) {
	return verify(ctx, manifest, "", "")
}

// VerifyInstance additionally checks the identity inside the extracted database.
// A valid but unrelated snapshot must not become this instance's success receipt.
func VerifyInstance(ctx context.Context, manifest, instanceUID, replicaPrefix string) (Manifest, error) {
	if instanceUID == "" || replicaPrefix == "" {
		return Manifest{}, errors.New("snapshot verification requires instance identity")
	}
	return verify(ctx, manifest, instanceUID, replicaPrefix)
}
func verify(ctx context.Context, manifest, instanceUID, replicaPrefix string) (Manifest, error) {
	dir, err := os.MkdirTemp("", "hub-restore-check-*")
	if err != nil {
		return Manifest{}, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "app.db")
	m, err := Extract(ctx, manifest, path)
	if err != nil {
		return m, err
	}
	db, err := database.Open(path, false)
	if err != nil {
		return m, err
	}
	defer db.Close()
	if err = db.Integrity(ctx); err != nil {
		return m, err
	}
	v, err := db.Version(ctx)
	if err != nil {
		return m, err
	}
	if v != m.SchemaVersion {
		return m, errors.New("snapshot schema version mismatch")
	}
	for _, table := range tablesForSchema(m.SchemaVersion) {
		expected, ok := m.Counts[table]
		if !ok {
			return m, fmt.Errorf("missing table count: %s", table)
		}
		var n int64
		if err = db.Read.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n); err != nil {
			return m, err
		}
		if n != expected {
			return m, fmt.Errorf("snapshot count mismatch: %s", table)
		}
	}
	if instanceUID != "" {
		var matches bool
		if err = db.Read.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM settings i JOIN settings p ON p.key='replica_prefix' WHERE i.key='instance_uid' AND i.value=? AND p.value=?)`, instanceUID, replicaPrefix).Scan(&matches); err != nil {
			return m, err
		}
		if !matches {
			return m, errors.New("snapshot belongs to a different instance or replica generation")
		}
	}
	return m, nil
}

func Upload(ctx context.Context, store objectstore.Store, manifest string) error {
	m, err := Verify(ctx, manifest)
	if err != nil {
		return err
	}
	f, err := os.Open(filepath.Join(filepath.Dir(manifest), m.File))
	if err != nil {
		return err
	}
	defer f.Close()
	if err = store.Put(ctx, m.File, f, "application/gzip", m.SHA256); err != nil {
		return err
	}
	// Read back the uploaded object; HEAD alone cannot prove content compatibility.
	r, err := store.Get(ctx, m.File)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, readErr := io.Copy(h, r)
	closeErr := r.Close()
	if err = errors.Join(readErr, closeErr); err != nil {
		return err
	}
	if n != m.Size || hex.EncodeToString(h.Sum(nil)) != m.SHA256 {
		return errors.New("remote snapshot hash mismatch")
	}
	b, err := os.ReadFile(manifest)
	if err != nil {
		return err
	}
	return objectstore.PutBytes(ctx, store, m.File+".json", b, "application/json")
}
