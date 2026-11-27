package config

import "testing"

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
