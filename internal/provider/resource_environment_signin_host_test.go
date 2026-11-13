// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"ohauthcat.com/terraform-provider-ohauthcat/internal/client"
)

func TestEnvironmentSigninHostResource(t *testing.T) {
	f := newFakeAPI(t)
	const name = "ohauthcat_environment_signin_host.s"
	custom := func(ack string) string {
		return f.config(`
resource "ohauthcat_environment_signin_host" "s" {
  hostname    = "login.acme.test"
  rp_id_scope = "registrable_domain"
` + ack + `
}`)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			// Adopting the current (default) host needs no acknowledgement.
			{Config: f.config(`resource "ohauthcat_environment_signin_host" "s" {}`), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(name, "id", "signin_host"),
				resource.TestCheckNoResourceAttr(name, "hostname"),
				resource.TestCheckResourceAttr(name, "rp_id", "signin.ohauthcat.test"),
				resource.TestCheckResourceAttr(name, "rp_id_scope", "hostname"),
			)},
			{Config: f.config(`resource "ohauthcat_environment_signin_host" "s" { rp_id_scope = "everything" }`), ExpectError: regexp.MustCompile(`Invalid value`)},
			{Config: custom(""), ExpectError: regexp.MustCompile(`Acknowledgement required`)},
			{Config: custom("acknowledge_passkey_reset = true"), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(name, "hostname", "login.acme.test"),
				resource.TestCheckResourceAttr(name, "rp_id", "login.acme.test"),
				resource.TestCheckResourceAttr(name, "rp_id_scope", "registrable_domain"),
			)},
			{ResourceName: name, ImportState: true, ImportStateId: "signin_host", ImportStateVerify: true, ImportStateVerifyIgnore: []string{"acknowledge_passkey_reset"}},
			{Config: f.config(`
resource "ohauthcat_environment_signin_host" "s" {
  acknowledge_passkey_reset = true
}`), Check: resource.TestCheckResourceAttr(name, "rp_id", "signin.ohauthcat.test")},
			{ResourceName: name, ImportState: true, ImportStateId: "nope", ExpectError: regexp.MustCompile(`Invalid import ID`)},
		},
	})
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.signin["hostname"] != nil {
		t.Fatal("destroy must not change the active host")
	}
	seen := map[string]bool{}
	for _, p := range f.signinPreviews {
		seen[p] = true
	}
	if !seen["login.acme.test|registrable_domain"] || !seen["signin.ohauthcat.test|"] {
		t.Fatalf("previews %v", f.signinPreviews)
	}
}

func TestSigninHostChange(t *testing.T) {
	host := "a.test"
	cur := &client.EnvironmentSigninHost{Hostname: &host, RPIDScope: "hostname"}
	for _, tc := range []struct {
		plan signinHostModel
		want bool
	}{
		{signinHostModel{Hostname: typesString("a.test")}, false},
		{signinHostModel{Hostname: typesString("b.test")}, true},
		{signinHostModel{Hostname: typesNull()}, true},
		{signinHostModel{Hostname: typesString("a.test"), RPIDScope: typesString("registrable_domain")}, true},
		{signinHostModel{Hostname: typesString("a.test"), RPIDScope: typesString("hostname")}, false},
	} {
		if got := signinHostChange(cur, tc.plan); got != tc.want {
			t.Errorf("%+v: %v", tc.plan, got)
		}
	}
	if signinHostChange(&client.EnvironmentSigninHost{}, signinHostModel{Hostname: typesNull()}) {
		t.Error("default to default is no change")
	}
	if scopeOrDefault("") != "hostname" {
		t.Error("scope default")
	}
}

func typesString(s string) types.String { return types.StringValue(s) }
func typesNull() types.String           { return types.StringNull() }
