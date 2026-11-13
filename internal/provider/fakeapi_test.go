// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

// testAPIKey is the only key the fake API accepts.
const testAPIKey = "sk_test_unit_key"

type object = map[string]any

// fakeAPI is an in-memory stand-in for the management API, close enough to
// the pinned spec to drive the provider through Terraform.
type fakeAPI struct {
	t              *testing.T
	mu             sync.Mutex
	seq            int
	objs           map[string]map[string]object // collection -> id -> object
	branding       object
	signin         object // active sign-in host
	signinPreviews []string
	bodies         []string // every request body, to prove the key never leaks
	calls          []string // "METHOD path" of every request
	srv            *httptest.Server
}

func newFakeAPI(t *testing.T) *fakeAPI {
	t.Helper()
	f := &fakeAPI{t: t, objs: map[string]map[string]object{}, branding: object{"object": "branding"},
		signin: object{"object": "environment_signin_host", "hostname": nil, "default_hostname": "signin.ohauthcat.test", "rp_id": "signin.ohauthcat.test", "rp_id_scope": "hostname", "passkeys_not_usable": 0}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeAPI) providerFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"ohauthcat": providerserver.NewProtocol6WithError(New("test")()),
	}
}

func (f *fakeAPI) config(body string) string {
	return fmt.Sprintf("provider \"ohauthcat\" {\n  base_url = %q\n  api_key  = %q\n}\n\n%s", f.srv.URL, testAPIKey, body)
}

// only returns the single object in a collection.
func (f *fakeAPI) only(collection string) object {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.objs[collection]) != 1 {
		f.t.Fatalf("collection %s has %d objects, want 1", collection, len(f.objs[collection]))
	}
	for _, o := range f.objs[collection] {
		return o
	}
	return nil
}

// mutate changes an object out of band (drift).
func (f *fakeAPI) mutate(collection string, fn func(object)) {
	o := f.only(collection)
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(o)
}

// remove deletes the single object of a collection out of band.
func (f *fakeAPI) remove(collection string) {
	o := f.only(collection)
	f.mu.Lock()
	defer f.mu.Unlock()
	id, _ := o["id"].(string)
	delete(f.objs[collection], id)
}

func (f *fakeAPI) count(collection string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.objs[collection])
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, object{"error": object{
		"type": "invalid_request", "code": code, "message": msg, "doc_url": "https://docs.ohauthcat.com/errors/" + code,
		"request_id": "req_01J9Z3K5V7W8X9Y0Z1A2B3C4D5",
	}})
}

var idPrefixes = map[string]string{
	"organizations": "org", "domains": "dom", "connections": "conn", "directories": "dir", "webhook_endpoints": "whep",
	"policies": "pol", "role_rules": "rrule", "portal_profiles": "pprof", "log_streams": "lst", "custom_domains": "cdom",
}

func (f *fakeAPI) newID(collection string) string {
	f.seq++
	return fmt.Sprintf("%s_01J9Z3K5V7W8X9Y0Z1A2B3C%03d", idPrefixes[collection], f.seq)
}

func copyObj(o object) object {
	b, _ := json.Marshal(o)
	var out object
	_ = json.Unmarshal(b, &out)
	return out
}

func (f *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+testAPIKey {
		writeErr(w, http.StatusUnauthorized, "api_key_invalid", "bad key")
		return
	}
	raw, _ := io.ReadAll(r.Body)
	body := object{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &body); err != nil {
			writeErr(w, http.StatusBadRequest, "body_invalid", err.Error())
			return
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bodies = append(f.bodies, string(raw))
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/v1/"), "/"), "/")

	switch {
	case f.serveTable(w, r, parts, body):
	case len(parts) == 2 && parts[0] == "environment" && parts[1] == "signin_host":
		f.serveSigninHost(w, r, body)
	case parts[0] == "branding":
		f.serveBranding(w, r, body)
	case parts[0] == "organizations" && len(parts) >= 3 && parts[2] == "domains":
		f.serveDomains(w, r, parts, body)
	default:
		f.serveCollection(w, r, parts, body)
	}
}

func (f *fakeAPI) serveBranding(w http.ResponseWriter, r *http.Request, body object) {
	if r.Method == http.MethodPatch {
		for k, v := range body {
			if v == nil || v == "" {
				delete(f.branding, k)
			} else {
				f.branding[k] = v
			}
		}
	}
	writeJSON(w, 200, copyObj(f.branding))
}

func (f *fakeAPI) serveDomains(w http.ResponseWriter, r *http.Request, parts []string, body object) {
	org := parts[1]
	if _, ok := f.objs["organizations"][org]; !ok {
		writeErr(w, 404, "resource_not_found", "organization not found")
		return
	}
	col := f.collection("domains")
	if len(parts) == 3 {
		switch r.Method {
		case http.MethodPost:
			id := f.newID("domains")
			o := object{"id": id, "object": "domain", "organization_id": org, "domain": body["domain"], "state": "pending",
				"include_subdomains": body["include_subdomains"] == true, "created_at": "2026-10-29T00:00:00Z",
				"verification_record": object{"type": "TXT", "name": "_ohauthcat." + fmt.Sprint(body["domain"]), "value": "ohauthcat-verify=" + id}}
			col[id] = o
			writeJSON(w, 201, copyObj(o))
		case http.MethodGet:
			data := []object{}
			for _, o := range sorted(col) {
				if o["organization_id"] == org {
					data = append(data, copyObj(o))
				}
			}
			writeJSON(w, 200, object{"object": "list", "data": data, "has_more": false, "next_cursor": nil})
		}
		return
	}
	o, ok := col[parts[3]]
	if !ok || o["organization_id"] != org {
		writeErr(w, 404, "resource_not_found", "domain not found")
		return
	}
	switch r.Method {
	case http.MethodPatch:
		o["include_subdomains"] = body["include_subdomains"]
		writeJSON(w, 200, copyObj(o))
	case http.MethodDelete:
		delete(col, parts[3])
		writeJSON(w, 200, object{"id": parts[3], "deleted": true})
	}
}

func (f *fakeAPI) collection(name string) map[string]object {
	if f.objs[name] == nil {
		f.objs[name] = map[string]object{}
	}
	return f.objs[name]
}

func sorted(col map[string]object) []object {
	ids := make([]string, 0, len(col))
	for id := range col {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]object, 0, len(ids))
	for _, id := range ids {
		out = append(out, col[id])
	}
	return out
}

// writeOnly lists request fields the API never returns.
var writeOnly = map[string][]string{
	"connections":    {"saml_metadata_url", "saml_metadata_xml", "saml_manual", "oidc_discovery_url", "oidc_client_id", "oidc_client_secret", "organization"},
	"directories":    {"organization"},
	"log_streams":    {"token", "access_key_id", "secret_access_key", "session_token"},
	"custom_domains": {"spf_record", "dkim_records"},
}

func (f *fakeAPI) create(name string, body object) (object, int) {
	id := f.newID(name)
	o := object{"id": id, "created_at": "2026-10-29T00:00:00Z", "updated_at": "2026-10-29T00:00:00Z"}
	for k, v := range body {
		o[k] = v
	}
	for _, k := range writeOnly[name] {
		delete(o, k)
	}
	switch name {
	case "organizations":
		o["object"], o["status"] = "organization", "active"
		setDefault(o, "consent_screen", "environment_default")
		setDefault(o, "allowed_intents", []any{"sso", "dsync"})
		setDefault(o, "metadata", object{})
		delete(o, "domains")
	case "connections":
		o["object"], o["organization_id"], o["state"] = "connection", body["organization"], "draft"
		o["sp_entity_id"] = "https://sso.ohauthcat.test/sp/" + id
		o["acs_urls"] = []any{"https://sso.ohauthcat.test/acs/" + id, "https://sso-standby.ohauthcat.test/acs/" + id}
		setDefault(o, "routing_domains", []any{})
		if body["type"] == "saml" {
			o["sp_metadata_url"] = "https://sso.ohauthcat.test/metadata/" + id
			setDefault(o, "standby_acs_selection", "url")
			// Like core, a SAML connection always reports idp_initiated and,
			// once metadata is read, the IdP entity ID.
			setDefault(o, "idp_initiated", object{"enabled": false})
			if body["saml_metadata_url"] != nil {
				o["idp_entity_id"] = "https://idp.example/entity"
			}
		}
	case "directories":
		o["object"], o["organization_id"] = "directory", body["organization"]
		// Like core, pulled and CSV directories have no SCIM endpoint or
		// token and wait for their first sync.
		if pulledDirectoryProviders[fmt.Sprint(body["provider"])] {
			o["state"] = "awaiting_first_sync"
		} else {
			o["state"] = "awaiting_first_request"
			o["scim_base_url"] = "https://scim.ohauthcat.test/" + id
		}
	case "webhook_endpoints":
		o["object"] = "webhook_endpoint"
		setDefault(o, "format", "native")
		setDefault(o, "version", "1.0")
		setDefault(o, "enabled", true)
	case "policies":
		o["object"] = "policy"
		setDefault(o, "exclusions", []any{})
	case "role_rules":
		o["object"] = "role_rule"
	case "portal_profiles":
		o["object"] = "portal_profile"
	case "log_streams":
		o["object"], o["usage_month"], o["delivered_bytes"] = "log_stream", "2026-10", "0"
	case "custom_domains":
		o["object"], o["state"] = "custom_domain", "pending"
		o["dns_records"] = []any{object{"type": "CNAME", "name": body["hostname"], "value": "edge.ohauthcat.test"}}
	}
	f.collection(name)[id] = o
	switch name {
	case "directories":
		if o["scim_base_url"] == nil {
			return object{"directory": copyObj(o)}, 201
		}
		return object{"directory": copyObj(o), "scim_base_url": o["scim_base_url"], "token": "scim_secret_token_" + id}, 201
	case "webhook_endpoints":
		return object{"endpoint": copyObj(o), "secret": "whsec_" + id}, 201
	}
	return copyObj(o), 201
}

func setDefault(o object, k string, v any) {
	if _, ok := o[k]; !ok {
		o[k] = v
	}
}

func (f *fakeAPI) serveCollection(w http.ResponseWriter, r *http.Request, parts []string, body object) {
	name := parts[0]
	if _, ok := idPrefixes[name]; !ok {
		writeErr(w, 404, "route_not_found", "no route "+r.URL.Path)
		return
	}
	col := f.collection(name)
	if len(parts) == 1 {
		switch r.Method {
		case http.MethodPost:
			o, status := f.create(name, body)
			writeJSON(w, status, o)
		case http.MethodGet:
			data := []object{}
			ext := r.URL.Query().Get("external_id")
			for _, o := range sorted(col) {
				if ext == "" || o["external_id"] == ext {
					data = append(data, copyObj(o))
				}
			}
			writeJSON(w, 200, object{"object": "list", "data": data, "has_more": false, "next_cursor": nil})
		default:
			writeErr(w, 405, "method_not_allowed", r.Method)
		}
		return
	}
	id := parts[1]
	o, ok := col[id]
	if !ok {
		writeErr(w, 404, "resource_not_found", name+" not found")
		return
	}
	switch r.Method {
	case http.MethodGet:
		if name == "log_streams" {
			writeErr(w, 405, "method_not_allowed", "no single GET")
			return
		}
		writeJSON(w, 200, copyObj(o))
	case http.MethodPatch, http.MethodPut:
		if r.Method == http.MethodPut && name != "portal_profiles" || r.Method == http.MethodPatch && name == "portal_profiles" {
			writeErr(w, 405, "method_not_allowed", r.Method)
			return
		}
		for k, v := range body {
			if v == nil {
				delete(o, k)
				continue
			}
			o[k] = v
		}
		if body["clear_condition"] == true {
			delete(o, "condition")
		}
		delete(o, "clear_condition")
		for _, k := range writeOnly[name] {
			delete(o, k)
		}
		writeJSON(w, 200, copyObj(o))
	case http.MethodDelete:
		if name == "connections" && r.URL.Query().Get("confirm") != id {
			writeErr(w, 400, "confirm_required", "confirm must equal the connection id")
			return
		}
		delete(col, id)
		if name == "policies" || name == "role_rules" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(w, 200, object{"id": id, "deleted": true})
	}
}

func (f *fakeAPI) serveSigninHost(w http.ResponseWriter, r *http.Request, body object) {
	out := copyObj(f.signin)
	switch r.Method {
	case http.MethodPut:
		host, _ := body["hostname"].(string)
		want := host
		if host == "" {
			want = "signin.ohauthcat.test"
		}
		if body["confirm"] != want {
			writeErr(w, 400, "parameter_invalid", "confirm")
			return
		}
		scope, _ := body["rp_id_scope"].(string)
		if scope == "" {
			scope = "hostname"
		}
		if host == "" {
			f.signin["hostname"], f.signin["rp_id"] = nil, "signin.ohauthcat.test"
		} else {
			f.signin["hostname"], f.signin["rp_id"] = host, host
		}
		f.signin["rp_id_scope"] = scope
		out = copyObj(f.signin)
	case http.MethodGet:
		if preview := r.URL.Query().Get("preview_hostname"); preview != "" {
			f.signinPreviews = append(f.signinPreviews, preview+"|"+r.URL.Query().Get("preview_rp_id_scope"))
			out["rp_id"], out["passkeys_not_usable"] = preview, 7
		}
	}
	writeJSON(w, 200, out)
}

// pulledDirectoryProviders are the directory providers core syncs by pulling
// or by CSV upload rather than by SCIM push.
var pulledDirectoryProviders = map[string]bool{
	"csv": true, "bamboohr": true, "rippling_hris": true, "google_admin_sdk": true,
	"sftp_csv": true, "workday": true, "hibob": true, "personio": true, "gusto": true,
}
