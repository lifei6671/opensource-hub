package web

import (
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/lifei6671/opensource-hub/internal/config"
	"github.com/lifei6671/opensource-hub/internal/ops"
	"github.com/lifei6671/opensource-hub/internal/testutil"
	"go.uber.org/zap"
)

func TestHealthReadinessAndErrors(t *testing.T) {
	db := testutil.DB(t)
	c := config.Config{StatePath: filepath.Join(t.TempDir(), "state.json"), Backup: config.Storage{Prefix: "test"}}
	r := Router(c, db, zap.NewNop())
	for path, want := range map[string]int{"/healthz": 200, "/readyz": 503, "/api/v1/apps": 404} {
		req := httptest.NewRequest("GET", path, nil)
		resp := httptest.NewRecorder()
		r.ServeHTTP(resp, req)
		if resp.Code != want {
			t.Fatalf("%s=%d want=%d", path, resp.Code, want)
		}
		if resp.Header().Get("Cache-Control") != "no-store" || resp.Header().Get("X-Request-ID") == "" {
			t.Fatal("missing response protection or request identity")
		}
	}
	if _, err := db.Write.Exec("INSERT INTO settings VALUES('instance_uid','uid'),('replica_prefix','test')"); err != nil {
		t.Fatal(err)
	}
	if err := ops.SaveState(c.StatePath, ops.State{SchemaVersion: 1, InstanceUID: "uid", ReplicaPrefix: "test", ReplayComplete: true}); err != nil {
		t.Fatal(err)
	}
	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, httptest.NewRequest("GET", "/readyz", nil))
	if resp.Code != 200 {
		t.Fatalf("ready=%d %s", resp.Code, resp.Body)
	}
}
