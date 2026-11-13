// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"net/http"
)

// fakeRoute describes one table-driven object family of the fake API.
type fakeRoute struct {
	pattern   []string // collection path parts; "*" matches a parent ID
	name      string   // store collection
	prefix    string   // ID prefix
	idKey     string   // "" = "id"
	singleton bool     // the pattern is the object itself
	putCreate bool     // PUT on the item creates or replaces it
	wrap      string   // create response nests the object under this key
	secret    string   // create response carries this one-time secret key
	parentKey string   // object key set to the parent ID
	writeOnly []string // body keys never stored
	defaults  object
	noGet     bool // no single GET (read through the list)
	deleted   int  // DELETE status: 200 with Deleted, or 204
	revoke    bool // DELETE marks revoked_at instead of removing
}

var fakeRoutes = []fakeRoute{
	{pattern: []string{"organizations", "*", "api_keys"}, name: "org_keys", prefix: "key", parentKey: "organization", wrap: "api_key", secret: "secret",
		defaults: object{"object": "api_key", "type": "secret", "prefix": "sk_test_org", "revoked_at": nil}},
	{pattern: []string{"organizations", "*", "allowed_intents"}, name: "org_intents", singleton: true, parentKey: "organization_id",
		defaults: object{"object": "organization_allowed_intents", "allowed_intents": []any{"sso", "dsync"}}},
	{pattern: []string{"ssf_streams"}, name: "ssf", prefix: "ssf", deleted: 204, writeOnly: []string{"endpoint_url", "authorization_header"},
		defaults: object{"object": "ssf_stream", "audience": "https://receiver.example", "delivery_method": "poll",
			"delivery_url": "https://api.ohauthcat.test/ssf/poll", "events_requested": []any{}, "events_delivered": []any{},
			"status": "enabled", "has_authorization_header": false}},
	{pattern: []string{"organizations", "*", "user_management_settings"}, name: "org_um", singleton: true,
		defaults: object{"mfa_required": false, "sso_required": false}},
	{pattern: []string{"organizations", "*", "profile"}, name: "org_profiles", singleton: true, parentKey: "organization_id",
		defaults: object{"object": "organization_profile"}},
	{pattern: []string{"connections", "*", "shares"}, name: "shares", prefix: "cshr", parentKey: "connection_id",
		writeOnly: []string{"owner_consent", "organization"}, noGet: true, revoke: true,
		defaults: object{"object": "connection_share", "owner_organization_id": "org_owner"}},
	{pattern: []string{"directories", "*", "source"}, name: "dir_sources", singleton: true, parentKey: "directory_id",
		writeOnly: []string{"credentials"}, defaults: object{"object": "directory_source", "kind": "rippling_hris", "failures": 0, "next_sync_at": "2026-10-29T00:05:00Z"}},
	{pattern: []string{"directories", "*", "source", "ssh_key"}, name: "ssh_keys", singleton: true, parentKey: "directory_id",
		defaults: object{"object": "directory_source_ssh_key", "created_at": "2026-10-30T00:00:00Z"}},
	{pattern: []string{"environment"}, name: "environment", singleton: true, defaults: object{
		"id": "env_01J9Z3K5V7W8X9Y0Z1A2B3C4D5", "object": "environment", "project": "proj_01J9Z3K5V7W8X9Y0Z1A2B3C4D5",
		"name": "Staging", "type": "sandbox", "consent_screen_default": "on", "version_pin": "1.0", "home_region": "ap-south-1",
		"sign_in_failed_events": false, "compat_workos_enabled": false, "portal_success_urls": object{}, "disabled_notices": []any{}, "portal_embed_origins": []any{},
	}},
	{pattern: []string{"authorization", "permissions"}, name: "permissions", prefix: "perm", deleted: 204, defaults: object{"object": "permission"}},
	{pattern: []string{"authorization", "roles"}, name: "roles", prefix: "role", deleted: 204,
		defaults: object{"object": "role", "priority": 0, "permissions": []any{}}},
	{pattern: []string{"m2m_clients"}, name: "m2m", prefix: "m2m", deleted: 204, wrap: "client", secret: "client_secret",
		defaults: object{"object": "m2m_client", "auth_method": "client_secret", "access_token_seconds": 3600, "scopes": []any{}, "secret_hint": "…abcd"}},
	{pattern: []string{"oauth", "scopes"}, name: "scopes", idKey: "name", putCreate: true, noGet: true, deleted: 204,
		defaults: object{"object": "oauth_scope"}},
	{pattern: []string{"oauth", "resources"}, name: "resources", prefix: "ores", deleted: 204,
		defaults: object{"object": "oauth_resource", "scopes": []any{}, "dynamic_registration": false, "access_token_ttl_seconds": 3600, "issuer": "https://auth.ohauthcat.test"}},
	{pattern: []string{"oauth", "clients"}, name: "oauth_clients", prefix: "oacl", deleted: 204, wrap: "client", secret: "client_secret",
		defaults: object{"object": "oauth_client", "redirect_uris": []any{}, "post_logout_redirect_uris": []any{}, "scopes": []any{}, "consent_text": nil, "logo_uri": nil, "third_party": false, "registration": "managed"}},
	{pattern: []string{"sign_in_hooks"}, name: "hooks", prefix: "hook", deleted: 204, secret: "secret",
		defaults: object{"object": "sign_in_hook", "fail_mode": "closed", "timeout_ms": 2000, "enabled": true}},
	{pattern: []string{"sign_in_risk_policy"}, name: "risk", singleton: true, deleted: 204,
		defaults: object{"object": "sign_in_risk_policy", "reasons": []any{}}},
	{pattern: []string{"user_management", "bot_protection"}, name: "bot", singleton: true, writeOnly: []string{"turnstile_secret", "clear_turnstile_secret"},
		defaults: object{"object": "bot_protection_settings", "turnstile_site_key": nil, "turnstile_secret_set": false}},
	{pattern: []string{"user_management", "settings"}, name: "um_settings", singleton: true, defaults: object{
		"object": "user_management_settings", "methods": []any{"password"}, "password_min_length": 10, "password_history": 0,
		"password_check_breached": true, "bind_browser": false, "mfa_policy": "optional", "linking_rule": "verified_email",
		"session_absolute_seconds": 604800, "session_idle_seconds": 86400, "app_name": nil, "require_name": false, "native_app_origins": []any{}, "android_apps": []any{},
	}},
	{pattern: []string{"feature_flags"}, name: "flags", prefix: "ff",
		defaults: object{"object": "feature_flag", "enabled": false, "variants": []any{object{"key": "on", "value": true}, object{"key": "off", "value": false}},
			"off_variant": "off", "rules": []any{}, "fallthrough": object{"variant": "off"}}},
	{pattern: []string{"audit_log_schemas"}, name: "audit_schemas", idKey: "action", defaults: object{"object": "audit_log_schema"}},
	{pattern: []string{"trusted_issuers"}, name: "issuers", prefix: "tiss", noGet: true,
		defaults: object{"object": "trusted_issuer", "skew_seconds": 60, "claim_mapping": object{"email": "email"}, "jit_by_domain": false, "organization_id": nil}},
	{pattern: []string{"encryption_keys"}, name: "keys", prefix: "ekey",
		defaults: object{"object": "encryption_key", "scope": "environment", "version": 1, "provider": "aws_kms", "state": "active", "validated_at": "2026-10-29T00:00:00Z"}},
}

// matchRoute returns the route, the parent ID and the item ID ("" for the
// collection) for a path.
func matchRoute(parts []string) (*fakeRoute, string, string, bool) {
	for i := range fakeRoutes {
		rt := &fakeRoutes[i]
		n := len(rt.pattern)
		if len(parts) != n && (rt.singleton || len(parts) != n+1) {
			continue
		}
		parent, ok := "", true
		for j, p := range rt.pattern {
			switch {
			case p == "*":
				parent = parts[j]
			case p != parts[j]:
				ok = false
			}
			if !ok {
				break
			}
		}
		if !ok {
			continue
		}
		if len(parts) == n+1 {
			return rt, parent, parts[n], true
		}
		return rt, parent, "", true
	}
	return nil, "", "", false
}

func (rt *fakeRoute) key() string {
	if rt.idKey != "" {
		return rt.idKey
	}
	return "id"
}

func (f *fakeAPI) storeBody(rt *fakeRoute, o, body object) {
	for k, v := range body {
		o[k] = v
	}
	for _, k := range rt.writeOnly {
		delete(o, k)
	}
}

// serveTable handles the table-driven routes. It reports false when the
// path is not one of them.
//
//nolint:gocyclo // a compact fake keeps every route in one place
func (f *fakeAPI) serveTable(w http.ResponseWriter, r *http.Request, parts []string, body object) bool {
	if len(parts) == 5 && parts[2] == "api_keys" && parts[4] == "revoke" && r.Method == http.MethodPost {
		o, ok := f.collection("org_keys")[parts[3]]
		if !ok || o["organization"] != parts[1] {
			writeErr(w, 404, "resource_not_found", "api key not found")
			return true
		}
		o["revoked_at"] = "2026-10-30T00:00:00Z"
		writeJSON(w, 200, copyObj(o))
		return true
	}
	rt, parent, id, ok := matchRoute(parts)
	if !ok {
		return false
	}
	col := f.collection(rt.name)
	if rt.singleton {
		key := parent
		if key == "" {
			key = rt.name
		}
		o, exists := col[key]
		switch r.Method {
		case http.MethodGet:
			if !exists && rt.name != "environment" && rt.name != "org_profiles" && rt.name != "bot" && rt.name != "um_settings" {
				writeErr(w, 404, "resource_not_found", rt.name+" not found")
				return true
			}
		case http.MethodPatch, http.MethodPut:
			if rt.name == "bot" {
				if s, _ := body["turnstile_secret"].(string); s != "" {
					body["turnstile_secret_set"] = true
				} else if body["clear_turnstile_secret"] == true {
					body["turnstile_secret_set"] = false
				}
			}
		case http.MethodPost:
			if rt.name == "ssh_keys" {
				// Every POST generates a new key pair.
				f.seq++
				o = copyObj(rt.defaults)
				o[rt.parentKey] = parent
				o["public_key"] = fmt.Sprintf("ssh-ed25519 AAAAkey%d ohauthcat", f.seq)
				o["fingerprint"] = fmt.Sprintf("SHA256:fp%d", f.seq)
				col[key] = o
				writeJSON(w, 201, copyObj(o))
				return true
			}
		case http.MethodDelete:
			delete(col, key)
			w.WriteHeader(http.StatusNoContent)
			return true
		}
		if !exists || r.Method == http.MethodPut {
			prev := o
			o = copyObj(rt.defaults)
			if rt.parentKey != "" {
				o[rt.parentKey] = parent
			}
			if prev != nil && rt.name == "bot" {
				if _, ok := body["turnstile_secret_set"]; !ok {
					o["turnstile_secret_set"] = prev["turnstile_secret_set"]
				}
			}
			col[key] = o
		}
		if r.Method != http.MethodGet {
			f.storeBody(rt, o, body)
			o["updated_at"] = "2026-10-29T00:00:00Z"
			for k, v := range o {
				if v == nil && k != "turnstile_site_key" {
					delete(o, k)
				}
			}
		}
		writeJSON(w, 200, copyObj(o))
		return true
	}
	if id == "" {
		switch r.Method {
		case http.MethodGet:
			data := []object{}
			for _, o := range sorted(col) {
				if rt.parentKey == "" || o[rt.parentKey] == parent {
					data = append(data, copyObj(o))
				}
			}
			writeJSON(w, 200, object{"object": "list", "data": data, "has_more": false, "next_cursor": nil})
		case http.MethodPost:
			newID, _ := body[rt.key()].(string)
			if rt.idKey == "" {
				f.seq++
				newID = fmt.Sprintf("%s_01J9Z3K5V7W8X9Y0Z1A2B3C%03d", rt.prefix, f.seq)
			}
			o, exists := col[newID]
			if !exists {
				o = copyObj(rt.defaults)
				o["created_at"] = "2026-10-29T00:00:00Z"
				o["version"] = 0
			}
			o[rt.key()] = newID
			if rt.parentKey != "" {
				o[rt.parentKey] = parent
			}
			if org, ok := body["organization"]; ok && rt.name == "shares" {
				o["organization_id"] = org
			}
			if rt.name == "flags" {
				o["revision"] = 1
			}
			if rt.name == "audit_schemas" {
				o["version"] = o["version"].(int) + 1
				// Like core, every change is a new version with its own creation time.
				o["created_at"] = fmt.Sprintf("2026-10-29T00:00:%02dZ", o["version"])
			} else {
				delete(o, "version")
				if v, ok := rt.defaults["version"]; ok {
					o["version"] = v
				}
			}
			if rt.name == "ssf" {
				if u, ok := body["endpoint_url"].(string); ok {
					o["delivery_url"] = u
				}
				_, o["has_authorization_header"] = body["authorization_header"]
			}
			f.storeBody(rt, o, body)
			col[newID] = o
			out := copyObj(o)
			switch {
			case rt.wrap != "":
				out = object{rt.wrap: out, rt.secret: "secret_" + newID}
			case rt.secret != "":
				out[rt.secret] = "secret_" + newID
			}
			writeJSON(w, 201, out)
		}
		return true
	}
	o, exists := col[id]
	if r.Method == http.MethodPut && rt.putCreate {
		if !exists {
			o = copyObj(rt.defaults)
			o["created_at"] = "2026-10-29T00:00:00Z"
			o[rt.key()] = id
			col[id] = o
		}
		f.storeBody(rt, o, body)
		writeJSON(w, 200, copyObj(o))
		return true
	}
	if !exists || (rt.revoke && o["revoked_at"] != nil) {
		writeErr(w, 404, "resource_not_found", rt.name+" not found")
		return true
	}
	switch r.Method {
	case http.MethodGet:
		if rt.noGet {
			writeErr(w, 405, "method_not_allowed", "no single GET")
			return true
		}
		writeJSON(w, 200, copyObj(o))
	case http.MethodPatch, http.MethodPut:
		if rt.name == "flags" {
			if fmt.Sprint(body["revision"]) != fmt.Sprint(o["revision"]) {
				writeErr(w, 409, "feature_flag_revision_conflict", "stale revision")
				return true
			}
			o["revision"] = o["revision"].(int) + 1
			delete(body, "revision")
		}
		if r.Method == http.MethodPut {
			// PUT replaces the object: unset fields fall back to defaults.
			fresh := copyObj(rt.defaults)
			for _, k := range []string{rt.key(), "created_at", rt.parentKey} {
				if v, ok := o[k]; ok && k != "" {
					fresh[k] = v
				}
			}
			col[id] = fresh
			o = fresh
		}
		for k, v := range body {
			if v == nil {
				delete(o, k)
				delete(body, k)
			}
		}
		f.storeBody(rt, o, body)
		writeJSON(w, 200, copyObj(o))
	case http.MethodDelete:
		if rt.revoke {
			o["revoked_at"] = "2026-10-29T01:00:00Z"
			writeJSON(w, 200, copyObj(o))
			return true
		}
		delete(col, id)
		if rt.deleted == 204 {
			w.WriteHeader(http.StatusNoContent)
			return true
		}
		writeJSON(w, 200, object{"id": id, "deleted": true})
	}
	return true
}
