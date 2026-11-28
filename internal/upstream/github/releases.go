package github

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type ID string

func (i *ID) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		var s string
		if e := json.Unmarshal(b, &s); e != nil {
			return e
		}
		b = []byte(s)
	}
	n, e := strconv.ParseUint(string(b), 10, 64)
	if e != nil || n == 0 {
		return fmt.Errorf("invalid GitHub numeric identity")
	}
	*i = ID(strconv.FormatUint(n, 10))
	return nil
}

type Release struct {
	ID          ID         `json:"id"`
	Tag         string     `json:"tag_name"`
	Name        string     `json:"name"`
	Body        string     `json:"body"`
	Draft       bool       `json:"draft"`
	Prerelease  bool       `json:"prerelease"`
	PublishedAt *time.Time `json:"published_at"`
}
type Asset struct {
	ID        ID        `json:"id"`
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	Digest    string    `json:"digest"`
	URL       string    `json:"browser_download_url"`
	UpdatedAt time.Time `json:"updated_at"`
	State     string    `json:"state"`
}

func DecodeReleases(b []byte) ([]Release, error) {
	var list []Release
	if len(bytes.TrimSpace(b)) == 0 || bytes.TrimSpace(b)[0] != '[' {
		return nil, fmt.Errorf("release list is not an array")
	}
	if e := json.Unmarshal(b, &list); e != nil {
		return nil, e
	}
	seen := map[ID]bool{}
	for _, r := range list {
		if r.ID == "" || r.Tag == "" || len(r.Tag) > 1000 || len(r.Body) > 200000 || seen[r.ID] {
			return nil, fmt.Errorf("invalid or duplicate release")
		}
		seen[r.ID] = true
	}
	return list, nil
}
func DecodeAssets(b []byte, owner, repo string) ([]Asset, error) {
	var list []Asset
	if len(bytes.TrimSpace(b)) == 0 || bytes.TrimSpace(b)[0] != '[' {
		return nil, fmt.Errorf("asset list is not an array")
	}
	if e := json.Unmarshal(b, &list); e != nil {
		return nil, e
	}
	seen := map[ID]bool{}
	for _, a := range list {
		if strings.HasPrefix(a.Digest, "sha256:") {
			digest, e := hex.DecodeString(strings.TrimPrefix(a.Digest, "sha256:"))
			if e != nil || len(digest) != 32 {
				return nil, fmt.Errorf("invalid upstream SHA-256")
			}
		}
		if a.ID == "" || a.Name == "" || len(a.Name) > 1000 || a.Size < 0 || a.UpdatedAt.IsZero() || seen[a.ID] || !OfficialAssetURL(a.URL, owner, repo, a.Name) {
			return nil, fmt.Errorf("invalid or duplicate asset identity or URL")
		}
		seen[a.ID] = true
	}
	return list, nil
}
func OfficialAssetURL(raw, owner, repo, name string) bool {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	p := strings.Split(strings.TrimPrefix(u.EscapedPath(), "/"), "/")
	if len(p) != 6 || p[2] != "releases" || p[3] != "download" || p[4] == "" {
		return false
	}
	o, e1 := url.PathUnescape(p[0])
	r, e2 := url.PathUnescape(p[1])
	n, e3 := url.PathUnescape(p[5])
	return e1 == nil && e2 == nil && e3 == nil && strings.EqualFold(o, owner) && strings.EqualFold(r, repo) && n == name && n != "." && n != ".." && !strings.ContainsAny(n, "/\\")
}
