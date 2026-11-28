package integration

import (
	"strings"
	"testing"
)

func TestRecoveryEnvironmentPassesPasswordWithoutCLIExposure(t *testing.T) {
	values := map[string]string{"ADMIN_PASSWORD": "isolated-drill-password", "BACKUP_R2_ACCESS_KEY_ID": "test-key", "BACKUP_R2_SECRET_ACCESS_KEY": "test-secret", "SQLITE_PATH": "/data/live.db", "OPS_STATE_PATH": "/data/live.db.state.json", "BACKUP_REPLICA_PREFIX": "source-generation"}
	args := recoveryEnvironment(values, "recovered-generation")
	joined := strings.Join(args, " ")
	for _, secret := range []string{"isolated-drill-password", "test-key", "test-secret"} {
		if strings.Contains(joined, secret) {
			t.Fatal("credential exposed in Docker arguments")
		}
	}
	present := map[string]bool{}
	for i := 0; i < len(args); i += 2 {
		if args[i] != "-e" {
			t.Fatal("invalid Docker env flag")
		}
		present[args[i+1]] = true
	}
	for _, expected := range []string{"ADMIN_PASSWORD", "BACKUP_R2_ACCESS_KEY_ID", "BACKUP_R2_SECRET_ACCESS_KEY", "SQLITE_PATH=/data/recovered.db", "OPS_STATE_PATH=/data/recovered.db.state.json", "BACKUP_REPLICA_PREFIX=recovered-generation"} {
		if !present[expected] {
			t.Fatalf("missing recovery environment %s", expected)
		}
	}
	if values["BACKUP_REPLICA_PREFIX"] != "source-generation" {
		t.Fatal("source environment mutated")
	}
}
