// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"ohauthcat.com/terraform-provider-ohauthcat/internal/client"
)

const verifySecret = "sk_live_verify_must_never_appear"

func verifyAgainst(t *testing.T, handler http.HandlerFunc) (string, string, bool) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return verifyAt(t, srv.URL)
}

func verifyAt(t *testing.T, baseURL string) (string, string, bool) {
	t.Helper()
	c, err := client.New(client.Config{BaseURL: baseURL, APIKey: verifySecret, UserAgent: "test"})
	if err != nil {
		t.Fatal(err)
	}
	diags := verifyAPIKey(context.Background(), c)
	if !diags.HasError() {
		return "", "", false
	}
	e := diags.Errors()[0]
	if strings.Contains(e.Detail(), verifySecret) || strings.Contains(e.Summary(), verifySecret) {
		t.Fatal("diagnostic contains the API key")
	}
	return e.Summary(), e.Detail(), true
}

func TestVerifyAPIKey(t *testing.T) {
	t.Run("valid key passes", func(t *testing.T) {
		var path string
		_, _, failed := verifyAgainst(t, func(w http.ResponseWriter, r *http.Request) {
			path = r.Method + " " + r.URL.Path
			writeJSON(w, http.StatusOK, object{"object": "environment", "id": "env_1"})
		})
		if failed || path != "GET /v1/environment" {
			t.Fatalf("failed %v, path %q", failed, path)
		}
	})
	t.Run("revoked key is rejected with code and request id", func(t *testing.T) {
		summary, detail, failed := verifyAgainst(t, func(w http.ResponseWriter, _ *http.Request) {
			writeErr(w, http.StatusUnauthorized, "api_key_invalid", "The API key is invalid.")
		})
		if !failed || summary != "Invalid OhAuthCat API key" ||
			!strings.Contains(detail, "The API key was rejected (api_key_invalid). Check OHAUTHCAT_API_KEY") ||
			!strings.Contains(detail, "Request ID: req_01J9Z3K5V7W8X9Y0Z1A2B3C4D5") {
			t.Fatalf("%v %q %q", failed, summary, detail)
		}
	})
	t.Run("401 without an envelope still names the status", func(t *testing.T) {
		_, detail, failed := verifyAgainst(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		})
		if !failed || !strings.Contains(detail, "rejected (HTTP 401)") {
			t.Fatalf("%v %q", failed, detail)
		}
	})
	t.Run("ip allowlist refusal is rejected", func(t *testing.T) {
		_, detail, failed := verifyAgainst(t, func(w http.ResponseWriter, _ *http.Request) {
			writeErr(w, http.StatusForbidden, "ip_not_allowed", "not allowed")
		})
		if !failed || !strings.Contains(detail, "ip_not_allowed") || !strings.Contains(detail, "Request ID:") {
			t.Fatalf("%v %q", failed, detail)
		}
	})
	t.Run("missing scope is accepted", func(t *testing.T) {
		_, _, failed := verifyAgainst(t, func(w http.ResponseWriter, _ *http.Request) {
			writeErr(w, http.StatusForbidden, "api_key_scope_missing", "needs environment:read")
		})
		if failed {
			t.Fatal("a key without environment:read is still a valid key")
		}
	})
	t.Run("server errors are left to the resources", func(t *testing.T) {
		_, _, failed := verifyAgainst(t, func(w http.ResponseWriter, _ *http.Request) {
			writeErr(w, http.StatusServiceUnavailable, "service_unavailable", "down")
		})
		if failed {
			t.Fatal("503 should not be reported as a bad key")
		}
	})
	t.Run("network error is clear", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		url := srv.URL
		srv.Close()
		summary, detail, failed := verifyAt(t, url)
		if !failed || summary != "Could not reach the OhAuthCat API" || !strings.Contains(detail, "OHAUTHCAT_BASE_URL") {
			t.Fatalf("%v %q %q", failed, summary, detail)
		}
	})
	t.Run("cancelled context", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		t.Cleanup(srv.Close)
		c, err := client.New(client.Config{BaseURL: srv.URL, APIKey: verifySecret, UserAgent: "test"})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		diags := verifyAPIKey(ctx, c)
		if !diags.HasError() || diags.Errors()[0].Summary() != "OhAuthCat API check cancelled" {
			t.Fatalf("%v", diags)
		}
	})
}

func TestPlanFailsWithRevokedKey(t *testing.T) {
	f := newFakeAPI(t)
	t.Setenv(EnvAPIKey, "")
	t.Setenv(EnvBaseURL, "")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{{
			Config: `provider "ohauthcat" {
  api_key  = "` + verifySecret + `"
  base_url = "` + f.srv.URL + `"
}
resource "ohauthcat_organization" "o" {
  name = "QA"
}`,
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`(?s)Invalid OhAuthCat API key.*api_key_invalid.*Request ID`),
		}},
	})
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, call := range f.calls {
		if !strings.HasPrefix(call, "GET ") {
			t.Fatalf("a revoked key must not reach a write: %v", f.calls)
		}
	}
}
