// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"ohauthcat.com/terraform-provider-ohauthcat/internal/client"
)

const orgHCL = `
resource "ohauthcat_organization" "acme" {
  name = "Acme"
}
`

// driftStep re-plans cfg after an out-of-band change and expects a diff.
func driftStep(cfg string, change func()) resource.TestStep {
	return resource.TestStep{PreConfig: change, Config: cfg, PlanOnly: true, ExpectNonEmptyPlan: true}
}

func TestOrganizationDomainResource(t *testing.T) {
	f := newFakeAPI(t)
	const name = "ohauthcat_organization_domain.d"
	cfg := func(include bool) string {
		return f.config(orgHCL + `
resource "ohauthcat_organization_domain" "d" {
  organization_id    = ohauthcat_organization.acme.id
  domain             = "acme.com"
  include_subdomains = ` + map[bool]string{true: "true", false: "false"}[include] + `
}`)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: cfg(false), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^dom_`)),
				resource.TestCheckResourceAttr(name, "state", "pending"),
				resource.TestCheckResourceAttr(name, "verification_record.type", "TXT"),
			)},
			{ResourceName: name, ImportState: true, ImportStateVerify: true, ImportStateIdFunc: importID(name, "organization_id", "id")},
			driftStep(cfg(false), func() { f.mutate("domains", func(o object) { o["include_subdomains"] = true }) }),
			{Config: cfg(true), Check: resource.TestCheckResourceAttr(name, "include_subdomains", "true")},
			driftStep(cfg(true), func() { f.remove("domains") }),
			{ResourceName: name, ImportState: true, ImportStateId: "not-a-pair", ExpectError: regexp.MustCompile(`Invalid import ID`)},
		},
	})
}

func TestConnectionResourceSAML(t *testing.T) {
	f := newFakeAPI(t)
	const name = "ohauthcat_connection.saml"
	cfg := func(conName, url string) string {
		return f.config(orgHCL + `
resource "ohauthcat_connection" "saml" {
  organization_id   = ohauthcat_organization.acme.id
  type              = "saml"
  name              = "` + conName + `"
  saml_metadata_url = "` + url + `"
  routing_domains   = ["acme.com"]
  catalogue_idp     = "okta"
}`)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: cfg("Okta", "https://idp.example/meta"), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^conn_`)),
				resource.TestCheckResourceAttr(name, "state", "draft"),
				resource.TestCheckResourceAttr(name, "acs_urls.#", "2"),
				resource.TestCheckResourceAttr(name, "standby_acs_selection", "url"),
				resource.TestCheckResourceAttrSet(name, "sp_metadata_url"),
			)},
			{ResourceName: name, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"saml_metadata_url"}},
			driftStep(cfg("Okta", "https://idp.example/meta"), func() {
				f.mutate("connections", func(o object) { o["routing_domains"] = []any{"evil.com"} })
			}),
			{Config: cfg("Okta prod", "https://idp.example/meta2"), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(name, "name", "Okta prod"),
				resource.TestCheckResourceAttr(name, "routing_domains.0", "acme.com"),
			)},
		},
	})
}

func TestConnectionResourceOIDCAndManual(t *testing.T) {
	f := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: f.config(orgHCL + `
resource "ohauthcat_connection" "oidc" {
  organization_id    = ohauthcat_organization.acme.id
  type               = "oidc"
  oidc_discovery_url = "https://idp.example/.well-known/openid-configuration"
  oidc_client_id     = "client"
  oidc_client_secret = "secret"
}
resource "ohauthcat_connection" "manual" {
  organization_id = ohauthcat_organization.acme.id
  type            = "saml"
  saml_manual = {
    idp_entity_id   = "https://idp.example"
    sso_url         = "https://idp.example/sso"
    certificate_pem = "-----BEGIN CERTIFICATE-----"
  }
}`), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("ohauthcat_connection.oidc", "type", "oidc"),
				resource.TestCheckNoResourceAttr("ohauthcat_connection.oidc", "standby_acs_selection"),
				resource.TestCheckResourceAttr("ohauthcat_connection.oidc", "oidc_client_secret", "secret"),
				resource.TestCheckResourceAttr("ohauthcat_connection.manual", "saml_manual.sso_url", "https://idp.example/sso"),
			)},
		},
	})
	if f.count("connections") != 0 {
		t.Fatal("destroy left connections behind")
	}
}

func TestConnectionResourceValidation(t *testing.T) {
	f := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: f.config(`
resource "ohauthcat_connection" "x" {
  organization_id   = "org_x"
  type              = "oidc"
  saml_metadata_url = "https://idp.example/meta"
}`), ExpectError: regexp.MustCompile(`Not valid for OIDC`)},
			{Config: f.config(`
resource "ohauthcat_connection" "x" {
  organization_id    = "org_x"
  type               = "saml"
  oidc_client_secret = "s"
}`), ExpectError: regexp.MustCompile(`Not valid for SAML`)},
			{Config: f.config(`
resource "ohauthcat_connection" "x" {
  organization_id   = "org_x"
  type              = "saml"
  saml_metadata_url = "https://idp.example/meta"
  saml_metadata_xml = "<x/>"
}`), ExpectError: regexp.MustCompile(`Conflicting SAML configuration`)},
		},
	})
}

func TestDirectoryResource(t *testing.T) {
	f := newFakeAPI(t)
	const name = "ohauthcat_directory.d"
	cfg := func(dirName string) string {
		return f.config(orgHCL + `
resource "ohauthcat_directory" "d" {
  organization_id = ohauthcat_organization.acme.id
  idp             = "okta"
  ` + dirName + `
}`)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: cfg(`name = "Okta SCIM"`), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^dir_`)),
				resource.TestMatchResourceAttr(name, "scim_token", regexp.MustCompile(`^scim_secret_token_`)),
				resource.TestCheckResourceAttr(name, "state", "awaiting_first_request"),
			)},
			{ResourceName: name, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"scim_token"}},
			driftStep(cfg(`name = "Okta SCIM"`), func() { f.mutate("directories", func(o object) { o["name"] = "x" }) }),
			{Config: cfg(``), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckNoResourceAttr(name, "name"),
				resource.TestMatchResourceAttr(name, "scim_token", regexp.MustCompile(`^scim_secret_token_`)),
			)},
		},
	})
}

// A pulled directory has no SCIM endpoint or token: both stay null, the
// state reads awaiting_first_sync, and a re-plan shows no diff.
func TestDirectoryResourcePulledSource(t *testing.T) {
	f := newFakeAPI(t)
	const name = "ohauthcat_directory.hris"
	cfg := f.config(orgHCL + `
resource "ohauthcat_directory" "hris" {
  organization_id = ohauthcat_organization.acme.id
  idp             = "bamboohr"
}`)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: cfg, Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^dir_`)),
				resource.TestCheckResourceAttr(name, "state", "awaiting_first_sync"),
				resource.TestCheckNoResourceAttr(name, "scim_base_url"),
				resource.TestCheckNoResourceAttr(name, "scim_token"),
			)},
			{Config: cfg, PlanOnly: true},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
			driftStep(cfg, func() { f.mutate("directories", func(o object) { o["name"] = "x" }) }),
		},
	})
}

func TestWebhookEndpointResource(t *testing.T) {
	f := newFakeAPI(t)
	const name = "ohauthcat_webhook_endpoint.w"
	cfg := func(enabled string) string {
		return f.config(`
resource "ohauthcat_webhook_endpoint" "w" {
  url     = "https://app.example/hooks"
  events  = ["connection.activated", "dsync.user.created"]
  ` + enabled + `
}`)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: cfg(""), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestMatchResourceAttr(name, "secret", regexp.MustCompile(`^whsec_`)),
				resource.TestCheckResourceAttr(name, "enabled", "true"),
				resource.TestCheckResourceAttr(name, "format", "native"),
				resource.TestCheckResourceAttr(name, "events.#", "2"),
			)},
			{ResourceName: name, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"secret"}},
			driftStep(cfg(""), func() { f.mutate("webhook_endpoints", func(o object) { o["url"] = "https://evil.example" }) }),
			{Config: cfg("enabled = false"), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(name, "enabled", "false"),
				resource.TestCheckResourceAttr(name, "url", "https://app.example/hooks"),
				resource.TestMatchResourceAttr(name, "secret", regexp.MustCompile(`^whsec_`)),
			)},
		},
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: f.config(`
resource "ohauthcat_webhook_endpoint" "bad" {
  url    = "https://app.example/hooks"
  events = []
}`), ExpectError: regexp.MustCompile(`Empty set`)},
		},
	})
}

func TestSignInPolicyResource(t *testing.T) {
	f := newFakeAPI(t)
	const name = "ohauthcat_sign_in_policy.p"
	cfg := func(maxAge string) string {
		return f.config(orgHCL + `
resource "ohauthcat_sign_in_policy" "p" {
  organization_id = ohauthcat_organization.acme.id
  kind            = "session"
  config          = jsonencode({ max_age_seconds = ` + maxAge + ` })
}`)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: cfg("3600"), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^pol_`)),
				resource.TestCheckResourceAttr(name, "config", `{"max_age_seconds":3600}`),
			)},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
			driftStep(cfg("3600"), func() {
				f.mutate("policies", func(o object) { o["config"] = object{"max_age_seconds": 60} })
			}),
			{Config: cfg("7200"), Check: resource.TestCheckResourceAttr(name, "config", `{"max_age_seconds":7200}`)},
		},
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: f.config(`
resource "ohauthcat_sign_in_policy" "bad" {
  kind   = "session"
  config = jsonencode({ max_age = 1 })
}`), ExpectError: regexp.MustCompile(`Invalid JSON`)},
		},
	})
}

func TestRoleAssignmentRuleResource(t *testing.T) {
	f := newFakeAPI(t)
	const name = "ohauthcat_role_assignment_rule.r"
	withCond := f.config(`
resource "ohauthcat_role_assignment_rule" "r" {
  kind     = "group"
  match    = { idp_group = "Admins" }
  role     = "admin"
  priority = 10
  condition = {
    action     = "deny"
    expression = jsonencode({ kind = "leaf", attribute = "email.domain", operator = "equals", values = ["contractor.com"] })
  }
}`)
	noCond := f.config(`
resource "ohauthcat_role_assignment_rule" "r" {
  kind     = "group"
  match    = { idp_group = "Admins" }
  role     = "owner"
  priority = 5
}`)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: withCond, Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^rrule_`)),
				resource.TestCheckResourceAttr(name, "condition.action", "deny"),
				resource.TestCheckResourceAttr(name, "match.idp_group", "Admins"),
			)},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
			driftStep(withCond, func() { f.mutate("role_rules", func(o object) { o["priority"] = 99 }) }),
			{Config: noCond, Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(name, "role", "owner"),
				resource.TestCheckResourceAttr(name, "priority", "5"),
				resource.TestCheckNoResourceAttr(name, "condition.action"),
			)},
		},
	})
}

func TestPortalProfileResource(t *testing.T) {
	f := newFakeAPI(t)
	const name = "ohauthcat_portal_profile.p"
	cfg := func(idps string) string {
		return f.config(`
resource "ohauthcat_portal_profile" "p" {
  name             = "Default"
  allowed_idps     = [` + idps + `]
  allowed_features = ["sso", "dsync"]
}`)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: cfg(`"okta", "entra"`), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^pprof_`)),
				resource.TestCheckResourceAttr(name, "allowed_idps.#", "2"),
				resource.TestCheckResourceAttr(name, "required_attributes.#", "0"),
			)},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
			driftStep(cfg(`"okta", "entra"`), func() { f.mutate("portal_profiles", func(o object) { o["name"] = "x" }) }),
			{Config: cfg(`"okta"`), Check: resource.TestCheckResourceAttr(name, "allowed_idps.#", "1")},
		},
	})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: f.config(`
resource "ohauthcat_portal_profile" "bad" {
  name             = "x"
  allowed_idps     = ["myspace"]
  allowed_features = ["sso"]
}`), ExpectError: regexp.MustCompile(`Invalid set member`)},
		},
	})
}

func TestBrandingResource(t *testing.T) {
	f := newFakeAPI(t)
	const name = "ohauthcat_branding.b"
	full := f.config(`
resource "ohauthcat_branding" "b" {
  app_name = "Acme"
  radius   = 8
  light    = { primary = "#123456" }
}`)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: full, Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(name, "id", "branding"),
				resource.TestCheckResourceAttr(name, "app_name", "Acme"),
				resource.TestCheckResourceAttr(name, "light.primary", "#123456"),
			)},
			{ResourceName: name, ImportState: true, ImportStateId: "branding", ImportStateVerify: true},
			{PreConfig: func() {
				f.mu.Lock()
				f.branding["app_name"] = "Changed elsewhere"
				f.mu.Unlock()
			}, Config: full, PlanOnly: true, ExpectNonEmptyPlan: true},
			{Config: f.config(`
resource "ohauthcat_branding" "b" {
  font  = "serif"
  light = { primary = "#123456" }
}`), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckNoResourceAttr(name, "app_name"),
				resource.TestCheckNoResourceAttr(name, "radius"),
				resource.TestCheckResourceAttr(name, "font", "serif"),
			)},
			{ResourceName: name, ImportState: true, ImportStateId: "nope", ExpectError: regexp.MustCompile(`Invalid import ID`)},
		},
	})
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.branding["font"]; ok {
		t.Fatal("destroy did not clear branding")
	}
}

// forget drops a resource from state without destroying it, so a later step
// can import it into an empty address.
func forget(addr string) string {
	return `
removed {
  from = ` + addr + `
  lifecycle {
    destroy = false
  }
}`
}

// An imported branding brings in its themes and surfaces, so the plan right
// after the import is empty.
func TestBrandingResource_ImportThenPlanClean(t *testing.T) {
	f := newFakeAPI(t)
	const name = "ohauthcat_branding.b"
	cfg := f.config(`
resource "ohauthcat_branding" "b" {
  app_name = "Acme"
  light    = { primary = "#123456" }
  dark     = { primary = "#abcdef" }
  surfaces = jsonencode({ portal = { radius = 6 } })
}`)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: cfg},
			{Config: f.config(forget("ohauthcat_branding.b"))},
			{Config: cfg, ResourceName: name, ImportState: true, ImportStateId: "branding", ImportStatePersist: true},
			{Config: cfg, PlanOnly: true},
			// The themes are managed after the import: an outside change shows.
			{PreConfig: func() {
				f.mu.Lock()
				f.branding["dark"] = map[string]any{"primary": "#000000"}
				f.mu.Unlock()
			}, Config: cfg, PlanOnly: true, ExpectNonEmptyPlan: true},
		},
	})
}

// An import cannot read the write-only credentials back; the first apply
// records them instead of replacing the stream.
func TestLogStreamResource_ImportAdoptsCredentials(t *testing.T) {
	f := newFakeAPI(t)
	const name = "ohauthcat_log_stream.l"
	cfg := func(token string) string {
		return f.config(`
resource "ohauthcat_log_stream" "l" {
  type     = "http"
  endpoint = "https://logs.example/a"
  token    = "` + token + `"
}`)
	}
	var id string
	sameID := func(s *terraformState) error {
		if s.RootModule().Resources[name].Primary.ID != id {
			return errReplaced
		}
		return nil
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: cfg("tok"), Check: func(s *terraformState) error { id = s.RootModule().Resources[name].Primary.ID; return nil }},
			{Config: f.config(forget(name))},
			{Config: cfg("tok"), ResourceName: name, ImportState: true, ImportStateIdFunc: func(*terraformState) (string, error) { return id, nil }, ImportStatePersist: true},
			{Config: cfg("tok"), Check: resource.ComposeAggregateTestCheckFunc(sameID, resource.TestCheckResourceAttr(name, "token", "tok"))},
			{Config: cfg("tok"), PlanOnly: true},
			// Once recorded, a new token replaces the stream as before.
			{Config: cfg("tok2"), Check: func(s *terraformState) error {
				if s.RootModule().Resources[name].Primary.ID == id {
					return fmt.Errorf("token change did not replace the stream")
				}
				return nil
			}},
		},
	})
}

func TestLogStreamResource(t *testing.T) {
	f := newFakeAPI(t)
	const name = "ohauthcat_log_stream.l"
	cfg := func(endpoint string) string {
		return f.config(`
resource "ohauthcat_log_stream" "l" {
  type     = "http"
  endpoint = "` + endpoint + `"
  token    = "tok"
}`)
	}
	var firstID string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: cfg("https://logs.example/a"), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^lst_`)),
				resource.TestCheckResourceAttr(name, "token", "tok"),
				func(s *terraformState) error { firstID = s.RootModule().Resources[name].Primary.ID; return nil },
			)},
			{ResourceName: name, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"token"}},
			driftStep(cfg("https://logs.example/a"), func() { f.remove("log_streams") }),
			{Config: cfg("https://logs.example/b"), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(name, "endpoint", "https://logs.example/b"),
				func(s *terraformState) error {
					if s.RootModule().Resources[name].Primary.ID == firstID {
						return errReplaced
					}
					return nil
				},
			)},
		},
	})
}

func TestCustomDomainResource(t *testing.T) {
	f := newFakeAPI(t)
	const name = "ohauthcat_custom_domain.c"
	cfg := func(host string) string {
		return f.config(`
resource "ohauthcat_custom_domain" "c" {
  type     = "portal"
  hostname = "` + host + `"
}`)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: cfg("sso.acme.com"), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^cdom_`)),
				resource.TestCheckResourceAttr(name, "dns_records.0.type", "CNAME"),
				resource.TestCheckResourceAttr(name, "state", "pending"),
			)},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
			driftStep(cfg("sso.acme.com"), func() { f.mutate("custom_domains", func(o object) { o["hostname"] = "other.acme.com" }) }),
			{Config: cfg("login.acme.com"), Check: resource.TestCheckResourceAttr(name, "hostname", "login.acme.com")},
			{Config: f.config(`
resource "ohauthcat_custom_domain" "mail" {
  type        = "email"
  hostname    = "mail.acme.com"
  spf_record  = "v=spf1 include:ohauthcat.test ~all"
  dkim_records = [{ type = "CNAME", name = "s1._domainkey.acme.com", value = "s1.ohauthcat.test" }]
}`), Check: resource.TestCheckResourceAttr("ohauthcat_custom_domain.mail", "dkim_records.0.type", "CNAME")},
			{Config: f.config(`
resource "ohauthcat_custom_domain" "signin" {
  type     = "signin"
  hostname = "login.acme.com"
}`), Check: resource.TestCheckResourceAttr("ohauthcat_custom_domain.signin", "type", "signin")},
			{Config: f.config(`
resource "ohauthcat_custom_domain" "bogus" {
  type     = "broker_saml"
  hostname = "x.acme.com"
}`), ExpectError: regexp.MustCompile(`broker_scim`)},
			{Config: f.config(`
resource "ohauthcat_custom_domain" "combined" {
  type     = "broker_scim"
  hostname = "idp.acme.com"
}`), Check: resource.TestCheckResourceAttr("ohauthcat_custom_domain.combined", "type", "broker_scim")},
		},
	})
}

func TestBrandingSurfaces(t *testing.T) {
	f := newFakeAPI(t)
	const name = "ohauthcat_branding.b"
	cfg := func(radius string) string {
		return f.config(`
resource "ohauthcat_branding" "b" {
  favicon_url = "https://assets.ohauthcat.test/f.ico"
  surfaces = jsonencode({
    portal = { radius = ` + radius + `, light = { primary = "#000000" } }
    email  = { font = "serif" }
  })
}`)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: f.config(`
resource "ohauthcat_branding" "b" {
  surfaces = "[1]"
}`), PlanOnly: true, ExpectError: regexp.MustCompile(`Invalid JSON`)},
			{Config: cfg("4"), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(name, "favicon_url", "https://assets.ohauthcat.test/f.ico"),
				resource.TestCheckResourceAttrSet(name, "surfaces"),
			)},
			driftStep(cfg("4"), func() {
				f.mu.Lock()
				f.branding["surfaces"] = object{"portal": object{"radius": 9}}
				f.mu.Unlock()
			}),
			{Config: cfg("6"), Check: resource.TestCheckResourceAttr(name, "surfaces",
				`{"email":{"font":"serif"},"portal":{"light":{"primary":"#000000"},"radius":6}}`)},
		},
	})
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.branding["surfaces"].(map[string]any); !ok || len(s) != 0 {
		t.Fatalf("destroy must remove the sets, got %v", f.branding["surfaces"])
	}
}

func TestBrandingSurfaces_EmailColors(t *testing.T) {
	f := newFakeAPI(t)
	const name = "ohauthcat_branding.b"
	cfg := func(accent string) string {
		return f.config(`
resource "ohauthcat_branding" "b" {
  surfaces = jsonencode({
    email = {
      colors = {
        text   = { light = "#111827", dark = "#f3f4f6" }
        accent = { light = "` + accent + `", dark = "#60a5fa" }
      }
    }
  })
}`)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: cfg("#1d4ed8"), Check: resource.TestCheckResourceAttr(name, "surfaces",
				`{"email":{"colors":{"accent":{"dark":"#60a5fa","light":"#1d4ed8"},"text":{"dark":"#f3f4f6","light":"#111827"}}}}`)},
			driftStep(cfg("#1d4ed8"), func() {
				f.mu.Lock()
				f.branding["surfaces"] = object{"email": object{"colors": object{"accent": object{"light": "#000000"}}}}
				f.mu.Unlock()
			}),
			{Config: cfg("#1e40af"), Check: resource.TestCheckResourceAttr(name, "surfaces",
				`{"email":{"colors":{"accent":{"dark":"#60a5fa","light":"#1e40af"},"text":{"dark":"#f3f4f6","light":"#111827"}}}}`)},
		},
	})
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.branding["surfaces"].(map[string]any); !ok || len(s) != 0 {
		t.Fatalf("destroy must remove the sets, got %v", f.branding["surfaces"])
	}
}

func TestSurfacesToState(t *testing.T) {
	if !surfacesToState(map[string]any{"portal": map[string]any{}}, types.StringNull()).IsNull() {
		t.Fatal("unmanaged sets stay null")
	}
	prior := types.StringValue(`{ "email": {} }`)
	if surfacesToState(map[string]any{"email": map[string]any{}}, prior) != prior {
		t.Fatal("equivalent JSON keeps the configured text")
	}
	if got := surfacesToState(nil, prior).ValueString(); got != "{}" {
		t.Fatalf("missing sets read as {}: %s", got)
	}
}

// A minimal SAML connection (no routing domains, catalogue IdP or
// idp_initiated in the configuration) must plan no changes after apply, and so
// must one that turns idp_initiated off explicitly.
func TestConnectionResourceMinimalSAMLHasNoDrift(t *testing.T) {
	f := newFakeAPI(t)
	const name = "ohauthcat_connection.min"
	cfg := func(extra string) string {
		return f.config(orgHCL + `
resource "ohauthcat_connection" "min" {
  organization_id   = ohauthcat_organization.acme.id
  type              = "saml"
  name              = "Minimal"
  saml_metadata_url = "https://idp.example/meta"
` + extra + `
}`)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: cfg(""), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(name, "idp_entity_id", "https://idp.example/entity"),
				resource.TestCheckNoResourceAttr(name, "idp_initiated.enabled"),
			)},
			{Config: cfg(""), PlanOnly: true},
			{ResourceName: name, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"saml_metadata_url"}},
			{Config: cfg("  idp_initiated = { enabled = false }"), Check: resource.TestCheckResourceAttr(name, "idp_initiated.enabled", "false")},
			{Config: cfg("  idp_initiated = { enabled = false }"), PlanOnly: true},
		},
	})
}

func TestConnectionToStateIDPInitiated(t *testing.T) {
	off := &client.IDPInitiated{}
	on := &client.IDPInitiated{Enabled: true, ClientID: "pk_1"}
	configured := types.ObjectValueMust(idpInitiatedAttrTypes, map[string]attr.Value{
		"enabled": types.BoolValue(false), "client_id": types.StringNull(), "default_redirect_uri": types.StringNull(),
	})
	for _, tc := range []struct {
		name     string
		api      *client.IDPInitiated
		prior    types.Object
		wantNull bool
	}{
		{"default while unset", off, types.ObjectNull(idpInitiatedAttrTypes), true},
		{"default while unknown at create", off, types.ObjectUnknown(idpInitiatedAttrTypes), true},
		{"default while configured", off, configured, false},
		{"enabled outside terraform", on, types.ObjectNull(idpInitiatedAttrTypes), false},
		{"absent from the API", nil, configured, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := connectionToState(&client.Connection{ID: "conn_1", Type: "saml", IDPInitiated: tc.api}, connectionModel{IDPInitiated: tc.prior})
			if got.IDPInitiated.IsNull() != tc.wantNull {
				t.Fatalf("idp_initiated null = %v, want %v", got.IDPInitiated.IsNull(), tc.wantNull)
			}
		})
	}
	if !idpInitiatedIsDefault(off) || idpInitiatedIsDefault(on) || idpInitiatedIsDefault(&client.IDPInitiated{DefaultRedirectURI: "https://app.example/cb"}) {
		t.Fatal("default detection wrong")
	}
}

// TestConnectionImportThenPlanIsClean imports a connection, whose write-only
// IdP inputs the API never returns, and checks that the first apply only
// records them (no API write, server values kept) and the next plan is empty.
func TestConnectionImportThenPlanIsClean(t *testing.T) {
	f := newFakeAPI(t)
	const name = "ohauthcat_connection.imp"
	cfg := func(conName string) string {
		return f.config(orgHCL + `
resource "ohauthcat_connection" "imp" {
  organization_id   = ohauthcat_organization.acme.id
  type              = "saml"
  name              = "` + conName + `"
  saml_metadata_url = "https://idp.example/meta"
}`)
	}
	patches := func() int {
		n := 0
		for _, c := range f.calls {
			if strings.HasPrefix(c, "PATCH /v1/connections/") {
				n++
			}
		}
		return n
	}
	// forget drops the connection from state without deleting it, so the
	// next step can import it.
	forget := f.config(orgHCL + `
removed {
  from = ohauthcat_connection.imp
  lifecycle {
    destroy = false
  }
}`)
	var before int
	var connID string
	importID := func(*terraform.State) (string, error) { return connID, nil }
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: cfg("Imported"), Check: func(st *terraform.State) error {
				connID = st.RootModule().Resources[name].Primary.ID
				return nil
			}},
			{Config: forget},
			{ResourceName: name, ImportState: true, ImportStatePersist: true, ImportStateIdFunc: importID, Config: cfg("Imported"),
				Check: resource.TestCheckNoResourceAttr(name, "saml_metadata_url")},
			{Config: cfg("Imported"), PreConfig: func() { before = patches() },
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(name, plancheck.ResourceActionUpdate),
					plancheck.ExpectKnownValue(name, tfjsonpath.New("idp_entity_id"), knownvalue.StringExact("https://idp.example/entity")),
					plancheck.ExpectKnownValue(name, tfjsonpath.New("state"), knownvalue.StringExact("draft")),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "saml_metadata_url", "https://idp.example/meta"),
					func(*terraform.State) error {
						if n := patches() - before; n != 0 {
							return fmt.Errorf("adopting apply sent %d PATCH requests, want 0", n)
						}
						return nil
					},
				)},
			{Config: cfg("Imported"), PlanOnly: true},
			// A real change after an import sends only that change.
			{Config: forget},
			{ResourceName: name, ImportState: true, ImportStatePersist: true, ImportStateIdFunc: importID, Config: cfg("Imported")},
			{Config: cfg("Renamed"), Check: func(*terraform.State) error {
				last := f.bodies[len(f.bodies)-1]
				if strings.Contains(last, "saml_metadata_url") || !strings.Contains(last, "Renamed") {
					return fmt.Errorf("update body %s, want only the name", last)
				}
				return nil
			}},
			{Config: cfg("Renamed"), PlanOnly: true},
		},
	})
}

func TestAdoptingOnly(t *testing.T) {
	base := connectionModel{
		ID: types.StringValue("conn_1"), Name: types.StringValue("A"), State: types.StringValue("draft"),
		SAMLMetadataURL: types.StringNull(), SAMLMetadataXML: types.StringNull(),
		SAMLManual: types.ObjectNull(map[string]attr.Type{}), OIDCDiscoveryURL: types.StringNull(),
		OIDCClientID: types.StringNull(), OIDCClientSecret: types.StringNull(),
		RoutingDomains: types.SetNull(types.StringType), ACSURLs: types.ListNull(types.StringType),
		IDPInitiated: types.ObjectNull(idpInitiatedAttrTypes),
	}
	withURL := func(m connectionModel, u string) connectionModel { m.SAMLMetadataURL = types.StringValue(u); return m }
	unknownState := func(m connectionModel) connectionModel { m.State = types.StringUnknown(); return m }
	renamed := func(m connectionModel) connectionModel { m.Name = types.StringValue("B"); return m }
	cases := []struct {
		name        string
		plan, state connectionModel
		want        bool
	}{
		{"null input recorded", withURL(base, "https://x"), base, true},
		{"unknown computed ignored", unknownState(withURL(base, "https://x")), base, true},
		{"nothing changes", base, base, true},
		{"input changed from a known value", withURL(base, "https://y"), withURL(base, "https://x"), false},
		{"another attribute changed", renamed(withURL(base, "https://x")), base, false},
	}
	for _, c := range cases {
		if got := adoptingOnly(c.plan, c.state); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestAdoptedState(t *testing.T) {
	plan := connectionModel{SAMLMetadataURL: types.StringValue("https://p"), OIDCClientID: types.StringValue("cid"),
		SAMLMetadataXML: types.StringNull(), OIDCDiscoveryURL: types.StringNull(), OIDCClientSecret: types.StringValue("s"),
		SAMLManual: types.ObjectNull(map[string]attr.Type{})}
	state := connectionModel{SAMLMetadataURL: types.StringNull(), OIDCClientID: types.StringValue("old"),
		SAMLMetadataXML: types.StringNull(), OIDCDiscoveryURL: types.StringNull(), OIDCClientSecret: types.StringNull(),
		SAMLManual: types.ObjectNull(map[string]attr.Type{})}
	got := adoptedState(plan, state)
	if got.SAMLMetadataURL.ValueString() != "https://p" || got.OIDCClientSecret.ValueString() != "s" {
		t.Errorf("null inputs not filled from the plan: %+v", got)
	}
	if got.OIDCClientID.ValueString() != "old" {
		t.Errorf("known input overwritten: %s", got.OIDCClientID)
	}
	if !got.SAMLMetadataXML.IsNull() {
		t.Errorf("unset input became %s", got.SAMLMetadataXML)
	}
}
