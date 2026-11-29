package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"golang.org/x/time/rate"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Repository struct {
	ID          string   `json:"external_id"`
	Owner       string   `json:"owner"`
	Name        string   `json:"repository"`
	URL         string   `json:"repository_url"`
	Description string   `json:"description"`
	Website     string   `json:"website_url"`
	License     string   `json:"license"`
	Stars       int64    `json:"stars"`
	Archived    bool     `json:"archived"`
	Topics      []string `json:"topics,omitempty"`
}
type Client struct {
	HTTP           *http.Client
	BaseURL, Token string
	limiter        *rate.Limiter
	mu             sync.Mutex
	blockedUntil   time.Time
	metrics        Metrics
	waiters        []*waiter
	changed        chan struct{}
	active         bool
	lastRequest    time.Time
}

func New(token string) *Client {
	return &Client{HTTP: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, BaseURL: "https://api.github.com", Token: token, limiter: rate.NewLimiter(1, 1), changed: make(chan struct{})}
}

var part = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

func ParseRepository(raw string) (string, string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", "", apperror.Invalid("请输入标准 GitHub 仓库 HTTPS 地址")
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 2 || !part.MatchString(parts[0]) || !part.MatchString(parts[1]) || parts[0] == "." || parts[0] == ".." || parts[1] == "." || parts[1] == ".." {
		return "", "", apperror.Invalid("仓库地址应为 github.com/owner/repo")
	}
	name := strings.TrimSuffix(parts[1], ".git")
	if name == "" {
		return "", "", apperror.Invalid("仓库名称无效")
	}
	return parts[0], name, nil
}
func (c *Client) GetRepository(ctx context.Context, raw string) (Repository, error) {
	var repo Repository
	owner, name, err := ParseRepository(raw)
	if err != nil {
		return repo, err
	}
	page, err := c.Fetch(ctx, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(name), "", "")
	if err != nil {
		var request *RequestError
		if errors.As(err, &request) && request.Status == 404 {
			return repo, apperror.Invalid("仓库不存在或不是公开仓库")
		}
		return repo, apperror.Unavailable("GitHub 请求暂不可用")
	}
	b := page.Body
	return DecodeRepository(b)
}

func DecodeRepository(b []byte) (Repository, error) {
	var repo Repository
	var payload struct {
		ID          json.Number `json:"id"`
		Name        string      `json:"name"`
		HTMLURL     string      `json:"html_url"`
		Description string      `json:"description"`
		Homepage    string      `json:"homepage"`
		Stars       int64       `json:"stargazers_count"`
		Archived    bool        `json:"archived"`
		Private     bool        `json:"private"`
		Topics      []string    `json:"topics"`
		Owner       struct {
			Login string `json:"login"`
		} `json:"owner"`
		License *struct {
			SPDX string `json:"spdx_id"`
		} `json:"license"`
	}
	if err := json.Unmarshal(b, &payload); err != nil {
		return repo, apperror.Unavailable("GitHub 返回了无效数据")
	}
	if payload.Private {
		return repo, apperror.Invalid("只能收录公开仓库")
	}
	canonicalOwner, canonicalName, err := ParseRepository(payload.HTMLURL)
	if err != nil || payload.Owner.Login != canonicalOwner || payload.Name != canonicalName {
		return repo, apperror.Unavailable("GitHub 仓库身份数据不一致")
	}
	if id, err := strconv.ParseUint(payload.ID.String(), 10, 64); err != nil || id == 0 {
		return repo, fmt.Errorf("invalid GitHub repository ID")
	}
	license := ""
	if payload.License != nil && payload.License.SPDX != "NOASSERTION" {
		license = payload.License.SPDX
	}
	return Repository{ID: payload.ID.String(), Owner: canonicalOwner, Name: canonicalName, URL: payload.HTMLURL, Description: payload.Description, Website: payload.Homepage, License: license, Stars: payload.Stars, Archived: payload.Archived, Topics: payload.Topics}, nil
}
