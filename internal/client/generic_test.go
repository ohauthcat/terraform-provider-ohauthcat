// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestExpand(t *testing.T) {
	got, err := Expand(PathConnectionShare, "conn_1", "a/b")
	if err != nil || got != "/v1/connections/conn_1/shares/a%2Fb" {
		t.Fatalf("got %q %v", got, err)
	}
	if got, err := Expand(PathRoles); err != nil || got != PathRoles {
		t.Fatalf("no parameters: %q %v", got, err)
	}
	for _, tc := range []struct {
		tmpl   string
		values []string
	}{
		{PathRole, nil},
		{PathRoles, []string{"x"}},
		{PathRole, []string{""}},
		{PathConnectionShare, []string{"c"}},
	} {
		if _, err := Expand(tc.tmpl, tc.values...); err == nil {
			t.Errorf("Expand(%s, %v) should fail", tc.tmpl, tc.values)
		}
	}
}

func TestCallDecodesObjectAndEmptyBody(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if r.Method == http.MethodPost && !strings.Contains(string(body), `"slug":"admin"`) {
			t.Errorf("body %s", body)
		}
		_, _ = io.WriteString(w, `{"id":"role_1","priority":3}`)
	})
	o, err := c.Call(context.Background(), http.MethodPost, PathRoles, nil, Object{"slug": "admin"})
	if err != nil || o["id"] != "role_1" || o["priority"] != float64(3) {
		t.Fatalf("got %v %v", o, err)
	}
	o, err = c.Call(context.Background(), http.MethodDelete, "/v1/authorization/roles/role_1", nil, nil)
	if err != nil || len(o) != 0 {
		t.Fatalf("delete: %v %v", o, err)
	}
}

func TestCallReturnsAPIError(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	if _, err := c.Call(context.Background(), http.MethodGet, "/v1/authorization/roles/x", nil, nil); !IsNotFound(err) {
		t.Fatalf("got %v", err)
	}
}

func TestFindObject(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("after") == "" {
			_, _ = io.WriteString(w, `{"data":[{"name":"a"},{"name":7}],"has_more":true,"next_cursor":"n"}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":[{"name":"b","description":"d"}],"has_more":false,"next_cursor":null}`)
	})
	o, err := c.FindObject(context.Background(), PathOAuthScopes, "name", "b")
	if err != nil || o["description"] != "d" {
		t.Fatalf("got %v %v", o, err)
	}
	if _, err := c.FindObject(context.Background(), PathOAuthScopes, "name", "zz"); !IsNotFound(err) {
		t.Fatalf("missing: %v", err)
	}
}
