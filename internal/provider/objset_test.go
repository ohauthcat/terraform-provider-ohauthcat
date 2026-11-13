// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var testObjField = tableField{name: "apps", kind: kObjSet, mode: mOptional, objAttrs: []string{"package_name", "apk_key_hash"}}

func TestObjSetFromAPIRoundTrip(t *testing.T) {
	raw := []any{map[string]any{"package_name": "com.a.b", "apk_key_hash": "h"}}
	v, err := testObjField.fromAPI(raw, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := testObjField.toAPI(v)
	if err != nil {
		t.Fatal(err)
	}
	apps, ok := got.([]map[string]string)
	if !ok || len(apps) != 1 || apps[0]["package_name"] != "com.a.b" || apps[0]["apk_key_hash"] != "h" {
		t.Fatalf("%#v", got)
	}
}

func TestObjSetFromAPIEmptyAndNull(t *testing.T) {
	if v, err := testObjField.fromAPI([]any{}, true, nil); err != nil || !v.IsNull() {
		t.Fatalf("unconfigured empty: %v %v", v, err)
	}
	prior := types.SetValueMust(testObjField.objType(), []attr.Value{})
	if v, err := testObjField.fromAPI([]any{}, true, prior); err != nil || v.IsNull() {
		t.Fatalf("configured empty: %v %v", v, err)
	}
	if v, err := testObjField.fromAPI(nil, false, nil); err != nil || !v.IsNull() {
		t.Fatalf("absent: %v %v", v, err)
	}
	if c, ok := testObjField.clearValue().([]map[string]string); !ok || len(c) != 0 {
		t.Fatalf("clear %#v", testObjField.clearValue())
	}
}

func TestObjSetFromAPIRejectsBadShapes(t *testing.T) {
	for _, raw := range []any{"x", []any{"x"}, []any{map[string]any{"package_name": "a"}}, []any{map[string]any{"package_name": "a", "apk_key_hash": 1}}} {
		if _, err := testObjField.fromAPI(raw, true, nil); err == nil {
			t.Fatalf("accepted %#v", raw)
		}
	}
}

func TestAndroidAppProblem(t *testing.T) {
	for _, tc := range []struct {
		pkg, hash, want string
	}{
		{"com.acme.app", testAPKHash, ""},
		{"com.acme_2.App", testAPKHash, ""},
		{"acme", testAPKHash, "application ID"},
		{"com.1acme", testAPKHash, "application ID"},
		{"com." + strings.Repeat("a", 252), testAPKHash, "application ID"},
		{"com.acme.app", testAPKHash[:42], "43 characters"},
		{"com.acme.app", testAPKHash[:42] + "=", "43 characters"},
	} {
		got := androidAppProblem(map[string]string{"package_name": tc.pkg, "apk_key_hash": tc.hash})
		if (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s %s: %q", tc.pkg, tc.hash, got)
		}
	}
}

func TestCheckAndroidApps(t *testing.T) {
	app := func(pkg string) attr.Value {
		return types.ObjectValueMust(testObjField.objType().AttrTypes, map[string]attr.Value{"package_name": types.StringValue(pkg), "apk_key_hash": types.StringValue(testAPKHash)})
	}
	plan := func(origins []string, pkgs ...string) map[string]attr.Value {
		elems := make([]attr.Value, 0, len(pkgs))
		for _, p := range pkgs {
			elems = append(elems, app(p))
		}
		return map[string]attr.Value{
			"native_app_origins": stringSet(origins),
			"android_apps":       types.SetValueMust(testObjField.objType(), elems),
		}
	}
	listed := []string{androidOriginPrefix + testAPKHash}
	if err := checkAndroidApps(plan(listed, "com.a.b")); err != nil {
		t.Fatal(err)
	}
	if err := checkAndroidApps(map[string]attr.Value{}); err != nil {
		t.Fatal(err)
	}
	if err := checkAndroidApps(plan(nil, "com.a.b")); err == nil || !strings.Contains(err.Error(), "native_app_origins") {
		t.Fatal(err)
	}
	many := make([]string, 0, maxAndroidApps+1)
	for i := range maxAndroidApps + 1 {
		many = append(many, "com.a.p"+strings.Repeat("x", i+1))
	}
	if err := checkAndroidApps(plan(listed, many...)); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatal(err)
	}
}
