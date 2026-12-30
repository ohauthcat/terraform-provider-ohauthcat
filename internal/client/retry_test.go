// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestRetries(t *testing.T) {
	for _, tc := range []struct {
		name, method, path string
		answers            []int // one per attempt, then 200
		header             string
		calls              int
		status             int // 0: the call succeeds
	}{
		{"rate limit on a read", "GET", "/v1/roles", []int{429, 429}, "1", 3, 0},
		{"rate limit on any create", "POST", "/v1/policies", []int{429}, "", 2, 0},
		{"a wait that is too long", "POST", "/v1/organizations", []int{429}, "432", 1, 429},
		{"outage on a keyed create", "POST", "/v1/organizations/org_1/domains", []int{503, 502}, "", 3, 0},
		{"outage on a create without a key", "POST", "/v1/policies", []int{503}, "", 1, 503},
		{"outage on an update", "PATCH", "/v1/policies/pol_1", []int{503}, "", 2, 0},
		{"deleted by the lost first attempt", "DELETE", "/v1/policies/pol_1", []int{504, 404}, "", 2, 0},
		{"never there", "DELETE", "/v1/policies/pol_1", []int{404}, "", 1, 404},
		{"a refusal", "PATCH", "/v1/policies/pol_1", []int{400}, "", 1, 400},
		{"an outage that lasts", "GET", "/v1/roles", slices.Repeat([]int{503}, 20), "", maxAttempts, 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var keys []string
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				n := len(keys)
				keys = append(keys, r.Header.Get("Idempotency-Key"))
				if n < len(tc.answers) {
					if tc.header != "" {
						w.Header().Set("Retry-After", tc.header)
					}
					w.WriteHeader(tc.answers[n])
				}
			})
			err := c.do(t.Context(), tc.method, tc.path, nil, map[string]string{"a": "b"}, nil)
			var api *APIError
			if tc.status == 0 && err != nil || tc.status != 0 && (!errors.As(err, &api) || api.StatusCode != tc.status) {
				t.Errorf("err = %v, want status %d", err, tc.status)
			}
			if len(keys) != tc.calls || len(slices.Compact(slices.Clone(keys))) != 1 {
				t.Errorf("attempts %q, want %d with one key", keys, tc.calls)
			}
		})
	}
}

func TestRetryStopsWithTheRun(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) })
	c.sleep = nil
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := c.do(ctx, "GET", "/v1/roles", nil, nil, nil); err == nil || time.Since(start) > 3*time.Second {
		t.Fatalf("err = %v after %s", err, time.Since(start))
	}
}

func TestRetryConnectionFailure(t *testing.T) {
	c := newTestClient(t, func(http.ResponseWriter, *http.Request) {})
	c.baseURL.Host = "127.0.0.1:1"
	waits := 0
	c.sleep = func(context.Context, time.Duration) error { waits++; return nil }
	if err := c.do(t.Context(), "POST", "/v1/policies", nil, nil, nil); err == nil || waits != maxAttempts-1 {
		t.Fatalf("err = %v after %d waits", err, waits)
	}
}

// Only routes whose spec takes Idempotency-Key may repeat a create after an
// unknown outcome.
func TestKeyedCreatesMatchTheSpec(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "spec", "openapi-v1.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err = yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	param := regexp.MustCompile(`\{[^}]+\}`)
	matched := 0
	for path, item := range doc.Paths {
		post, ok := item["post"]
		if !ok || !keyedCreates.MatchString(param.ReplaceAllString(path, "x")) {
			continue
		}
		matched++
		text, err := yaml.Marshal(&post)
		if err != nil || !strings.Contains(string(text), "IdempotencyKey") {
			t.Errorf("POST %s takes no Idempotency-Key (%v)", path, err)
		}
	}
	if matched < 12 {
		t.Errorf("only %d of the listed routes are in the spec", matched)
	}
}
