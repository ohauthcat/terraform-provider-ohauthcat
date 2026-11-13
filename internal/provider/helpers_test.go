// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"ohauthcat.com/terraform-provider-ohauthcat/internal/client"
)

func runString(v validator.String, val types.String) bool {
	var resp validator.StringResponse
	v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("x"), ConfigValue: val}, &resp)
	return resp.Diagnostics.HasError()
}

func runSet(v validator.Set, val types.Set) bool {
	var resp validator.SetResponse
	v.ValidateSet(context.Background(), validator.SetRequest{Path: path.Root("x"), ConfigValue: val}, &resp)
	return resp.Diagnostics.HasError()
}

func TestStringValidators(t *testing.T) {
	cases := []struct {
		name string
		v    validator.String
		in   types.String
		bad  bool
	}{
		{"nonEmpty ok", nonEmpty{}, types.StringValue("a"), false},
		{"nonEmpty blank", nonEmpty{}, types.StringValue(" \t"), true},
		{"nonEmpty empty", nonEmpty{}, types.StringValue(""), true},
		{"nonEmpty null", nonEmpty{}, types.StringNull(), false},
		{"nonEmpty unknown", nonEmpty{}, types.StringUnknown(), false},
		{"oneOf ok", oneOf{"a", "b"}, types.StringValue("b"), false},
		{"oneOf bad", oneOf{"a", "b"}, types.StringValue("c"), true},
		{"oneOf null", oneOf{"a"}, types.StringNull(), false},
		{"json ok", jsonOf[client.PolicyExpression]{what: "x"}, types.StringValue(`{"kind":"leaf"}`), false},
		{"json unknown field", jsonOf[client.PolicyExpression]{what: "x"}, types.StringValue(`{"kinds":"leaf"}`), true},
		{"json trailing", jsonOf[client.PolicyExpression]{what: "x"}, types.StringValue(`{} {}`), true},
		{"json broken", jsonOf[client.PolicyExpression]{what: "x"}, types.StringValue(`{`), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runString(tc.v, tc.in); got != tc.bad {
				t.Fatalf("error=%v want %v", got, tc.bad)
			}
			if tc.v.Description(context.Background()) == "" || tc.v.MarkdownDescription(context.Background()) == "" {
				t.Fatal("missing description")
			}
		})
	}
}

func TestSetValidators(t *testing.T) {
	if runSet(setOf{"a"}, stringSet([]string{"a"})) || !runSet(setOf{"a"}, stringSet([]string{"a", "z"})) {
		t.Fatal("setOf")
	}
	if runSet(setOf{"a"}, types.SetNull(types.StringType)) || runSet(setNotEmpty{}, types.SetUnknown(types.StringType)) {
		t.Fatal("null and unknown sets are not validated")
	}
	if !runSet(setNotEmpty{}, stringSet(nil)) || runSet(setNotEmpty{}, stringSet([]string{"x"})) {
		t.Fatal("setNotEmpty")
	}
	if runSet(setOf{"a"}, types.SetValueMust(types.StringType, []attr.Value{types.StringUnknown()})) {
		t.Fatal("unknown members are skipped")
	}
}

func TestKeepEquivalentJSON(t *testing.T) {
	api := `{"kind":"leaf","values":["a"]}`
	prior := types.StringValue("{\n  \"values\": [\"a\"],\n  \"kind\": \"leaf\"\n}")
	if got := keepEquivalentJSON[client.PolicyExpression](prior, api); !got.Equal(prior) {
		t.Fatalf("equivalent text must be kept, got %s", got)
	}
	if got := keepEquivalentJSON[client.PolicyExpression](types.StringValue(`{"kind":"all"}`), api); got.ValueString() != api {
		t.Fatalf("a different document must take the API value, got %s", got)
	}
	if got := keepEquivalentJSON[client.PolicyExpression](types.StringNull(), api); got.ValueString() != api {
		t.Fatal("null prior takes the API value")
	}
	if got := keepEquivalentJSON[client.PolicyExpression](types.StringValue("{"), api); got.ValueString() != api {
		t.Fatal("broken prior takes the API value")
	}
}

func TestCanonicalJSONSortsKeys(t *testing.T) {
	got, err := canonicalJSON(client.PolicyExpression{Kind: "leaf", Attribute: "email"})
	if err != nil || got != `{"attribute":"email","kind":"leaf"}` {
		t.Fatalf("got %s %v", got, err)
	}
}

func TestValueHelpers(t *testing.T) {
	if !nullableString("").IsNull() || nullableString("a").ValueString() != "a" {
		t.Fatal("nullableString")
	}
	if !ptrString(nil).IsNull() {
		t.Fatal("ptrString nil")
	}
	if optString(types.StringNull()) != nil || optString(types.StringUnknown()) != nil || *optString(types.StringValue("x")) != "x" {
		t.Fatal("optString")
	}
	if strValue(types.StringUnknown()) != "" || optBool(types.BoolNull()) != nil || !*optBool(types.BoolValue(true)) {
		t.Fatal("strValue/optBool")
	}
	if changedString(types.StringValue("a"), types.StringValue("a")) != nil || *changedString(types.StringValue("b"), types.StringValue("a")) != "b" {
		t.Fatal("changedString")
	}
	if changedString(types.StringNull(), types.StringValue("a")) != nil {
		t.Fatal("changedString null")
	}
	var d diagsT
	if setStrings(context.Background(), types.SetNull(types.StringType), &d) != nil || mapStrings(context.Background(), types.MapNull(types.StringType), &d) != nil {
		t.Fatal("null collections")
	}
}

func TestConfigureRejectsWrongProviderData(t *testing.T) {
	var b base
	var d diagsT
	b.configure(nil, &d)
	if d.HasError() || b.client != nil {
		t.Fatal("nil provider data is a no-op")
	}
	b.configure("not a client", &d)
	if !d.HasError() {
		t.Fatal("wrong provider data must fail")
	}
}
