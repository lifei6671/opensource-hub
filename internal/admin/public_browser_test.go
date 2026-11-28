package admin_test

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"net"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"
)

// Isolated local fixture, opt-in only. No real credentials, R2 requests or binary fetching.
func TestPublicBrowserServer(t *testing.T) {
	if os.Getenv("HUB_P1_PUBLIC_BROWSER_SERVER") != "1" {
		t.Skip("public browser fixture is opt-in")
	}
	h := setupPublic(t)
	h.handler.Config.BaseURL = "https://localhost:18445"
	h.handler.Media.Storage.BaseURL = "https://localhost:18445/test-media"
	h.router.GET("/test-media/*key", func(c *gin.Context) { c.Status(404) })
	samples := []struct{ name, zh, brief, platform, license string }{
		{"LocalSend", "局域网传输", "在同一网络中的设备之间发送文件，无需账户和云端中转。", "windows", "Apache-2.0"},
		{"RustDesk", "远程桌面", "跨平台远程访问与协助，可按需要部署自己的服务。", "macos", "AGPL-3.0"},
		{"OBS Studio", "录制与直播", "录制屏幕、组合音视频来源，为直播与教程准备内容。", "windows", "GPL-2.0"},
		{"Zed", "代码编辑器", "面向协作和高效开发的代码编辑工具。", "linux", "GPL-3.0"},
		{"Joplin", "笔记工作区", "使用Markdown整理笔记，并在设备间同步资料。", "macos", "AGPL-3.0"},
		{"Krita", "数字绘画", "为插画、概念设计与数字绘画提供完整工具。", "windows", "GPL-3.0"},
	}
	db := h.handler.Catalog.DB
	for i, v := range samples {
		id := int64(i + 2)
		_, e := db.Write.Exec(`INSERT INTO apps(id,resource_uid,slug,name,name_zh,tagline,description_md,kind,license,visibility,approval_state,featured,created_at,updated_at) VALUES(?,?,?,?,?,?,?,'software',?,'published','approved',1,?,?)`, id, fmt.Sprintf("fixture-%d", id), fmt.Sprintf("sample-%d", id), v.name, v.zh, v.brief, "样例介绍，仅供本机浏览器验收。", v.license, id, id)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = db.Write.Exec("INSERT INTO app_categories VALUES(?,1);INSERT INTO app_platforms VALUES(?,?)", id, id, v.platform); e != nil {
			t.Fatal(e)
		}
	}
	_, e := db.Write.Exec(`INSERT INTO media(id,object_key,sha256,content_type,size_bytes,width,height,created_at) VALUES(1,'icons/missing.png','test-image','image/png',1,72,72,1);INSERT INTO app_media(app_id,media_id,role,alt_text) VALUES(1,1,'icon','终端工具图标');`)
	if e != nil {
		t.Fatal(e)
	}
	tx, e := db.Write.BeginTx(t.Context(), nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = h.handler.Catalog.Tokenizer.RebuildTx(t.Context(), tx); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	stop := make(chan struct{})
	var once sync.Once
	h.router.POST("/__test_stop", func(c *gin.Context) { c.Status(204); once.Do(func() { close(stop) }) })
	listener, e := net.Listen("tcp", "127.0.0.1:18445")
	if e != nil {
		t.Fatal(e)
	}
	server := httptest.NewUnstartedServer(h.router)
	server.Listener.Close()
	server.Listener = listener
	server.StartTLS()
	defer server.Close()
	t.Log("Public fixture ready: https://localhost:18445/ (synthetic data)")
	select {
	case <-stop:
	case <-time.After(20 * time.Minute):
		t.Fatal("browser fixture timed out")
	}
}
