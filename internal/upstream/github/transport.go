package github

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type priorityKey struct{}

const (
	Manual    = 0
	Recent    = 10
	Automatic = 20
	History   = 30
)

func WithPriority(ctx context.Context, p int) context.Context {
	return context.WithValue(ctx, priorityKey{}, p)
}

type RequestError struct {
	Status  int
	RetryAt time.Time
	Message string
}

func (e *RequestError) Error() string { return e.Message }

type Page struct {
	Body                     []byte
	ETag, LastModified, Next string
	NotModified              bool
	Requests                 int
}
type Metrics struct {
	Requests     uint64    `json:"requests"`
	NotModified  uint64    `json:"not_modified"`
	Errors       uint64    `json:"errors"`
	Limit        int       `json:"limit"`
	Remaining    int       `json:"remaining"`
	Reset        time.Time `json:"reset"`
	BlockedUntil time.Time `json:"blocked_until"`
	Queued       int       `json:"queued"`
}
type waiter struct {
	priority int
	since    time.Time
}

func (c *Client) Metrics() Metrics {
	c.mu.Lock()
	defer c.mu.Unlock()
	m := c.metrics
	m.BlockedUntil = c.blockedUntil
	m.Queued = len(c.waiters)
	return m
}
func (c *Client) notifyLocked() { close(c.changed); c.changed = make(chan struct{}) }
func (c *Client) acquire(ctx context.Context) (func(), error) {
	p, _ := ctx.Value(priorityKey{}).(int)
	w := &waiter{priority: p, since: time.Now()}
	c.mu.Lock()
	c.waiters = append(c.waiters, w)
	c.notifyLocked()
	c.mu.Unlock()
	remove := func() {
		for i, v := range c.waiters {
			if v == w {
				c.waiters = append(c.waiters[:i], c.waiters[i+1:]...)
				break
			}
		}
	}
	for {
		c.mu.Lock()
		if ctx.Err() != nil {
			remove()
			c.notifyLocked()
			c.mu.Unlock()
			return nil, ctx.Err()
		}
		first := w
		score := func(v *waiter) int { return v.priority - int(time.Since(v.since)/(30*time.Second)) }
		for _, v := range c.waiters {
			if score(v) < score(first) || (score(v) == score(first) && v.since.Before(first.since)) {
				first = v
			}
		}
		if !c.active && first == w {
			c.active = true
			remove()
			c.mu.Unlock()
			return func() { c.mu.Lock(); c.active = false; c.notifyLocked(); c.mu.Unlock() }, nil
		}
		changed := c.changed
		c.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
		}
	}
}
func (c *Client) budget(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	p, _ := ctx.Value(priorityKey{}).(int)
	if now.Before(c.blockedUntil) {
		return &RequestError{Status: 429, RetryAt: c.blockedUntil, Message: "GitHub 限额等待中"}
	}
	if c.metrics.Limit > 0 && now.Before(c.metrics.Reset) {
		floor := 0
		if p >= History {
			floor = (c.metrics.Limit + 4) / 5
		} else if p > Manual {
			floor = (c.metrics.Limit + 19) / 20
		}
		if c.metrics.Remaining <= floor {
			return &RequestError{Status: 429, RetryAt: c.metrics.Reset, Message: "GitHub 配额已预留，任务等待重置"}
		}
	}
	return nil
}

var apiPath = regexp.MustCompile(`^/(repositories/[0-9]+|repos/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)(/releases(/latest|/[0-9]+(/assets)?|/assets/[0-9]+)?)?$`)

func (c *Client) endpoint(raw string) (*url.URL, error) {
	base, err := url.Parse(c.BaseURL)
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	u = base.ResolveReference(u)
	if u.Scheme != base.Scheme || u.Host != base.Host || u.User != nil || u.Fragment != "" || !apiPath.MatchString(u.Path) {
		return nil, fmt.Errorf("untrusted GitHub API location")
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, err
	}
	for key, values := range q {
		if (key != "page" && key != "per_page") || len(values) != 1 {
			return nil, fmt.Errorf("invalid GitHub query")
		}
		n, e := strconv.Atoi(values[0])
		if e != nil || n < 1 || n > 100000 || (key == "per_page" && n > 100) {
			return nil, fmt.Errorf("invalid GitHub pagination")
		}
	}
	return u, nil
}
func (c *Client) Fetch(ctx context.Context, path, etag, modified string) (Page, error) {
	var result Page
	location, err := c.endpoint(path)
	if err != nil {
		return result, err
	}
	release, err := c.acquire(ctx)
	if err != nil {
		return result, err
	}
	defer release()
	for hops := 0; ; hops++ {
		if err = c.budget(ctx); err != nil {
			return result, err
		}
		// Keep the existing project limiter: all callers share this single client.
		if err = c.limiter.Wait(ctx); err != nil {
			return result, err
		}
		c.mu.Lock()
		delay := time.Duration(0)
		if priority, _ := ctx.Value(priorityKey{}).(int); priority != Manual && c.metrics.Limit > 0 && time.Now().Before(c.metrics.Reset) && c.metrics.Remaining > 0 {
			spacing := time.Until(c.metrics.Reset) / time.Duration(c.metrics.Remaining)
			if spacing > time.Second {
				delay = max(time.Duration(0), c.lastRequest.Add(spacing).Sub(time.Now()))
			}
		}
		c.mu.Unlock()
		if delay > 0 {
			return result, &RequestError{Status: 429, RetryAt: time.Now().Add(delay), Message: "GitHub 预算节流，任务稍后继续"}
		}

		if err = c.budget(ctx); err != nil {
			return result, err
		}
		req, e := http.NewRequestWithContext(ctx, "GET", location.String(), nil)
		if e != nil {
			return result, e
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
		req.Header.Set("User-Agent", "OpenSourceHub/1.0")
		if c.Token != "" {
			req.Header.Set("Authorization", "Bearer "+c.Token)
		}
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		} else if modified != "" {
			req.Header.Set("If-Modified-Since", modified)
		}
		c.mu.Lock()
		c.metrics.Requests++
		c.lastRequest = time.Now()
		if c.metrics.Remaining > 0 {
			c.metrics.Remaining--
		}
		c.mu.Unlock()
		response, e := c.HTTP.Do(req)
		result.Requests++
		if e != nil {
			c.mu.Lock()
			c.metrics.Errors++
			c.mu.Unlock()
			return result, &RequestError{Message: "GitHub 暂时无法连接"}
		}
		b, e := io.ReadAll(io.LimitReader(response.Body, (8<<20)+1))
		response.Body.Close()
		if e != nil {
			return result, e
		}
		if len(b) > 8<<20 {
			return result, fmt.Errorf("GitHub response exceeds 8 MiB")
		}
		c.observe(response, b)
		if response.StatusCode == 301 || response.StatusCode == 302 || response.StatusCode == 307 || response.StatusCode == 308 {
			if hops >= 3 {
				return result, fmt.Errorf("too many GitHub redirects")
			}
			next, e := response.Location()
			if e != nil {
				return result, e
			}
			location, e = c.endpoint(next.String())
			if e != nil {
				return result, e
			}
			continue
		}
		if response.StatusCode == 304 {
			result.NotModified = true
			return result, nil
		}
		if response.StatusCode != 200 {
			c.mu.Lock()
			until := c.blockedUntil
			c.mu.Unlock()
			return result, &RequestError{Status: response.StatusCode, RetryAt: until, Message: fmt.Sprintf("GitHub HTTP %d", response.StatusCode)}
		}
		result.Body = b
		result.ETag = response.Header.Get("ETag")
		result.LastModified = response.Header.Get("Last-Modified")
		for _, link := range strings.Split(response.Header.Get("Link"), ",") {
			parts := strings.Split(link, ";")
			if len(parts) < 2 || !strings.Contains(strings.Join(parts[1:], ";"), `rel="next"`) {
				continue
			}
			raw := strings.Trim(strings.TrimSpace(parts[0]), "<>")
			next, e := c.endpoint(raw)
			if e != nil || next.Path != location.Path {
				return result, fmt.Errorf("untrusted GitHub pagination link")
			}
			result.Next = next.RequestURI()
		}
		return result, nil
	}
}
func (c *Client) observe(r *http.Response, body []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if r.StatusCode == 304 {
		if c.Token != "" && r.Header.Get("X-RateLimit-Remaining") == "" && c.metrics.Limit > 0 {
			c.metrics.Remaining++
		}
		c.metrics.NotModified++
	}
	if r.StatusCode >= 400 {
		c.metrics.Errors++
	}
	if r.Header.Get("X-RateLimit-Resource") == "core" || r.Header.Get("X-RateLimit-Resource") == "" {
		if n, e := strconv.Atoi(r.Header.Get("X-RateLimit-Limit")); e == nil && n > 0 {
			c.metrics.Limit = n
		}
		if n, e := strconv.Atoi(r.Header.Get("X-RateLimit-Remaining")); e == nil && n >= 0 {
			c.metrics.Remaining = n
		}
		if n, e := strconv.ParseInt(r.Header.Get("X-RateLimit-Reset"), 10, 64); e == nil && n > 0 {
			c.metrics.Reset = time.Unix(n, 0).UTC()
		}
	}
	exhausted := r.Header.Get("X-RateLimit-Remaining") == "0"
	secondary := r.StatusCode == 429 || (r.StatusCode == 403 && (r.Header.Get("Retry-After") != "" || strings.Contains(strings.ToLower(string(body)), "secondary rate limit")))
	if exhausted || secondary {
		until := time.Now().Add(time.Minute)
		if exhausted && c.metrics.Reset.After(until) {
			until = c.metrics.Reset
		}
		if n, e := strconv.Atoi(r.Header.Get("Retry-After")); e == nil && n > 0 {
			until = maxTime(until, time.Now().Add(time.Duration(n)*time.Second))
		} else if t, e := http.ParseTime(r.Header.Get("Retry-After")); e == nil {
			until = maxTime(until, t)
		}
		c.blockedUntil = until
	}
}
func maxTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
