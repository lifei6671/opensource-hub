package config

import "testing"

func TestSnapshotReaderOptionalCredentials(t *testing.T) {
	t.Setenv("SNAPSHOT_R2_ACCESS_KEY_ID", "writer")
	t.Setenv("SNAPSHOT_R2_SECRET_ACCESS_KEY", "writer-secret")
	t.Setenv("SNAPSHOT_READ_R2_ACCESS_KEY_ID", "reader")
	t.Setenv("SNAPSHOT_READ_R2_SECRET_ACCESS_KEY", "reader-secret")
	c, e := Load()
	if e != nil {
		t.Fatal(e)
	}
	if c.SnapshotRead.AccessKey != "reader" || c.SnapshotRead.SecretKey != "reader-secret" || c.SnapshotRead.Bucket != c.Snapshot.Bucket || c.SnapshotRead.Prefix != c.Snapshot.Prefix {
		t.Fatal("reader configuration differs or reuses writer")
	}
	t.Setenv("SNAPSHOT_READ_R2_ACCESS_KEY_ID", "")
	t.Setenv("SNAPSHOT_READ_R2_SECRET_ACCESS_KEY", "")
	c, e = Load()
	if e != nil || c.SnapshotRead.AccessKey != "writer" || c.SnapshotRead.SecretKey != "writer-secret" {
		t.Fatal("default reader did not reuse configured writer")
	}
	t.Setenv("SNAPSHOT_READ_R2_ACCESS_KEY_ID", "reader")
	c, e = Load()
	if e != nil || c.SnapshotRead.SecretKey != "" {
		t.Fatal("partial reader silently mixed writer secret")
	}
}

func TestStorageConfigurationRequiresIsolationAndHTTPS(t *testing.T) {
	valid := Storage{Endpoint: "https://account.r2.cloudflarestorage.com", Bucket: "bucket", AccessKey: "key", SecretKey: "secret", Prefix: "isolated/test"}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Storage){func(s *Storage) { s.Endpoint = "http://example.com" }, func(s *Storage) { s.Prefix = "" }, func(s *Storage) { s.Prefix = "../production" }, func(s *Storage) { s.SecretKey = "" }, func(s *Storage) { s.Endpoint = "https://user:password@example.com" }} {
		bad := valid
		change(&bad)
		if err := bad.Validate(); err == nil {
			t.Fatal("invalid storage config accepted")
		}
	}
}

func TestGitHubRateConfiguration(t *testing.T) {
	for _, raw := range []string{"0", "-1", "2", "NaN", "+Inf", "bad"} {
		t.Setenv("GITHUB_REQUESTS_PER_SECOND", raw)
		if _, e := Load(); e == nil {
			t.Fatalf("invalid rate accepted %s", raw)
		}
	}
	t.Setenv("GITHUB_REQUESTS_PER_SECOND", "0.5")
	c, e := Load()
	if e != nil || c.GitHubRequestsPerSecond != 0.5 {
		t.Fatal(c.GitHubRequestsPerSecond, e)
	}
}
