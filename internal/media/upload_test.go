package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"github.com/lifei6671/opensource-hub/internal/testutil"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"
)

func uploadFixture(t *testing.T) (*Uploader, *testutil.Store) {
	t.Helper()
	db := testutil.DB(t)
	if _, err := db.Write.Exec("INSERT INTO admins VALUES(1,'admin','unused-test-hash',0)"); err != nil {
		t.Fatal(err)
	}
	store := &testutil.Store{}
	return NewUploader(db, &Storage{Objects: store, BaseURL: "https://assets.example", Prefix: ""}), store
}
func imageData(t *testing.T, w, h int) []byte {
	t.Helper()
	image := image.NewNRGBA(image.Rect(0, 0, w, h))
	image.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 100})
	var b bytes.Buffer
	if err := png.Encode(&b, image); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func TestUploadReencodesResizesTransparencyAndDeduplicates(t *testing.T) {
	u, store := uploadFixture(t)
	input := imageData(t, 512, 256)
	m, err := u.Upload(t.Context(), bytes.NewReader(input), "icons", "有使用授权", 1)
	if err != nil {
		t.Fatal(err)
	}
	if m.Width != 256 || m.Height != 128 || m.ContentType != "image/png" || len(store.Objects) != 1 {
		t.Fatalf("unexpected media %+v", m)
	}
	content := store.Objects[m.ObjectKey]
	img, err := png.Decode(bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, alpha := img.At(0, 0).RGBA()
	if alpha == 65535 {
		t.Fatal("transparency lost")
	}
	same, err := u.Upload(t.Context(), bytes.NewReader(input), "icons", "second upload", 1)
	if err != nil || same.ID != m.ID || same.Revision != m.Revision {
		t.Fatal("duplicate changed media identity")
	}
	if _, err = u.DB.Write.Exec("INSERT INTO apps(id,resource_uid,slug,name,created_at,updated_at) VALUES(1,'uid','app','App',0,0)"); err != nil {
		t.Fatal(err)
	}
	if _, err = u.DB.Write.Exec("INSERT INTO app_media VALUES(1,?,'icon',0,'图标')", m.ID); err != nil {
		t.Fatal(err)
	}
	if err = u.Delete(t.Context(), m.ID, m.Revision, 1, true); err == nil {
		t.Fatal("referenced image removed")
	}
}
func TestRejectFakeOversizedAndStorageFailureBeforeDBReference(t *testing.T) {
	u, store := uploadFixture(t)
	cases := [][]byte{[]byte("<svg><script>alert(1)</script></svg>"), bytes.Repeat([]byte("x"), MaxUploadBytes+1)}
	oversized := imageData(t, 1, 1)
	binary.BigEndian.PutUint32(oversized[16:20], MaxPixels+1)
	binary.BigEndian.PutUint32(oversized[29:33], crc32.ChecksumIEEE(oversized[12:29]))
	cases = append(cases, oversized)
	for _, input := range cases {
		if _, err := u.Upload(t.Context(), bytes.NewReader(input), "icons", "", 1); err == nil {
			t.Fatal("invalid image accepted")
		}
	}
	if len(store.Objects) != 0 {
		t.Fatal("invalid image uploaded")
	}
	store.PutErr = errors.New("R2 unavailable")
	if _, err := u.Upload(t.Context(), bytes.NewReader(imageData(t, 1, 1)), "icons", "", 1); err == nil {
		t.Fatal("storage failure hidden")
	}
	var n int
	if err := u.DB.Read.QueryRow("SELECT count(*) FROM media").Scan(&n); err != nil || n != 0 {
		t.Fatal("DB reference committed after failed storage")
	}
	store.PutErr = nil
	u.DB.Write.Close()
	if _, err := u.Upload(t.Context(), bytes.NewReader(imageData(t, 1, 1)), "icons", "", 1); err == nil {
		t.Fatal("DB failure hidden")
	}
	if len(store.Objects) != 1 {
		t.Fatal("expected an unreferenced R2 orphan for delayed collection")
	}
}
func TestBoundedProcessingQueueAndCancellation(t *testing.T) {
	u, _ := uploadFixture(t)
	release, err := u.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	results := make(chan error, 4)
	for range 4 {
		go func() {
			release, err := u.Acquire(ctx)
			if err == nil {
				release()
			}
			results <- err
		}()
	}
	deadline := time.Now().Add(time.Second)
	for len(u.slots) != 5 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if len(u.slots) != 5 {
		t.Fatal("queue did not fill")
	}
	if _, err = u.Acquire(t.Context()); err == nil {
		t.Fatal("sixth request accepted")
	}
	cancel()
	for range 4 {
		if err = <-results; !errors.Is(err, context.Canceled) {
			t.Fatalf("queued cancellation: %v", err)
		}
	}
	release()
	if len(u.slots) != 0 || len(u.active) != 0 {
		t.Fatal("processing budget leaked")
	}
}
