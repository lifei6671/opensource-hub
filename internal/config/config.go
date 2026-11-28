package config

import (
	"fmt"
	"math"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Storage struct {
	Endpoint  string
	Bucket    string
	AccessKey string
	SecretKey string
	Prefix    string
}

type Config struct {
	AdminPassword           string `json:"-"`
	Environment             string
	Address                 string
	BaseURL                 string
	SQLitePath              string
	StatePath               string
	DictionaryDir           string
	MediaBaseURL            string
	Media                   Storage
	Backup                  Storage
	Snapshot                Storage
	SnapshotRead            Storage
	SecurityEvent           Storage
	GitHubToken             string
	GitHubRequestsPerSecond float64
	TrustedProxyCIDRs       []string
	LitestreamMetricsURL    string
	SourceHealthChecks      bool
}

func Load() (Config, error) {
	get := func(key, fallback string) string {
		if v := os.Getenv(key); v != "" {
			return v
		}
		return fallback
	}
	c := Config{Environment: get("APP_ENV", "development"), Address: get("APP_ADDR", "127.0.0.1:8080"), BaseURL: get("APP_BASE_URL", "http://localhost:8080"), SQLitePath: get("SQLITE_PATH", "data/app.db"), DictionaryDir: os.Getenv("JIEBA_DICT_DIR"), MediaBaseURL: os.Getenv("MEDIA_BASE_URL")}
	if c.Environment != "development" && c.Environment != "test" && c.Environment != "production" {
		return c, fmt.Errorf("invalid APP_ENV")
	}
	c.AdminPassword = os.Getenv("ADMIN_PASSWORD")
	var err error
	c.SQLitePath, err = filepath.Abs(c.SQLitePath)
	if err != nil {
		return c, err
	}
	c.StatePath = get("OPS_STATE_PATH", c.SQLitePath+".state.json")
	u, err := url.Parse(c.BaseURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return c, fmt.Errorf("invalid APP_BASE_URL")
	}
	if c.Environment == "production" && u.Scheme != "https" {
		return c, fmt.Errorf("production APP_BASE_URL requires HTTPS")
	}
	if _, _, err := net.SplitHostPort(c.Address); err != nil {
		return c, fmt.Errorf("invalid APP_ADDR: %w", err)
	}
	endpoint := ""
	if id := os.Getenv("CF_ACCOUNT_ID"); id != "" {
		endpoint = "https://" + id + ".r2.cloudflarestorage.com"
	}
	storage := func(name, prefix string) Storage {
		return Storage{Endpoint: get(name+"_R2_ENDPOINT", endpoint), Bucket: os.Getenv(name + "_R2_BUCKET"), AccessKey: os.Getenv(name + "_R2_ACCESS_KEY_ID"), SecretKey: os.Getenv(name + "_R2_SECRET_ACCESS_KEY"), Prefix: get(name+"_PREFIX", prefix)}
	}
	c.Media = storage("MEDIA", "media/")
	c.Backup = storage("BACKUP", "")
	c.Backup.Prefix = os.Getenv("BACKUP_REPLICA_PREFIX")
	c.Snapshot = storage("SNAPSHOT", "snapshots/"+c.Environment+"/")
	c.SnapshotRead = c.Snapshot
	if key, secret := os.Getenv("SNAPSHOT_READ_R2_ACCESS_KEY_ID"), os.Getenv("SNAPSHOT_READ_R2_SECRET_ACCESS_KEY"); key != "" || secret != "" {
		c.SnapshotRead.AccessKey, c.SnapshotRead.SecretKey = key, secret
	}
	c.SecurityEvent = storage("SECURITY_EVENT", "security-events/"+c.Environment+"/")
	c.GitHubToken = os.Getenv("GITHUB_TOKEN")
	c.LitestreamMetricsURL = os.Getenv("LITESTREAM_METRICS_URL")
	if c.LitestreamMetricsURL != "" {
		v, e := url.Parse(c.LitestreamMetricsURL)
		if e != nil || v.Host == "" || (v.Scheme != "http" && v.Scheme != "https") || v.User != nil || v.RawQuery != "" || v.Fragment != "" || v.Path != "/metrics" {
			return c, fmt.Errorf("LITESTREAM_METRICS_URL must be an internal HTTP(S) /metrics endpoint")
		}
	}
	c.SourceHealthChecks, err = strconv.ParseBool(get("SOURCE_HEALTH_CHECKS_ENABLED", "false"))
	if err != nil {
		return c, fmt.Errorf("invalid SOURCE_HEALTH_CHECKS_ENABLED")
	}
	c.GitHubRequestsPerSecond, err = strconv.ParseFloat(get("GITHUB_REQUESTS_PER_SECOND", "1"), 64)
	if err != nil || math.IsNaN(c.GitHubRequestsPerSecond) || math.IsInf(c.GitHubRequestsPerSecond, 0) || c.GitHubRequestsPerSecond <= 0 || c.GitHubRequestsPerSecond > 1 {
		return c, fmt.Errorf("GITHUB_REQUESTS_PER_SECOND must be greater than zero and at most 1")
	}
	if raw := os.Getenv("TRUSTED_PROXY_CIDRS"); raw != "" {
		for _, cidr := range strings.Split(raw, ",") {
			cidr = strings.TrimSpace(cidr)
			if _, _, err := net.ParseCIDR(cidr); err != nil {
				return c, fmt.Errorf("invalid TRUSTED_PROXY_CIDRS")
			}
			c.TrustedProxyCIDRs = append(c.TrustedProxyCIDRs, cidr)
		}
	}
	return c, nil
}

func (s Storage) Validate() error {
	u, err := url.Parse(s.Endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("R2 endpoint must be an HTTPS origin")
	}
	if u.Path != "" && u.Path != "/" {
		return fmt.Errorf("R2 endpoint must not include a path")
	}
	if s.Bucket == "" || s.AccessKey == "" || s.SecretKey == "" {
		return fmt.Errorf("R2 bucket and credentials are required")
	}
	if s.Prefix == "" || strings.HasPrefix(s.Prefix, "/") || strings.Contains(s.Prefix, "..") || strings.Contains(s.Prefix, "\\") {
		return fmt.Errorf("a nonempty isolated R2 prefix is required")
	}
	return nil
}
