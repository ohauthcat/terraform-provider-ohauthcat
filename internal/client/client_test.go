// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := New(Config{BaseURL: srv.URL, APIKey: "sk_test_secret"})
	if err != nil {
		t.Fatal(err)
	}
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return c
}

func TestNewValidatesConfig(t *testing.T) {
	cases := []struct {
		name, base, key, wantErr string
	}{
		{"default base", "", "sk_test_x", ""},
		{"https", "https://api.example.com/", "sk_test_x", ""},
		{"loopback http", "http://127.0.0.1:8080", "sk_test_x", ""},
		{"localhost http", "http://localhost:8080", "sk_test_x", ""},
		{"empty key", "", "  ", "api key is empty"},
		{"remote http", "http://api.example.com", "k", "must use https"},
		{"bad scheme", "ftp://api.example.com", "k", "not supported"},
		{"no host", "https://", "k", "no host"},
		{"userinfo", "https://u:p@api.example.com", "k", "user information"},
		{"query", "https://api.example.com?x=1", "k", "user information"},
		{"unparsable", "https://%zz", "k", "not a valid URL"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := New(Config{BaseURL: tc.base, APIKey: tc.key})
			if tc.wantErr == "" {
				if err != nil || c == nil {
					t.Fatalf("unexpected error %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("got %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestRequestHeaders(t *testing.T) {
	var got http.Header
	var method string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		got, method = r.Header.Clone(), r.Method
		_, _ = io.WriteString(w, `{"id":"org_1","name":"Acme","status":"active","created_at":"t"}`)
	})
	if _, err := c.CreateOrganization(context.Background(), OrganizationCreate{Name: "Acme"}); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || got.Get("Authorization") != "Bearer sk_test_secret" {
		t.Fatalf("method %s auth %q", method, got.Get("Authorization"))
	}
	if !strings.HasPrefix(got.Get("Idempotency-Key"), "tf_") || got.Get("Content-Type") != "application/json" {
		t.Fatalf("headers %v", got)
	}
	if _, err := c.GetOrganization(context.Background(), "org_1"); err != nil {
		t.Fatal(err)
	}
	if got.Get("Idempotency-Key") != "" {
		t.Fatal("GET must not send an idempotency key")
	}
}

func TestAPIErrorDecodingNeverLeaksKey(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"error":{"type":"conflict","code":"domain_taken","message":"Domain is taken","param":"domain","doc_url":"x","request_id":"req_1"}}`)
	})
	_, err := c.CreateDomain(context.Background(), "org_1", DomainCreate{Domain: "a.com"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("got %T", err)
	}
	if apiErr.Code != "domain_taken" || apiErr.Param != "domain" || apiErr.RequestID != "req_1" || apiErr.StatusCode != 409 {
		t.Fatalf("decoded %+v", apiErr)
	}
	if strings.Contains(err.Error(), "sk_test_secret") || !strings.Contains(err.Error(), "domain_taken") {
		t.Fatalf("message %q", err)
	}
	if IsNotFound(err) {
		t.Fatal("409 is not a 404")
	}
}

func TestAPIErrorWithoutEnvelope(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, "nope")
	})
	_, err := c.GetConnection(context.Background(), "conn_1")
	if !IsNotFound(err) || !strings.Contains(err.Error(), "Not Found") {
		t.Fatalf("got %v", err)
	}
	if IsNotFound(errors.New("x")) || IsNotFound(nil) {
		t.Fatal("plain errors are not 404s")
	}
}

func TestMalformedResponse(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "{") })
	if _, err := c.GetEnvironment(context.Background()); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatalf("got %v", err)
	}
}

func TestTransportError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	c, err := New(Config{BaseURL: srv.URL, APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetBranding(context.Background()); err == nil {
		t.Fatal("expected a transport error")
	}
}

func TestDeleteConnectionSendsConfirm(t *testing.T) {
	var q string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		q = r.URL.RawQuery
		_, _ = io.WriteString(w, `{"id":"conn_1","deleted":true}`)
	})
	if err := c.DeleteConnection(context.Background(), "conn_1"); err != nil {
		t.Fatal(err)
	}
	if q != "confirm=conn_1" {
		t.Fatalf("query %q", q)
	}
}

func TestFindInListPaginates(t *testing.T) {
	calls := 0
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Query().Get("limit") != "100" {
			t.Errorf("limit %q", r.URL.Query().Get("limit"))
		}
		if r.URL.Query().Get("after") == "" {
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"dom_a"}],"has_more":true,"next_cursor":"c1"}`)
			return
		}
		_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"dom_b","domain":"b.com"}],"has_more":false,"next_cursor":null}`)
	})
	d, err := c.GetDomain(context.Background(), "org_1", "dom_b")
	if err != nil || d.Domain != "b.com" || calls != 2 {
		t.Fatalf("d=%+v err=%v calls=%d", d, err, calls)
	}
	if _, err := c.GetDomain(context.Background(), "org_1", "dom_missing"); !IsNotFound(err) {
		t.Fatalf("got %v", err)
	}
}

func TestFindOrganizationByExternalID(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("external_id") != "acme" {
			t.Errorf("query %v", r.URL.Query())
		}
		_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"org_1","external_id":"acme"}],"has_more":false,"next_cursor":null}`)
	})
	o, err := c.FindOrganizationByExternalID(context.Background(), "acme")
	if err != nil || o.ID != "org_1" {
		t.Fatalf("o=%+v err=%v", o, err)
	}
}

func TestNullableEncoding(t *testing.T) {
	b, err := json.Marshal(BrandingUpdate{AppName: Value("Acme"), Font: Null[string](), Radius: Value[int64](4)})
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"app_name":"Acme","font":null,"radius":4}` {
		t.Fatalf("got %s", b)
	}
	b, _ = json.Marshal(OrganizationUpdate{ExternalID: Null[string]()})
	if string(b) != `{"external_id":null}` {
		t.Fatalf("got %s", b)
	}
	b, _ = json.Marshal(OrganizationUpdate{})
	if string(b) != `{}` {
		t.Fatalf("got %s", b)
	}
}

// TestRoutesExistInPinnedSpec proves every route the client calls is in the
// pinned spec with the method the client uses.
func TestRoutesExistInPinnedSpec(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "spec", "openapi-v1.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		PathOrganizations:         {"post", "get"},
		PathOrganization:          {"get", "patch", "delete"},
		PathDomains:               {"post", "get"},
		PathDomain:                {"patch", "delete"},
		PathConnections:           {"post"},
		PathConnection:            {"get", "patch", "delete"},
		PathDirectories:           {"post"},
		PathDirectory:             {"get", "patch", "delete"},
		PathWebhooks:              {"post"},
		PathWebhook:               {"get", "patch", "delete"},
		PathPolicies:              {"post"},
		PathPolicy:                {"get", "patch", "delete"},
		PathRoleRules:             {"post"},
		PathRoleRule:              {"get", "patch", "delete"},
		PathPortalProfiles:        {"post"},
		PathPortalProfile:         {"get", "put", "delete"},
		PathBranding:              {"get", "patch"},
		PathEnvironmentSigninHost: {"get", "put"},
		PathLogStreams:            {"post", "get"},
		PathLogStream:             {"delete"},
		PathCustomDomains:         {"post"},
		PathCustomDomain:          {"get", "delete"},
		PathEnvironment:           {"get", "patch"},

		PathOrganizationProfile:   {"get", "patch"},
		PathOrgUserMgmtSettings:   {"get", "put", "delete"},
		PathConnectionShares:      {"get", "post"},
		PathConnectionShare:       {"delete"},
		PathDirectorySource:       {"get", "put"},
		PathDirectorySourceSSHKey: {"get", "post"},
		PathPermissions:           {"post", "get"},
		PathPermission:            {"get", "patch", "delete"},
		PathRoles:                 {"post", "get"},
		PathRole:                  {"get", "patch", "delete"},
		PathM2MClients:            {"post"},
		PathM2MClient:             {"get", "patch", "delete"},
		PathOAuthScopes:           {"get"},
		PathOAuthScope:            {"put", "delete"},
		PathOAuthResources:        {"post"},
		PathOAuthResource:         {"get", "put", "delete"},
		PathOAuthClients:          {"post"},
		PathOAuthClient:           {"get", "put", "delete"},
		PathSignInHooks:           {"post"},
		PathSignInHook:            {"get", "patch", "delete"},
		PathSignInRiskPolicy:      {"get", "put", "delete"},
		PathBotProtection:         {"get", "put"},
		PathUserMgmtSettings:      {"get", "put"},
		PathFeatureFlags:          {"post"},
		PathFeatureFlag:           {"get", "patch", "delete"},
		PathAuditLogSchemas:       {"post"},
		PathAuditLogSchema:        {"get"},
		PathTrustedIssuers:        {"post", "get"},
		PathTrustedIssuer:         {"delete"},
		PathEncryptionKeys:        {"post"},
		PathEncryptionKey:         {"get"},
		PathOrgAPIKeys:            {"post", "get"},
		PathOrgAPIKey:             {"get"},
		PathOrgAPIKeyRevoke:       {"post"},
		PathOrgAllowedIntents:     {"get", "put"},
		PathSSFStreams:            {"post", "get"},
		PathSSFStream:             {"get", "patch", "delete"},
	}
	for path, methods := range want {
		ops, ok := doc.Paths[path]
		if !ok {
			t.Errorf("route %s is not in the pinned spec", path)
			continue
		}
		for _, m := range methods {
			if _, ok := ops[m]; !ok {
				t.Errorf("%s %s is not in the pinned spec", strings.ToUpper(m), path)
			}
		}
	}
	// Every Path constant in resources.go is covered above.
	src, err := os.ReadFile("resources.go")
	if err != nil {
		t.Fatal(err)
	}
	consts := regexp.MustCompile(`(?m)^\s+Path\w+\s+= "([^"]+)"`).FindAllStringSubmatch(string(src), -1)
	if len(consts) != len(want) {
		t.Fatalf("resources.go declares %d paths, test covers %d", len(consts), len(want))
	}
	for _, m := range consts {
		if _, ok := want[m[1]]; !ok {
			t.Errorf("path %s is not checked", m[1])
		}
	}
}
