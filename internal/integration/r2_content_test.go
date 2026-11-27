package integration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lifei6671/opensource-hub/internal/backup"
	"github.com/lifei6671/opensource-hub/internal/config"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/media"
	"github.com/lifei6671/opensource-hub/internal/objectstore"
	"github.com/lifei6671/opensource-hub/internal/testutil"
)

func TestR2P1ContentLive(t *testing.T) {
	path := os.Getenv("HUB_R2_TEST_CONFIG")
	if path == "" {
		t.Skip("dedicated test R2 configuration required")
	}
	var input struct {
		Schema      int    `json:"schema_version"`
		Environment string `json:"environment"`
		Endpoint    string `json:"endpoint"`
		Bucket      string `json:"bucket"`
		Prefix      string `json:"prefix"`
		Primary     struct {
			AccessKey string `json:"access_key_id"`
			SecretKey string `json:"secret_access_key"`
		} `json:"primary"`
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if json.Unmarshal(b, &input) != nil || input.Schema != 1 || input.Environment != "dedicated-test" || input.Prefix == "" {
		t.Fatal("dedicated-test and isolated prefix required")
	}
	run := uuid.NewString()
	prefix := strings.TrimSuffix(input.Prefix, "/") + "/opensource-hub-p1/" + run + "/"
	objects, err := objectstore.New(config.Storage{Endpoint: input.Endpoint, Bucket: input.Bucket, Prefix: prefix, AccessKey: input.Primary.AccessKey, SecretKey: input.Primary.SecretKey})
	if err != nil {
		t.Fatal(err)
	}
	db := testutil.DB(t)
	if _, err = db.Write.Exec("INSERT INTO admins VALUES(1,'admin','test-only',0)"); err != nil {
		t.Fatal(err)
	}
	storage := &media.Storage{Objects: objects, Prefix: prefix, BaseURL: "https://assets.example"}
	u := media.NewUploader(db, storage)
	img := image.NewNRGBA(image.Rect(0, 0, 512, 256))
	img.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 100})
	var encoded bytes.Buffer
	png.Encode(&encoded, img)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	started := time.Now()
	m, err := u.Upload(ctx, bytes.NewReader(encoded.Bytes()), "icons", "P1 dedicated test image", 1)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := u.Upload(ctx, bytes.NewReader(encoded.Bytes()), "icons", "duplicate", 1)
	if err != nil || duplicate.ID != m.ID {
		t.Fatal("duplicate upload", err)
	}
	// Storage persists full object keys; ObjectStore accepts a prefix-relative key.
	key := strings.TrimPrefix(m.ObjectKey, prefix)
	r, err := objects.Get(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	content, err := io.ReadAll(r)
	r.Close()
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(content)
	if hex.EncodeToString(hash[:]) != m.SHA256 {
		t.Fatal("R2 final-byte hash mismatch")
	}
	decoded, err := png.Decode(bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, alpha := decoded.At(0, 0).RGBA()
	if m.Width != 256 || m.Height != 128 || alpha == 65535 {
		t.Fatal("image resize or alpha mismatch")
	}
	if _, err = db.Write.Exec("INSERT INTO apps(id,resource_uid,slug,name,created_at,updated_at) VALUES(1,?,'live','Live',0,0)", uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Write.Exec("INSERT INTO app_media VALUES(1,?,'icon',0,'Live test')", m.ID); err != nil {
		t.Fatal(err)
	}
	root := os.Getenv("HUB_P1_ARTIFACT_DIR")
	if root == "" {
		root = t.TempDir()
	} else {
		root = filepath.Join(root, run)
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	manifest, err := backup.Export(ctx, db, filepath.Join(root, "exports"), "p1-content")
	if err != nil {
		t.Fatal(err)
	}
	restoredPath := filepath.Join(root, "restored.db")
	if _, err = backup.Extract(ctx, manifest, restoredPath); err != nil {
		t.Fatal(err)
	}
	restored, err := database.Open(restoredPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	if err = restored.Integrity(ctx); err != nil {
		t.Fatal(err)
	}
	var oldKey string
	if err = restored.Read.QueryRow("SELECT object_key FROM media JOIN app_media ON media.id=app_media.media_id WHERE app_id=1").Scan(&oldKey); err != nil || oldKey != m.ObjectKey {
		t.Fatal("restored image reference changed", err)
	}
	r, err = objects.Get(ctx, strings.TrimPrefix(oldKey, prefix))
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	report := map[string]any{"run_id": run, "object_key": m.ObjectKey, "sha256": m.SHA256, "width": m.Width, "height": m.Height, "alpha_preserved": true, "duplicate_id_preserved": true, "restored_reference_readable": true, "duration_seconds": time.Since(started).Seconds(), "cdn_verified": false}
	b, _ = json.MarshalIndent(report, "", "  ")
	if err = os.WriteFile(filepath.Join(root, "report.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	t.Log("R2 P1 upload, deduplication, final-byte hash and restored reference passed; run", run)
}
