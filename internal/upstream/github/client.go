package github

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"golang.org/x/time/rate"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Repository struct {
	ID          string `json:"external_id"`
	Owner       string `json:"owner"`
	Name        string `json:"repository"`
	URL         string `json:"repository_url"`
	Description string `json:"description"`
	Website     string `json:"website_url"`
	License     string `json:"license"`
	Stars       int64  `json:"stars"`
	Archived    bool   `json:"archived"`
}
type Client struct {
	HTTP           *http.Client
	BaseURL, Token string
	limiter        *rate.Limiter
	mu             sync.Mutex
	blockedUntil   time.Time
}

func New(token string) *Client {
	return &Client{HTTP: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, BaseURL: "https://api.github.com", Token: token, limiter: rate.NewLimiter(1, 1)}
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
	c.mu.Lock()
	until := c.blockedUntil
	c.mu.Unlock()
	if time.Now().Before(until) {
		return repo, apperror.Unavailable("GitHub 配额暂不可用，请稍后重试")
	}
	if err = c.limiter.Wait(ctx); err != nil {
		return repo, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(name), nil)
	if err != nil {
		return repo, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	request.Header.Set("User-Agent", "OpenSourceHub/1.0")
	if c.Token != "" {
		request.Header.Set("Authorization", "Bearer "+c.Token)
	}
	var response *http.Response
	for hops := 0; ; hops++ {
		response, err = c.HTTP.Do(request)
		if err != nil {
			return repo, apperror.Unavailable("GitHub 暂时无法连接")
		}
		if response.StatusCode != 301 && response.StatusCode != 302 && response.StatusCode != 307 && response.StatusCode != 308 {
			break
		}
		response.Body.Close()
		location, redirectErr := response.Location()
		origin, _ := url.Parse(c.BaseURL)
		if redirectErr != nil || hops >= 3 || location.Scheme != origin.Scheme || location.Host != origin.Host || location.User != nil || location.RawQuery != "" || location.Fragment != "" || !regexp.MustCompile(`^/(repositories/[0-9]+|repos/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)$`).MatchString(location.Path) {
			return repo, apperror.Unavailable("GitHub 返回了不受信任的跳转")
		}
		if err = c.limiter.Wait(ctx); err != nil {
			return repo, err
		}
		request = request.Clone(ctx)
		request.URL = location
	}
	defer response.Body.Close()
	if response.StatusCode == 429 || response.StatusCode == 403 || response.Header.Get("X-RateLimit-Remaining") == "0" {
		delay := time.Minute
		if seconds, _ := strconv.Atoi(response.Header.Get("Retry-After")); seconds > 0 {
			delay = time.Duration(seconds) * time.Second
		}
		if reset, _ := strconv.ParseInt(response.Header.Get("X-RateLimit-Reset"), 10, 64); reset > time.Now().Unix() {
			delay = max(delay, time.Until(time.Unix(reset, 0)))
		}
		c.mu.Lock()
		c.blockedUntil = time.Now().Add(delay)
		c.mu.Unlock()
	}
	if response.StatusCode == 404 {
		return repo, apperror.Invalid("仓库不存在或不是公开仓库")
	}
	if response.StatusCode != 200 {
		return repo, apperror.Unavailable("GitHub 请求失败，请稍后重试")
	}
	b, err := io.ReadAll(io.LimitReader(response.Body, 1<<20+1))
	if err != nil {
		return repo, err
	}
	if len(b) > 1<<20 {
		return repo, apperror.Unavailable("GitHub 响应过大")
	}
	var payload struct {
		ID          json.Number `json:"id"`
		Name        string      `json:"name"`
		HTMLURL     string      `json:"html_url"`
		Description string      `json:"description"`
		Homepage    string      `json:"homepage"`
		Stars       int64       `json:"stargazers_count"`
		Archived    bool        `json:"archived"`
		Private     bool        `json:"private"`
		Owner       struct {
			Login string `json:"login"`
		} `json:"owner"`
		License *struct {
			SPDX string `json:"spdx_id"`
		} `json:"license"`
	}
	if err = json.Unmarshal(b, &payload); err != nil {
		return repo, apperror.Unavailable("GitHub 返回了无效数据")
	}
	if payload.Private {
		return repo, apperror.Invalid("只能收录公开仓库")
	}
	canonicalOwner, canonicalName, err := ParseRepository(payload.HTMLURL)
	if err != nil || payload.Owner.Login != canonicalOwner || payload.Name != canonicalName {
		return repo, apperror.Unavailable("GitHub 仓库身份数据不一致")
	}
	if _, err = strconv.ParseUint(payload.ID.String(), 10, 64); err != nil {
		return repo, fmt.Errorf("invalid GitHub repository ID")
	}
	license := ""
	if payload.License != nil && payload.License.SPDX != "NOASSERTION" {
		license = payload.License.SPDX
	}
	return Repository{ID: payload.ID.String(), Owner: canonicalOwner, Name: canonicalName, URL: payload.HTMLURL, Description: payload.Description, Website: payload.Homepage, License: license, Stars: payload.Stars, Archived: payload.Archived}, nil
}
