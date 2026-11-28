// Package download validates stored, reviewed destinations. It never fetches binaries.
package download

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/url"
	"regexp"
	"strings"

	"github.com/lifei6671/opensource-hub/internal/upstream/github"
)

func Fingerprint(repositoryID, releaseID, assetID, name string, size int64, digest string, updated int64, rawURL string) string {
	b, _ := json.Marshal([]any{repositoryID, releaseID, assetID, name, size, digest, updated, rawURL})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

var hostLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func validHost(host string) bool {
	if len(host) > 253 || host != strings.ToLower(host) || net.ParseIP(host) != nil {
		return false
	}
	parts := strings.Split(host, ".")
	if len(parts) < 2 {
		return false
	}
	for _, s := range parts {
		if !hostLabel.MatchString(s) {
			return false
		}
	}
	switch parts[len(parts)-1] {
	case "local", "localhost", "internal", "invalid", "test":
		return false
	}
	return true
}
func fixedURL(raw, host string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "https" && u.Host == host && validHost(host) && u.User == nil && u.RawQuery == "" && u.Fragment == "" && u.Opaque == "" && len(raw) <= 4000
}

func target(p Provider, a Identity, mirror string) (string, bool) {
	if !github.OfficialAssetURL(a.URL, a.Owner, a.Repository, a.Name) {
		return "", false
	}
	switch p.Type {
	case "official":
		return a.URL, p.Host == "github.com" && p.Template == ""
	case "mirror":
		return mirror, fixedURL(mirror, p.Host) && p.Template == ""
	case "github_proxy":
		marker := "{official_url}"
		if strings.Contains(p.Template, "{official_url_encoded}") {
			marker = "{official_url_encoded}"
		}
		if strings.Count(p.Template, marker) != 1 || strings.Contains(strings.ReplaceAll(p.Template, marker, ""), "{") || strings.Contains(strings.ReplaceAll(p.Template, marker, ""), "}") {
			return "", false
		}
		// Prefix paths only: no credentials, query forwarding or caller-controlled hosts.
		probe := strings.Replace(p.Template, marker, "file", 1)
		if !fixedURL(probe, p.Host) || !strings.HasSuffix(p.Template, marker) {
			return "", false
		}
		value := a.URL
		if marker == "{official_url_encoded}" {
			value = url.PathEscape(value)
		}
		return strings.Replace(p.Template, marker, value, 1), true
	}
	return "", false
}
