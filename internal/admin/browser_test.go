package admin_test

import (
	"context"
	"github.com/gin-gonic/gin"
	"github.com/lifei6671/opensource-hub/internal/media"
	"github.com/lifei6671/opensource-hub/internal/testutil"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// Opt-in, loopback-only fixture for the real browser acceptance workflow.
func TestBrowserServer(t *testing.T) {
	if os.Getenv("HUB_P1_BROWSER_SERVER") != "1" {
		t.Skip("browser acceptance fixture is opt-in")
	}
	h := setup(t)
	workerCtx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	defer func() { cancel(); <-done }()
	go func() { defer close(done); h.handler.Sync.Run(workerCtx) }()
	h.handler.Config.BaseURL = "https://localhost:18443"
	store := &testutil.Store{}
	h.handler.Media.Storage = &media.Storage{Objects: store, BaseURL: "https://localhost:18443/test-media"}
	h.router.GET("/test-media/*key", func(c *gin.Context) {
		r, err := store.Get(c.Request.Context(), strings.TrimPrefix(c.Param("key"), "/"))
		if err != nil {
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
	listener, err := net.Listen("tcp", "127.0.0.1:18443")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(h.router)
	server.Listener.Close()
	server.Listener = listener
	server.StartTLS()
	defer server.Close()
	t.Log("P1 browser fixture ready: https://localhost:18443/admin/; admin / correct-test-password (isolated test data)")
	select {
	case <-stop:
	case <-time.After(20 * time.Minute):
		t.Fatal("browser fixture timed out")
	}
}
