package admin_test

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lifei6671/opensource-hub/internal/media"
	"github.com/lifei6671/opensource-hub/internal/testutil"
	"github.com/lifei6671/opensource-hub/internal/web"
)

// Opt-in loopback fixture: old references outside the first 100 library images.
func TestMediaBrowserServer(t *testing.T) {
	if os.Getenv("HUB_MEDIA_BROWSER_SERVER") != "1" {
		t.Skip("media browser fixture is opt-in")
	}
	h := setupPublic(t)
	h.handler.Config.BaseURL = "https://localhost:18449"
	store := &testutil.Store{}
	h.handler.Media.Storage = &media.Storage{Objects: store, BaseURL: "https://localhost:18449/test-media"}
	h.router = web.Router(h.handler.Config, h.handler.Catalog.DB, h.handler.Log, h.handler)
	var buf bytes.Buffer
	im := image.NewRGBA(image.Rect(0, 0, 72, 72))
	im.Set(0, 0, color.RGBA{R: 100, A: 255})
	if e := png.Encode(&buf, im); e != nil {
		t.Fatal(e)
	}
	for i := 1; i <= 125; i++ {
		key := fmt.Sprintf("icons/fixture-%d.png", i)
		if e := store.Put(t.Context(), key, bytes.NewReader(buf.Bytes()), "image/png", ""); e != nil {
			t.Fatal(e)
		}
		if _, e := h.handler.Catalog.DB.Write.Exec(`INSERT INTO media(id,object_key,sha256,content_type,size_bytes,width,height,created_at) VALUES(?,?,?,'image/png',?,72,72,1)`, i, key, fmt.Sprintf("hash-%d", i), buf.Len()); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := h.handler.Catalog.DB.Write.Exec(`INSERT INTO app_media(app_id,media_id,role,alt_text) VALUES(1,1,'icon','旧图图标');INSERT INTO articles(id,title,url,cover_media_id) VALUES(1,'旧图文章','https://example.com/article',2)`); e != nil {
		t.Fatal(e)
	}
	h.router.GET("/test-media/*key", func(c *gin.Context) {
		r, e := store.Get(c.Request.Context(), strings.TrimPrefix(c.Param("key"), "/"))
		if e != nil {
			c.Status(404)
			return
		}
		defer r.Close()
		c.Header("Content-Type", "image/png")
		io.Copy(c.Writer, r)
	})
	stop := make(chan struct{})
	var once sync.Once
	h.router.POST("/__test_stop", func(c *gin.Context) { c.Status(204); once.Do(func() { close(stop) }) })
	l, e := net.Listen("tcp", "127.0.0.1:18449")
	if e != nil {
		t.Fatal(e)
	}
	server := httptest.NewUnstartedServer(h.router)
	server.Listener.Close()
	server.Listener = l
	server.StartTLS()
	defer server.Close()
	t.Log("Media fixture ready: https://localhost:18449/admin/ (125 synthetic images)")
	select {
	case <-stop:
	case <-time.After(30 * time.Minute):
		t.Fatal("media browser fixture timed out")
	}
}
