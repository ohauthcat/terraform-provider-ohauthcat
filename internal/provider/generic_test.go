// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"ohauthcat.com/terraform-provider-ohauthcat/internal/client"
)

func TestTableFieldFromAPI(t *testing.T) {
	str := tableField{name: "s", kind: kString, mode: mOptional}
	if v, _ := str.fromAPI("", true, nil); !v.IsNull() {
		t.Fatal(`"" must map to null`)
	}
	if v, _ := str.fromAPI(nil, false, nil); !v.IsNull() {
		t.Fatal("absent must map to null")
	}
	js := tableField{name: "j", kind: kJSON, mode: mOptional}
	prior := types.StringValue(`{ "b": 1, "a": [1] }`)
	if v, err := js.fromAPI(map[string]any{"a": []any{1.0}, "b": 1.0}, true, prior); err != nil || v != prior {
		t.Fatalf("equivalent JSON must keep the prior text: %v %v", v, err)
	}
	if v, _ := js.fromAPI([]any{}, true, types.StringNull()); !v.IsNull() {
		t.Fatal("empty JSON for an unconfigured value must stay null")
	}
	if v, _ := js.fromAPI(map[string]any{"x": "y"}, true, prior); v.(types.String).ValueString() != `{"x":"y"}` {
		t.Fatalf("changed JSON: %v", v)
	}
	set := tableField{name: "l", kind: kStrSet, mode: mOptional}
	if v, _ := set.fromAPI([]any{}, true, types.SetNull(types.StringType)); !v.IsNull() {
		t.Fatal("empty list for an unconfigured set must stay null")
	}
	if _, err := set.fromAPI([]any{1.0}, true, nil); err == nil {
		t.Fatal("non-string members must fail")
	}
	n := tableField{name: "n", kind: kInt, mode: mOptComputed}
	if v, _ := n.fromAPI(42.0, true, nil); v.(types.Int64).ValueInt64() != 42 {
		t.Fatal("int")
	}
	if _, err := n.fromAPI(1.5, true, nil); err == nil {
		t.Fatal("fractions must fail")
	}
	b := tableField{name: "b", kind: kBool, mode: mOptComputed}
	if _, err := b.fromAPI("true", true, nil); err == nil {
		t.Fatal("strings are not booleans")
	}
	m := tableField{name: "m", kind: kStrMap, mode: mOptional}
	if _, err := m.fromAPI(map[string]any{"a": 1.0}, true, nil); err == nil {
		t.Fatal("non-string map values must fail")
	}
	wo := tableField{name: "w", kind: kString, mode: mOptional, writeOnly: true}
	if v, _ := wo.fromAPI(nil, false, types.StringValue("x")); v.(types.String).ValueString() != "x" {
		t.Fatal("write-only keeps the prior value")
	}
}

func TestTableSpecBody(t *testing.T) {
	s := tableSpec{fields: []tableField{
		{name: "slug", kind: kString, mode: mRequired, replace: true},
		{name: "desc", kind: kString, mode: mOptional},
		{name: "keep", kind: kString, mode: mOptional, noClear: true},
		{name: "perms", kind: kStrSet, mode: mOptional},
		{name: "rules", kind: kJSON, mode: mOptional, sendDefault: []any{}},
		{name: "parent", kind: kString, mode: mRequired, pathParam: true},
		{name: "computed", kind: kString, mode: mComputed},
	}}
	plan := map[string]attr.Value{
		"slug": types.StringValue("a"), "desc": types.StringNull(), "keep": types.StringNull(),
		"perms": types.SetNull(types.StringType), "rules": types.StringNull(), "parent": types.StringValue("p"),
		"computed": types.StringUnknown(),
	}
	state := map[string]attr.Value{
		"desc": types.StringValue("old"), "keep": types.StringValue("old"), "perms": stringSet([]string{"x"}),
	}
	create, err := s.body(plan, nil, nil, false)
	if err != nil || len(create) != 2 || create["slug"] != "a" {
		t.Fatalf("create body %v %v", create, err)
	}
	upd, err := s.body(plan, state, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := upd["slug"]; ok {
		t.Fatal("replace fields are never sent on update")
	}
	if v, ok := upd["desc"]; !ok || v != nil {
		t.Fatal("a removed optional string is sent as null")
	}
	if _, ok := upd["keep"]; ok {
		t.Fatal("noClear fields are not cleared")
	}
	if v, ok := upd["perms"].([]string); !ok || len(v) != 0 {
		t.Fatal("a removed set is sent empty")
	}
	if _, ok := upd["rules"]; ok {
		t.Fatal("defaults are sent on update only with full updates")
	}
	bad := map[string]attr.Value{"slug": types.StringValue("a"), "rules": types.StringValue("{")}
	if _, err := s.body(bad, nil, nil, false); err == nil {
		t.Fatal("invalid JSON must fail")
	}
}

func TestTableResourceSchemasValidate(t *testing.T) {
	for _, newRes := range tableResources() {
		r := newRes()
		var md resource.MetadataResponse
		r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "ohauthcat"}, &md)
		var sr resource.SchemaResponse
		r.Schema(context.Background(), resource.SchemaRequest{}, &sr)
		if sr.Diagnostics.HasError() {
			t.Fatalf("%s: %v", md.TypeName, sr.Diagnostics)
		}
		if diags := sr.Schema.ValidateImplementation(context.Background()); diags.HasError() {
			t.Fatalf("%s: %v", md.TypeName, diags)
		}
		if sr.Schema.Description == "" {
			t.Errorf("%s has no description", md.TypeName)
		}
		for name, a := range sr.Schema.Attributes {
			if a.GetDescription() == "" {
				t.Errorf("%s.%s has no description", md.TypeName, name)
			}
		}
	}
}

func TestSecretsAreSensitive(t *testing.T) {
	for _, s := range []tableSpec{m2mClientSpec, oauthClientSpec, signInHookSpec, botProtectionSpec, directorySourceSpec} {
		r := newTableResource(s)()
		var sr resource.SchemaResponse
		r.Schema(context.Background(), resource.SchemaRequest{}, &sr)
		for _, a := range s.secrets {
			if !sr.Schema.Attributes[a].IsSensitive() {
				t.Errorf("%s.%s must be sensitive", s.typeName, a)
			}
		}
		for _, f := range s.fields {
			if f.writeOnly && f.name != "owner_consent" && !sr.Schema.Attributes[f.name].IsSensitive() {
				t.Errorf("%s.%s must be sensitive", s.typeName, f.name)
			}
		}
	}
}

func TestBodyWriteOnlyAndLocalFields(t *testing.T) {
	s := directorySourceSpec
	creds := types.MapValueMust(types.StringType, map[string]attr.Value{"token": types.StringValue("t")})
	plan := map[string]attr.Value{
		"directory_id": types.StringValue("dir_1"), "credentials": types.MapNull(types.StringType),
		"credentials_wo": types.MapNull(types.StringType), "credentials_wo_version": types.Int64Value(3),
		"sync_interval_minutes": types.Int64Value(30),
	}
	config := map[string]attr.Value{"credentials_wo": creds}
	body, err := s.body(plan, nil, config, false)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(body)
	if string(got) != `{"credentials":{"token":"t"},"sync_interval_minutes":30}` {
		t.Fatalf("body %s", got)
	}
	method, patch, err := s.override(plan, nil, map[string]attr.Value{}, false)
	if err != nil || method != http.MethodPatch || len(patch) != 1 || patch["sync_interval_minutes"] != int64(30) {
		t.Fatalf("interval-only create: %s %v %v", method, patch, err)
	}
	if method, _, _ := s.override(plan, nil, config, false); method != "" {
		t.Fatalf("create with credentials overridden by %s", method)
	}
	noInterval := map[string]attr.Value{"credentials": types.MapNull(types.StringType), "sync_interval_minutes": types.Int64Unknown()}
	if _, _, err := s.override(noInterval, nil, map[string]attr.Value{}, false); err == nil {
		t.Fatal("accepted neither credentials nor an interval")
	}
	prior := map[string]attr.Value{"credentials": creds, "credentials_wo_version": types.Int64Value(1)}
	next := map[string]attr.Value{"credentials": creds, "credentials_wo_version": types.Int64Value(1), "sync_interval_minutes": types.Int64Value(60)}
	if method, _, _ := s.override(next, prior, map[string]attr.Value{}, true); method != http.MethodPatch {
		t.Fatalf("unchanged credentials sent %q", method)
	}
	next["credentials_wo_version"] = types.Int64Value(2)
	if method, _, _ := s.override(next, prior, map[string]attr.Value{}, true); method != "" {
		t.Fatalf("new credentials version overridden by %s", method)
	}
	plan["credentials"] = creds
	if _, err := s.body(plan, nil, config, false); err == nil {
		t.Fatal("accepted both credential forms")
	}
	state, err := s.toState(client.Object{"kind": "hibob", "failures": 0.0, "next_sync_at": "x"}, "dir_1", map[string]attr.Value{
		"directory_id": types.StringValue("dir_1"), "credentials_wo": creds, "credentials_wo_version": types.Int64Value(3),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !state["credentials_wo"].IsNull() || state["credentials_wo_version"].(types.Int64).ValueInt64() != 3 {
		t.Fatalf("state %v", state)
	}
}

func TestFromAPIKeepsAnEmptiedCollection(t *testing.T) {
	empty := map[fieldKind]attr.Value{
		kStrMap:  types.MapValueMust(types.StringType, map[string]attr.Value{}),
		kStrList: types.ListValueMust(types.StringType, []attr.Value{}),
		kStrSet:  types.SetValueMust(types.StringType, []attr.Value{}),
	}
	for kind, prior := range empty {
		f := tableField{name: "x", kind: kind, mode: mOptComputed}
		got, err := f.fromAPI(nil, false, prior)
		if err != nil || !got.Equal(prior) {
			t.Errorf("kind %v: planned empty came back as %v (%v)", kind, got, err)
		}
		for _, other := range []attr.Value{nil, f.null()} {
			if got, err := f.fromAPI(nil, false, other); err != nil || !got.IsNull() {
				t.Errorf("kind %v: absent without a planned value came back as %v (%v)", kind, got, err)
			}
		}
	}
	full := types.MapValueMust(types.StringType, map[string]attr.Value{"sso": types.StringValue("https://example.com")})
	f := tableField{name: "x", kind: kStrMap, mode: mOptComputed}
	if got, err := f.fromAPI(nil, false, full); err != nil || !got.IsNull() {
		t.Errorf("a value removed on the server must show as a change, got %v (%v)", got, err)
	}
}
