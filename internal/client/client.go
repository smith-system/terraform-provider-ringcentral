// Package client is a small RingCentral REST client with JWT auth, paging and rate-limit handling.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	DefaultServerURL = "https://platform.ringcentral.com"

	GroupLight  = "light"
	GroupMedium = "medium"
	GroupHeavy  = "heavy"
	GroupAuth   = "auth"

	// Account is the v1 path of the account the credentials belong to.
	Account = "/restapi/v1.0/account/~"
	// AccountV2 is the v2 path of the same account.
	AccountV2 = "/restapi/v2/accounts/~"

	jwtGrant       = "urn:ietf:params:oauth:grant-type:jwt-bearer"
	tokenPath      = "/restapi/oauth/token"
	defaultPenalty = 60 * time.Second
	maxAttempts    = 6
)

// Config holds the settings needed to build a Client.
type Config struct {
	ServerURL    string
	ClientID     string
	ClientSecret string
	JWT          string
	UserAgent    string
	HTTPClient   *http.Client
}

type window struct {
	remaining int
	reset     time.Time
}

// Client talks to one RingCentral account and is safe for concurrent use.
type Client struct {
	base      *url.URL
	cfg       Config
	http      *http.Client
	authMu    sync.Mutex
	token     string
	expires   time.Time
	limMu     sync.Mutex
	limits    map[string]window
	sleep     func(context.Context, time.Duration) error
	now       func() time.Time
	userAgent string
	numbers   phoneNumberCache
}

// New validates the configuration and returns a Client; no request is made until first use.
func New(cfg Config) (*Client, error) {
	if cfg.ClientID == "" || cfg.ClientSecret == "" || cfg.JWT == "" {
		return nil, errors.New("client_id, client_secret and jwt are all required")
	}
	if cfg.ServerURL == "" {
		cfg.ServerURL = DefaultServerURL
	}
	base, err := url.Parse(strings.TrimRight(cfg.ServerURL, "/"))
	if err != nil || base.Scheme == "" || base.Host == "" {
		return nil, fmt.Errorf("server_url %q is not a valid absolute URL", cfg.ServerURL)
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 120 * time.Second}
	}
	ua := cfg.UserAgent
	if ua == "" {
		ua = "terraform-provider-ringcentral"
	}
	return &Client{
		base:      base,
		cfg:       cfg,
		http:      hc,
		limits:    map[string]window{},
		sleep:     sleepContext,
		now:       time.Now,
		userAgent: ua,
	}, nil
}

func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// APIError is a non-2xx answer from RingCentral.
type APIError struct {
	StatusCode int
	ErrorCode  string
	Message    string
	Method     string
	Path       string
}

func (e *APIError) Error() string {
	msg := strings.TrimSpace(e.ErrorCode + " " + e.Message)
	if msg == "" {
		msg = http.StatusText(e.StatusCode)
	}
	return fmt.Sprintf("%s %s: HTTP %d: %s", e.Method, e.Path, e.StatusCode, msg)
}

// IsNotFound reports whether err is a RingCentral 404.
func IsNotFound(err error) bool { return hasStatus(err, http.StatusNotFound) }

// IsForbidden reports whether err is a RingCentral 403.
func IsForbidden(err error) bool { return hasStatus(err, http.StatusForbidden) }

func hasStatus(err error, status int) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == status
}

func parseError(method, path string, status int, body []byte) *APIError {
	e := &APIError{StatusCode: status, Method: method, Path: path}
	var data struct {
		ErrorCode        string `json:"errorCode"`
		Message          string `json:"message"`
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
		Errors           []struct {
			ErrorCode string `json:"errorCode"`
			Message   string `json:"message"`
		} `json:"errors"`
	}
	if json.Unmarshal(body, &data) != nil {
		e.Message = strings.TrimSpace(string(bytes.ToValidUTF8(truncate(body, 300), nil)))
		return e
	}
	switch {
	case len(data.Errors) > 0:
		e.ErrorCode, e.Message = data.Errors[0].ErrorCode, data.Errors[0].Message
	case data.ErrorCode != "" || data.Message != "":
		e.ErrorCode, e.Message = data.ErrorCode, data.Message
	default:
		e.ErrorCode, e.Message = data.Error, data.ErrorDescription
	}
	return e
}

func truncate(b []byte, n int) []byte {
	if len(b) > n {
		return b[:n]
	}
	return b
}

func (c *Client) accessToken(ctx context.Context) (string, error) {
	c.authMu.Lock()
	defer c.authMu.Unlock()
	if c.token != "" && c.now().Before(c.expires) {
		return c.token, nil
	}
	form := url.Values{"grant_type": {jwtGrant}, "assertion": {c.cfg.JWT}}
	for attempt := 1; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base.String()+tokenPath, strings.NewReader(form.Encode()))
		if err != nil {
			return "", err
		}
		req.SetBasicAuth(c.cfg.ClientID, c.cfg.ClientSecret)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", c.userAgent)
		resp, err := c.http.Do(req)
		if err != nil {
			return "", fmt.Errorf("requesting an access token from %s: %w", c.base.Host, err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusTooManyRequests && attempt < maxAttempts {
			if err := c.sleep(ctx, retryAfter(resp.Header)); err != nil {
				return "", err
			}
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return "", parseError(http.MethodPost, tokenPath, resp.StatusCode, body)
		}
		var tok struct {
			AccessToken string `json:"access_token"`
			ExpiresIn   int    `json:"expires_in"`
		}
		if err := json.Unmarshal(body, &tok); err != nil || tok.AccessToken == "" {
			return "", errors.New("the token endpoint answered without an access token")
		}
		if tok.ExpiresIn <= 0 {
			tok.ExpiresIn = 3600
		}
		c.token = tok.AccessToken
		c.expires = c.now().Add(time.Duration(tok.ExpiresIn)*time.Second - 2*time.Minute)
		return c.token, nil
	}
}

func (c *Client) dropToken(token string) {
	c.authMu.Lock()
	defer c.authMu.Unlock()
	if c.token == token {
		c.token = ""
	}
}

func retryAfter(h http.Header) time.Duration {
	for _, name := range []string{"Retry-After", "X-Rate-Limit-Window"} {
		if n, err := strconv.Atoi(h.Get(name)); err == nil && n > 0 {
			return time.Duration(n) * time.Second
		}
	}
	return defaultPenalty
}

func (c *Client) acquire(ctx context.Context, group string) error {
	for {
		c.limMu.Lock()
		w, ok := c.limits[group]
		now := c.now()
		if ok && !now.Before(w.reset) {
			delete(c.limits, group)
			ok = false
		}
		if ok && w.remaining <= 0 {
			wait := w.reset.Sub(now) + time.Second
			c.limMu.Unlock()
			if err := c.sleep(ctx, wait); err != nil {
				return err
			}
			continue
		}
		if ok {
			w.remaining--
			c.limits[group] = w
		}
		c.limMu.Unlock()
		return nil
	}
}

func (c *Client) noteLimits(h http.Header, group string) {
	remaining, err1 := strconv.Atoi(h.Get("X-Rate-Limit-Remaining"))
	seconds, err2 := strconv.Atoi(h.Get("X-Rate-Limit-Window"))
	if err1 != nil || err2 != nil {
		return
	}
	if g := strings.ToLower(h.Get("X-Rate-Limit-Group")); g != "" {
		group = g
	}
	c.limMu.Lock()
	defer c.limMu.Unlock()
	c.limits[group] = window{remaining: remaining, reset: c.now().Add(time.Duration(seconds) * time.Second)}
}

func (c *Client) penalize(group string, d time.Duration) {
	c.limMu.Lock()
	defer c.limMu.Unlock()
	c.limits[group] = window{remaining: 0, reset: c.now().Add(d)}
}

// resolve keeps requests on the configured host even when the API hands back absolute page links.
func (c *Client) resolve(path string) (string, error) {
	u, err := url.Parse(path)
	if err != nil {
		return "", fmt.Errorf("invalid request path %q: %w", path, err)
	}
	out := *c.base
	out.Path = strings.TrimRight(c.base.Path, "/") + u.Path
	out.RawQuery = u.RawQuery
	return out.String(), nil
}

func idempotent(method string) bool {
	return method == http.MethodGet || method == http.MethodPut || method == http.MethodDelete
}

// Do sends one API call with a JSON body, retrying on rate limits, expired tokens and transient server errors.
func (c *Client) Do(ctx context.Context, method, path, group string, in, out any) (http.Header, error) {
	var payload []byte
	contentType := ""
	if in != nil {
		var err error
		if payload, err = json.Marshal(in); err != nil {
			return nil, err
		}
		contentType = "application/json"
	}
	return c.DoBody(ctx, method, path, group, contentType, payload, out)
}

// DoBody is Do for a body that is already encoded, such as multipart form data.
func (c *Client) DoBody(ctx context.Context, method, path, group, contentType string, payload []byte, out any) (http.Header, error) {
	target, err := c.resolve(path)
	if err != nil {
		return nil, err
	}
	reauthed := false
	for attempt := 1; ; attempt++ {
		token, err := c.accessToken(ctx)
		if err != nil {
			return nil, err
		}
		if err := c.acquire(ctx, group); err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", c.userAgent)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		resp, err := c.http.Do(req)
		if err != nil {
			if method == http.MethodGet && attempt < maxAttempts && ctx.Err() == nil {
				if err := c.sleep(ctx, backoff(attempt)); err != nil {
					return nil, err
				}
				continue
			}
			return nil, fmt.Errorf("%s %s: %w", method, path, err)
		}
		body, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		c.noteLimits(resp.Header, group)
		switch {
		case resp.StatusCode == http.StatusTooManyRequests && attempt < maxAttempts:
			wait := retryAfter(resp.Header)
			c.penalize(group, wait)
			continue
		case resp.StatusCode == http.StatusUnauthorized && !reauthed:
			reauthed = true
			c.dropToken(token)
			continue
		case resp.StatusCode >= 500 && idempotent(method) && attempt < maxAttempts:
			if err := c.sleep(ctx, backoff(attempt)); err != nil {
				return nil, err
			}
			continue
		case resp.StatusCode < 200 || resp.StatusCode > 299:
			return resp.Header, parseError(method, path, resp.StatusCode, body)
		}
		if readErr != nil {
			return resp.Header, fmt.Errorf("%s %s: reading the response: %w", method, path, readErr)
		}
		if out != nil && len(bytes.TrimSpace(body)) > 0 {
			if err := json.Unmarshal(body, out); err != nil {
				return resp.Header, fmt.Errorf("%s %s: decoding the response: %w", method, path, err)
			}
		}
		return resp.Header, nil
	}
}

func backoff(attempt int) time.Duration {
	return time.Duration(1<<attempt) * time.Second
}

// Get reads one object.
func (c *Client) Get(ctx context.Context, path, group string, out any) error {
	_, err := c.Do(ctx, http.MethodGet, path, group, nil, out)
	return err
}

// Put updates one object and decodes the answer into out when out is not nil.
func (c *Client) Put(ctx context.Context, path, group string, in, out any) error {
	_, err := c.Do(ctx, http.MethodPut, path, group, in, out)
	return err
}

// Patch changes part of one object and decodes the answer into out when out is not nil.
func (c *Client) Patch(ctx context.Context, path, group string, in, out any) error {
	_, err := c.Do(ctx, http.MethodPatch, path, group, in, out)
	return err
}

// Post creates one object and decodes the answer into out when out is not nil.
func (c *Client) Post(ctx context.Context, path, group string, in, out any) error {
	_, err := c.Do(ctx, http.MethodPost, path, group, in, out)
	return err
}

// Delete removes one object.
func (c *Client) Delete(ctx context.Context, path, group string) error {
	_, err := c.Do(ctx, http.MethodDelete, path, group, nil, nil)
	return err
}

type page[T any] struct {
	Records    []T `json:"records"`
	Navigation struct {
		NextPage struct {
			URI string `json:"uri"`
		} `json:"nextPage"`
	} `json:"navigation"`
	Paging struct {
		Page       int `json:"page"`
		TotalPages int `json:"totalPages"`
	} `json:"paging"`
}

// WithQuery returns path with the given query values merged in.
func WithQuery(path string, values url.Values) string {
	u, err := url.Parse(path)
	if err != nil {
		return path
	}
	q := u.Query()
	for k, vs := range values {
		q.Del(k)
		for _, v := range vs {
			q.Add(k, v)
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// List reads every record of a collection, following page links; perPage 0 leaves the page size to the API.
func List[T any](ctx context.Context, c *Client, path, group string, perPage int) ([]T, error) {
	if perPage > 0 {
		path = WithQuery(path, url.Values{"perPage": {strconv.Itoa(perPage)}})
	}
	all := []T{}
	next := path
	for pages := 0; next != "" && pages < 1000; pages++ {
		var p page[T]
		if err := c.Get(ctx, next, group, &p); err != nil {
			return nil, err
		}
		all = append(all, p.Records...)
		switch {
		case p.Navigation.NextPage.URI != "":
			next = p.Navigation.NextPage.URI
		case p.Paging.Page > 0 && p.Paging.Page < p.Paging.TotalPages:
			next = WithQuery(path, url.Values{"page": {strconv.Itoa(p.Paging.Page + 1)}})
		default:
			next = ""
		}
	}
	return all, nil
}
