// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

// Package client is a typed client for the OhAuthCat management API
// (/v1/*), written against the pinned spec in spec/openapi-v1.yaml.
package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultBaseURL is the production management API.
const DefaultBaseURL = "https://api.ohauthcat.com"

// maxResponseBytes bounds every response body the client reads.
const maxResponseBytes = 8 << 20

// listPageSize is the page size used when the client walks a list.
const listPageSize = 100

// Client calls the management API with one secret API key.
type Client struct {
	baseURL   *url.URL
	apiKey    string
	userAgent string
	http      *http.Client
	sleep     func(context.Context, time.Duration) error // tests only
}

// Config holds what New needs. HTTPClient may be nil.
type Config struct {
	BaseURL    string
	APIKey     string
	UserAgent  string
	HTTPClient *http.Client
}

// New validates the configuration and returns a client. The base URL must
// use https; plain http is accepted only for loopback hosts (local testing).
func New(cfg Config) (*Client, error) {
	key := strings.TrimSpace(cfg.APIKey)
	if key == "" {
		return nil, errors.New("api key is empty")
	}
	raw := strings.TrimSpace(cfg.BaseURL)
	if raw == "" {
		raw = DefaultBaseURL
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("base url is not a valid URL: %w", err)
	}
	if u.Host == "" {
		return nil, errors.New("base url has no host")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("base url must not contain user information, a query or a fragment")
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !isLoopback(u.Hostname()) {
			return nil, errors.New("base url must use https (http is allowed only for loopback hosts)")
		}
	default:
		return nil, fmt.Errorf("base url scheme %q is not supported", u.Scheme)
	}
	u.Path = strings.TrimRight(u.Path, "/")
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 60 * time.Second}
	}
	ua := cfg.UserAgent
	if ua == "" {
		ua = "terraform-provider-ohauthcat"
	}
	return &Client{baseURL: u, apiKey: key, userAgent: ua, http: hc}, nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// APIError is a non-2xx answer from the API, decoded from its error envelope.
// It never carries the API key or the request body.
type APIError struct {
	StatusCode int
	Type       string
	Code       string
	Message    string
	Param      string
	RequestID  string
}

func (e *APIError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "ohauthcat api: HTTP %d", e.StatusCode)
	if e.Code != "" {
		fmt.Fprintf(&b, " %s", e.Code)
	}
	if e.Message != "" {
		fmt.Fprintf(&b, ": %s", e.Message)
	}
	if e.Param != "" {
		fmt.Fprintf(&b, " (param %s)", e.Param)
	}
	if e.RequestID != "" {
		fmt.Fprintf(&b, " [request %s]", e.RequestID)
	}
	return b.String()
}

// IsNotFound reports whether err is an API 404.
func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}

type errorEnvelope struct {
	Error struct {
		Type      string  `json:"type"`
		Code      string  `json:"code"`
		Message   string  `json:"message"`
		Param     *string `json:"param"`
		RequestID string  `json:"request_id"`
	} `json:"error"`
}

func decodeError(status int, body []byte) error {
	apiErr := &APIError{StatusCode: status}
	var env errorEnvelope
	if json.Unmarshal(body, &env) == nil {
		apiErr.Type = env.Error.Type
		apiErr.Code = env.Error.Code
		apiErr.Message = env.Error.Message
		apiErr.RequestID = env.Error.RequestID
		if env.Error.Param != nil {
			apiErr.Param = *env.Error.Param
		}
	}
	if apiErr.Message == "" {
		apiErr.Message = http.StatusText(status)
	}
	return apiErr
}

func newIdempotencyKey() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "tf_" + hex.EncodeToString(b[:]), nil
}

// do sends one request, again after a transient failure when that is safe.
// in is JSON-encoded when non-nil; out is decoded from a 2xx body when non-nil.
func (c *Client) do(ctx context.Context, method, path string, query url.Values, in, out any) error {
	u := *c.baseURL
	u.Path = c.baseURL.Path + path
	if len(query) > 0 {
		u.RawQuery = query.Encode()
	}
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
	}
	key := ""
	if method == http.MethodPost {
		var err error
		if key, err = newIdempotencyKey(); err != nil {
			return fmt.Errorf("idempotency key: %w", err)
		}
	}
	for attempt := 1; ; attempt++ {
		status, retryAfter, data, err := c.attempt(ctx, method, u.String(), body, key)
		if err == nil && status >= 200 && status <= 299 {
			if out == nil || status == http.StatusNoContent || len(bytes.TrimSpace(data)) == 0 {
				return nil
			}
			if err = json.Unmarshal(data, out); err != nil {
				return fmt.Errorf("decode %s %s response: %w", method, path, err)
			}
			return nil
		}
		failure := decodeError(status, data)
		if err != nil {
			failure = fmt.Errorf("%s %s: %w", method, path, err)
		}
		if !repeatable(method, path, status, err) {
			// A repeated delete finds nothing when an earlier attempt worked.
			if attempt > 1 && method == http.MethodDelete && status == http.StatusNotFound {
				return nil
			}
			return failure
		}
		wait, again := retryWait(retryAfter, attempt)
		if !again || c.pause(ctx, wait) != nil {
			return failure
		}
	}
}

// attempt sends one request. An error means there was no complete answer.
func (c *Client) attempt(ctx context.Context, method, target string, body []byte, key string) (status int, retryAfter string, data []byte, err error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return 0, "", nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, "", nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if data, err = io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes)); err != nil {
		return 0, "", nil, fmt.Errorf("read response: %w", err)
	}
	return resp.StatusCode, resp.Header.Get("Retry-After"), data, nil
}

func seg(id string) string { return url.PathEscape(id) }

// Nullable is a PATCH field that is either absent (zero value), an explicit
// null, or a value. Use it with the `omitzero` JSON option.
type Nullable[T any] struct {
	set   bool
	value *T
}

// Value returns a Nullable holding v.
func Value[T any](v T) Nullable[T] { return Nullable[T]{set: true, value: &v} }

// Null returns a Nullable that encodes as JSON null.
func Null[T any]() Nullable[T] { return Nullable[T]{set: true} }

// IsZero reports whether the field is absent.
func (n Nullable[T]) IsZero() bool { return !n.set }

// MarshalJSON encodes null or the value.
func (n Nullable[T]) MarshalJSON() ([]byte, error) {
	if n.value == nil {
		return []byte("null"), nil
	}
	return json.Marshal(*n.value)
}

// Deleted is the API's delete acknowledgement.
type Deleted struct {
	ID      string `json:"id"`
	Deleted bool   `json:"deleted"`
}

type cursorPage[T any] struct {
	Data       []T     `json:"data"`
	HasMore    bool    `json:"has_more"`
	NextCursor *string `json:"next_cursor"`
}

// findInList walks a cursor-paginated list until match returns true.
func findInList[T any](ctx context.Context, c *Client, path string, base url.Values, match func(T) bool) (*T, error) {
	q := url.Values{}
	for k, v := range base {
		q[k] = v
	}
	q.Set("limit", fmt.Sprint(listPageSize))
	for range 1000 {
		var page cursorPage[T]
		if err := c.do(ctx, http.MethodGet, path, q, nil, &page); err != nil {
			return nil, err
		}
		for i := range page.Data {
			if match(page.Data[i]) {
				return &page.Data[i], nil
			}
		}
		if !page.HasMore || page.NextCursor == nil || *page.NextCursor == "" {
			break
		}
		q.Set("after", *page.NextCursor)
	}
	return nil, &APIError{StatusCode: http.StatusNotFound, Code: "resource_not_found", Message: "not found in list " + path}
}
