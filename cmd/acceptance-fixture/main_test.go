package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lifei6671/opensource-hub/internal/ops"
)

func TestFixtureReplicaRequiresDedicatedTestAndCreatesFreshPrefix(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	input := map[string]any{"schema_version": 1, "environment": "dedicated-test", "endpoint": "https://example.invalid", "bucket": "dedicated-bucket", "prefix": "allowed/test", "primary": map[string]string{"access_key_id": "test-key", "secret_access_key": "test-secret"}}
	save := func() {
		b, e := json.Marshal(input)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(path, b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	save()
	s := ops.State{InstanceUID: "unchanged"}
	_, e := fixtureReplica(path, &s)
	if e != nil || !strings.HasPrefix(s.ReplicaPrefix, "allowed/test/performance/") || !strings.HasSuffix(s.ReplicaPrefix, "/app.db") || s.InstanceUID != "unchanged" {
		t.Fatal(s, e)
	}
	second := ops.State{}
	_, e = fixtureReplica(path, &second)
	if e != nil || s.ReplicaPrefix == second.ReplicaPrefix {
		t.Fatal("replica chain reused", e)
	}
	for _, environment := range []string{"production", "test", ""} {
		input["environment"] = environment
		save()
		if _, e = fixtureReplica(path, &ops.State{}); e == nil {
			t.Fatal("non-dedicated config accepted", environment)
		}
	}
	input["environment"] = "dedicated-test"
	input["prefix"] = ""
	save()
	if _, e = fixtureReplica(path, &ops.State{}); e == nil {
		t.Fatal("empty prefix accepted")
	}
}
