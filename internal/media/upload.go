package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/database"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"sync/atomic"
	"time"
)

const MaxUploadBytes = 10 << 20
const MaxPixels = 16_000_000

type Item struct {
	ID          int64  `json:"id"`
	ObjectKey   string `json:"object_key"`
	SHA256      string `json:"sha256"`
	ContentType string `json:"content_type"`
	SizeBytes   int64  `json:"size_bytes"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	SourceURL   string `json:"source_url"`
	RightsNote  string `json:"rights_note"`
	Revision    int64  `json:"revision"`
	URL         string `json:"url"`
}
type Uploader struct {
	DB                             *database.DB
	Storage                        *Storage
	slots                          chan struct{}
	active                         chan struct{}
	puts, putErrors                atomic.Int64
	lastPutSuccess, lastPutFailure atomic.Int64
}

type StorageStatus struct {
	Configured  bool       `json:"configured"`
	Puts        int64      `json:"puts"`
	Errors      int64      `json:"errors"`
	LastSuccess *time.Time `json:"last_success_at"`
	LastFailure *time.Time `json:"last_failure_at"`
}

func (u *Uploader) Status() StorageStatus {
	stamp := func(n int64) *time.Time {
		if n == 0 {
			return nil
		}
		v := time.Unix(n, 0).UTC()
		return &v
	}
	return StorageStatus{u.Storage != nil, u.puts.Load(), u.putErrors.Load(), stamp(u.lastPutSuccess.Load()), stamp(u.lastPutFailure.Load())}
}

func NewUploader(db *database.DB, storage *Storage) *Uploader {
	return &Uploader{DB: db, Storage: storage, slots: make(chan struct{}, 5), active: make(chan struct{}, 1)}
}

// Acquire is called before multipart parsing/body reading, so queued requests retain no decoded pixels.
func (u *Uploader) Acquire(ctx context.Context) (func(), error) {
	select {
	case u.slots <- struct{}{}:
	default:
		return nil, &apperror.Error{Status: 429, Code: "media_queue_full", Message: "图片处理队列已满，请稍后重试"}
	}
	select {
	case u.active <- struct{}{}:
		return func() { <-u.active; <-u.slots }, nil
	case <-ctx.Done():
		<-u.slots
		return nil, ctx.Err()
	}
}
func (u *Uploader) Upload(ctx context.Context, r io.Reader, kind, rights string, actor int64) (Item, error) {
	var item Item
	if kind != "icons" && kind != "screenshots" && kind != "covers" {
		return item, apperror.Invalid("图片用途无效")
	}
	if len(rights) > 2000 {
		return item, apperror.Invalid("图片使用说明过长")
	}
	data, err := io.ReadAll(io.LimitReader(r, MaxUploadBytes+1))
	if err != nil {
		return item, err
	}
	if len(data) > MaxUploadBytes {
		return item, &apperror.Error{Status: 413, Code: "media_too_large", Message: "图片不能超过 10 MiB"}
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg" && format != "webp") {
		return item, apperror.Invalid("仅支持 PNG、JPEG 和 WebP 图片")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxPixels/cfg.Height {
		return item, apperror.Invalid("图片不能超过 1600 万像素")
	}
	img, actual, err := image.Decode(bytes.NewReader(data))
	if err != nil || actual != format || img.Bounds().Dx() != cfg.Width || img.Bounds().Dy() != cfg.Height {
		return item, apperror.Invalid("图片内容无效")
	}
	limit := 1600
	if kind == "icons" {
		limit = 256
	}
	width, height := cfg.Width, cfg.Height
	if max(width, height) > limit {
		if width >= height {
			height = max(1, height*limit/width)
			width = limit
		} else {
			width = max(1, width*limit/height)
			height = limit
		}
		resized := image.NewNRGBA(image.Rect(0, 0, width, height))
		draw.CatmullRom.Scale(resized, resized.Bounds(), img, img.Bounds(), draw.Src, nil)
		img = resized
	}
	var encoded bytes.Buffer
	extension, contentType := "png", "image/png"
	if format == "jpeg" {
		extension = "jpg"
		contentType = "image/jpeg"
		err = jpeg.Encode(&encoded, img, &jpeg.Options{Quality: 85})
	} else {
		err = png.Encode(&encoded, img)
	}
	if err != nil {
		return item, err
	}
	if u.Storage == nil {
		return item, apperror.Unavailable("图片存储尚未配置")
	}
	u.puts.Add(1)
	key, err := u.Storage.PutEncoded(ctx, kind, extension, encoded.Bytes())
	if err != nil {
		u.putErrors.Add(1)
		u.lastPutFailure.Store(time.Now().Unix())
		return item, apperror.Unavailable("图片存储写入失败，请重试")
	}
	u.lastPutSuccess.Store(time.Now().Unix())
	h := sha256.Sum256(encoded.Bytes())
	item = Item{ObjectKey: key, SHA256: hex.EncodeToString(h[:]), ContentType: contentType, SizeBytes: int64(encoded.Len()), Width: width, Height: height, RightsNote: rights, Revision: 1}
	tx, err := u.DB.Write.BeginTx(ctx, nil)
	if err != nil {
		return item, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `INSERT INTO media(object_key,sha256,content_type,size_bytes,width,height,rights_note,created_at,unreferenced_at) VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(object_key) DO UPDATE SET deleted_at=NULL,revision=CASE WHEN deleted_at IS NOT NULL THEN revision+1 ELSE revision END RETURNING id,revision,rights_note,source_url`, key, item.SHA256, contentType, item.SizeBytes, width, height, rights, time.Now().Unix(), time.Now().Unix()).Scan(&item.ID, &item.Revision, &item.RightsNote, &item.SourceURL)
	if err != nil {
		return item, err
	}
	item.URL, err = u.Storage.URL(item.ObjectKey)
	if err != nil {
		return item, err
	}
	if err = database.Audit(ctx, tx, actor, "media.upload", "media", item.ID, nil, item); err != nil {
		return item, err
	}
	return item, tx.Commit()
}
func (u *Uploader) Get(ctx context.Context, id int64) (Item, error) {
	var m Item
	err := u.DB.Read.QueryRowContext(ctx, "SELECT id,object_key,sha256,content_type,size_bytes,width,height,source_url,rights_note,revision FROM media WHERE id=? AND deleted_at IS NULL", id).Scan(&m.ID, &m.ObjectKey, &m.SHA256, &m.ContentType, &m.SizeBytes, &m.Width, &m.Height, &m.SourceURL, &m.RightsNote, &m.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return m, apperror.NotFound()
	}
	if err != nil {
		return m, err
	}
	if u.Storage != nil {
		m.URL, err = u.Storage.URL(m.ObjectKey)
	}
	return m, err
}
