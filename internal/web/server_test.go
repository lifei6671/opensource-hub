package web

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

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

func TestReadinessDoesNotWaitForBusinessReadPool(t *testing.T) {
	db := testutil.DB(t)
	c := config.Config{StatePath: filepath.Join(t.TempDir(), "state.json"), Backup: config.Storage{Prefix: "test"}}
	if _, e := db.Write.Exec("INSERT INTO settings VALUES('instance_uid','uid'),('replica_prefix','test')"); e != nil {
		t.Fatal(e)
	}
	s := ops.State{SchemaVersion: 1, InstanceUID: "uid", ReplicaPrefix: "test", ReplayComplete: true}
	if e := ops.SaveState(c.StatePath, s); e != nil {
		t.Fatal(e)
	}
	r := Router(c, db, zap.NewNop())
	var held []*sql.Conn
	for i := 0; i < db.Read.Stats().MaxOpenConnections; i++ {
		conn, e := db.Read.Conn(t.Context())
		if e != nil {
			t.Fatal(e)
		}
		held = append(held, conn)
	}
	defer func() {
		for _, conn := range held {
			conn.Close()
		}
	}()
	check := func(want int) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		defer cancel()
		resp := httptest.NewRecorder()
		r.ServeHTTP(resp, httptest.NewRequest("GET", "/readyz", nil).WithContext(ctx))
		if resp.Code != want {
			t.Fatalf("readiness=%d, want %d: %s", resp.Code, want, resp.Body)
		}
	}
	check(200)
	if _, e := db.Write.Exec("UPDATE settings SET value='other-generation' WHERE key='replica_prefix'"); e != nil {
		t.Fatal(e)
	}
	check(503)
	if _, e := db.Write.Exec("UPDATE settings SET value='test' WHERE key='replica_prefix'"); e != nil {
		t.Fatal(e)
	}
	s.ReplayComplete = false
	if e := ops.SaveState(c.StatePath, s); e != nil {
		t.Fatal(e)
	}
	check(503)
	s.ReplayComplete = true
	if e := ops.SaveState(c.StatePath, s); e != nil {
		t.Fatal(e)
	}
	if _, e := db.Probe.Exec("INSERT INTO settings VALUES('must-not-write','x')"); e == nil {
		t.Fatal("health connection can write")
	}
	if e := db.Probe.Close(); e != nil {
		t.Fatal(e)
	}
	check(503)
}
