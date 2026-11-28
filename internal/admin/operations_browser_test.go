package admin_test

import (
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lifei6671/opensource-hub/internal/web"
)

// Synthetic local data and media; interactive imports use the public GitHub API.
func TestOperationsBrowserServer(t *testing.T) {
	if os.Getenv("HUB_P2_OPERATIONS_BROWSER_SERVER") != "1" {
		t.Skip("P2 browser fixture is opt-in")
	}
	h := setupPublic(t)
	h.handler.Config.BaseURL = "https://localhost:18447"
	h.handler.StartedAt = time.Now().UTC()
	h.router = web.Router(h.handler.Config, h.handler.Catalog.DB, h.handler.Log, h.handler)
	db := h.handler.Catalog.DB
	for i, name := range []string{"LocalSend", "Krita", "Joplin"} {
		id := i + 2
		if _, e := db.Write.Exec(`INSERT INTO apps(id,resource_uid,slug,name,tagline,description_md,visibility,approval_state,created_at,updated_at) VALUES(?,?,?,?,?,?,'published','approved',?,?)`, id, fmt.Sprintf("fixture-%d", id), fmt.Sprintf("sample-%d", id), name, "本机运营验收样例", "样例介绍", time.Now().Unix(), time.Now().Unix()); e != nil {
			t.Fatal(e)
		}
	}
	now := time.Now().UTC()
	for i := 0; i < 14; i++ {
		day := now.AddDate(0, 0, -i).Format("2006-01-02")
		if _, e := db.Write.Exec(`INSERT INTO daily_site_stats VALUES(?,'page_view',?),(?,'download_click',?);INSERT INTO daily_app_stats VALUES(?,1,'page_view',?),(?,1,'download_click',?);INSERT INTO daily_source_stats VALUES(?,1,?)`, day, (14-i)*11, day, (14-i)*3, day, (14-i)*5, day, 14-i, day, 14-i); e != nil {
			t.Fatal(e)
		}
	}
	h.handler.Config.GitHubToken = os.Getenv("GITHUB_TOKEN")
	configureBrowserGitHub(h)
	startBrowserSync(t, h)
	stop := make(chan struct{})
	var once sync.Once
	h.router.POST("/__test_stop", func(c *gin.Context) { c.Status(204); once.Do(func() { close(stop) }) })
	listener, e := net.Listen("tcp", "127.0.0.1:18447")
	if e != nil {
		t.Fatal(e)
	}
	server := httptest.NewUnstartedServer(h.router)
	server.Listener.Close()
	server.Listener = listener
	server.StartTLS()
	defer server.Close()
	t.Log("P2 fixture ready: https://localhost:18447/ (synthetic data)")
	select {
	case <-stop:
	case <-time.After(45 * time.Minute):
		t.Fatal("P2 browser fixture timed out")
	}
}
