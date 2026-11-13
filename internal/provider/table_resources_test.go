// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

type tableCase struct {
	addr         string
	collection   string
	create       string
	update       string
	createChecks []resource.TestCheckFunc
	updateChecks []resource.TestCheckFunc
	drift        func(object)
	importID     string                               // fixed import ID
	importPair   [2]string                            // or "<a>/<b>" from two attributes
	importAttr   string                               // or one attribute
	ignore       []string                             // ImportStateVerifyIgnore
	after        func(t *testing.T, f *fakeAPI)       // after destroy
	extra        func(f *fakeAPI) []resource.TestStep // extra steps after update
}

func runTableCase(t *testing.T, tc tableCase) {
	t.Helper()
	f := newFakeAPI(t)
	imp := resource.TestStep{ResourceName: tc.addr, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: tc.ignore}
	switch {
	case tc.importID != "":
		imp.ImportStateId = tc.importID
	case tc.importPair[0] != "":
		imp.ImportStateIdFunc = importID(tc.addr, tc.importPair[0], tc.importPair[1])
	case tc.importAttr != "":
		attrName := tc.importAttr
		imp.ImportStateIdFunc = func(s *terraform.State) (string, error) {
			return s.RootModule().Resources[tc.addr].Primary.Attributes[attrName], nil
		}
	}
	steps := []resource.TestStep{
		{Config: f.config(tc.create), Check: resource.ComposeAggregateTestCheckFunc(tc.createChecks...)},
		imp,
	}
	if tc.drift != nil {
		steps = append(steps, driftStep(f.config(tc.create), func() { f.mutate(tc.collection, tc.drift) }))
	}
	if tc.update != "" {
		steps = append(steps, resource.TestStep{Config: f.config(tc.update), Check: resource.ComposeAggregateTestCheckFunc(tc.updateChecks...)})
	}
	if tc.extra != nil {
		steps = append(steps, tc.extra(f)...)
	}
	resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: f.providerFactories(), Steps: steps})
	if tc.after != nil {
		tc.after(t, f)
	}
}

func gone(collection string) func(*testing.T, *fakeAPI) {
	return func(t *testing.T, f *fakeAPI) {
		t.Helper()
		if n := f.count(collection); n != 0 {
			t.Fatalf("destroy left %d objects in %s", n, collection)
		}
	}
}

func kept(collection string) func(*testing.T, *fakeAPI) {
	return func(t *testing.T, f *fakeAPI) {
		t.Helper()
		if n := f.count(collection); n != 1 {
			t.Fatalf("%s: %d objects after destroy, want 1 (removed from state only)", collection, n)
		}
	}
}

const connHCL = orgHCL + `
resource "ohauthcat_connection" "c" {
  organization_id    = ohauthcat_organization.acme.id
  type               = "oidc"
  oidc_discovery_url = "https://idp.example/.well-known/openid-configuration"
  oidc_client_id     = "client"
  oidc_client_secret = "secret"
}
resource "ohauthcat_organization" "beta" {
  name = "Beta"
}
`

func TestOrganizationProfileResource(t *testing.T) {
	const a = "ohauthcat_organization_profile.p"
	runTableCase(t, tableCase{
		addr: a, collection: "org_profiles", importAttr: "organization_id",
		create: orgHCL + `
resource "ohauthcat_organization_profile" "p" {
  organization_id = ohauthcat_organization.acme.id
  slug            = "acme"
  primary_color   = "#112233"
}`,
		update: orgHCL + `
resource "ohauthcat_organization_profile" "p" {
  organization_id = ohauthcat_organization.acme.id
  slug            = "acme-inc"
}`,
		createChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttrPair(a, "id", "ohauthcat_organization.acme", "id"),
			resource.TestCheckResourceAttr(a, "slug", "acme"),
			resource.TestCheckResourceAttr(a, "primary_color", "#112233"),
		},
		updateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(a, "slug", "acme-inc"),
			resource.TestCheckNoResourceAttr(a, "primary_color"),
		},
		drift: func(o object) { o["slug"] = "evil" },
		after: func(t *testing.T, f *fakeAPI) {
			t.Helper()
			for _, o := range f.objs["org_profiles"] {
				if _, ok := o["slug"]; ok {
					t.Fatalf("destroy kept the slug: %v", o)
				}
			}
		},
	})
}

func TestConnectionShareResource(t *testing.T) {
	const a = "ohauthcat_connection_share.s"
	cfg := func(domain string) string {
		return connHCL + `
resource "ohauthcat_connection_share" "s" {
  connection_id   = ohauthcat_connection.c.id
  organization_id = ohauthcat_organization.beta.id
  routing_domains = ["` + domain + `"]
  owner_consent   = true
}`
	}
	runTableCase(t, tableCase{
		addr: a, collection: "shares", importPair: [2]string{"connection_id", "id"}, ignore: []string{"owner_consent"},
		create: cfg("beta.com"), update: cfg("beta.io"),
		createChecks: []resource.TestCheckFunc{
			resource.TestMatchResourceAttr(a, "id", regexp.MustCompile(`^cshr_`)),
			resource.TestCheckResourceAttrPair(a, "organization_id", "ohauthcat_organization.beta", "id"),
			resource.TestCheckResourceAttr(a, "owner_organization_id", "org_owner"),
		},
		updateChecks: []resource.TestCheckFunc{resource.TestCheckResourceAttr(a, "routing_domains.0", "beta.io")},
		// A share revoked out of band is planned for re-creation.
		drift: func(o object) { o["revoked_at"] = "2026-10-29T02:00:00Z" },
		extra: func(_ *fakeAPI) []resource.TestStep {
			return []resource.TestStep{{ResourceName: a, ImportState: true, ImportStateId: "nope", ExpectError: regexp.MustCompile(`Invalid import ID`)}}
		},
	})
}

// owner_consent is never returned: after an import the first apply records it
// instead of replacing (re-sharing) the connection share.
func TestConnectionShareResource_ImportAdoptsConsent(t *testing.T) {
	const a = "ohauthcat_connection_share.s"
	f := newFakeAPI(t)
	cfg := f.config(connHCL + `
resource "ohauthcat_connection_share" "s" {
  connection_id   = ohauthcat_connection.c.id
  organization_id = ohauthcat_organization.beta.id
  routing_domains = ["beta.com"]
  owner_consent   = true
}`)
	var conn, id string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: cfg, Check: func(s *terraformState) error {
				r := s.RootModule().Resources[a].Primary
				conn, id = r.Attributes["connection_id"], r.ID
				return nil
			}},
			{Config: f.config(connHCL + forget(a))},
			{Config: cfg, ResourceName: a, ImportState: true, ImportStatePersist: true,
				ImportStateIdFunc: func(*terraformState) (string, error) { return conn + "/" + id, nil }},
			{Config: cfg, Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(a, "owner_consent", "true"),
				func(s *terraformState) error {
					if s.RootModule().Resources[a].Primary.ID != id {
						return errReplaced
					}
					return nil
				},
			)},
			{Config: cfg, PlanOnly: true},
		},
	})
}

func TestDirectorySourceResource(t *testing.T) {
	const a = "ohauthcat_directory_source.s"
	cfg := func(key string) string {
		return orgHCL + `
resource "ohauthcat_directory" "d" {
  organization_id = ohauthcat_organization.acme.id
  idp             = "rippling_hris"
}
resource "ohauthcat_directory_source" "s" {
  directory_id = ohauthcat_directory.d.id
  credentials  = { api_token = "` + key + `" }
}`
	}
	runTableCase(t, tableCase{
		addr: a, collection: "dir_sources", importAttr: "directory_id", ignore: []string{"credentials"},
		create: cfg("k1"), update: cfg("k2"),
		createChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(a, "kind", "rippling_hris"),
			resource.TestCheckResourceAttr(a, "credentials.api_token", "k1"),
			resource.TestCheckResourceAttr(a, "failures", "0"),
		},
		updateChecks: []resource.TestCheckFunc{resource.TestCheckResourceAttr(a, "credentials.api_token", "k2")},
	})
}

func TestDirectorySourceWriteOnlyCredentials(t *testing.T) {
	const a = "ohauthcat_directory_source.s"
	f := newFakeAPI(t)
	cfg := func(key string, version, interval int) string {
		return f.config(orgHCL + fmt.Sprintf(`
resource "ohauthcat_directory" "d" {
  organization_id = ohauthcat_organization.acme.id
  idp             = "hibob"
}
resource "ohauthcat_directory_source" "s" {
  directory_id           = ohauthcat_directory.d.id
  credentials_wo         = { service_user_id = "svc", token = %q }
  credentials_wo_version = %d
  sync_interval_minutes  = %d
}`, key, version, interval))
	}
	sent := func(token string, interval int) resource.TestCheckFunc {
		return func(*terraform.State) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			want := fmt.Sprintf(`"token":%q`, token)
			for _, b := range f.bodies {
				if strings.Contains(b, want) && strings.Contains(b, fmt.Sprintf(`"sync_interval_minutes":%d`, interval)) {
					if strings.Contains(b, "credentials_wo") {
						return fmt.Errorf("terraform-only attribute sent: %s", b)
					}
					return nil
				}
			}
			return fmt.Errorf("no request carried token %s and interval %d", token, interval)
		}
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: cfg("t1", 1, 60), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckNoResourceAttr(a, "credentials_wo.%"),
				resource.TestCheckNoResourceAttr(a, "credentials.%"),
				resource.TestCheckResourceAttr(a, "credentials_wo_version", "1"),
				resource.TestCheckResourceAttr(a, "sync_interval_minutes", "60"),
				sent("t1", 60),
			)},
			// A new version re-sends the write-only credentials.
			{Config: cfg("t2", 2, 30), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(a, "sync_interval_minutes", "30"),
				sent("t2", 30),
			)},
			{Config: cfg("t2", 2, 4), ExpectError: regexp.MustCompile(`must be between 5 and 1440`)},
			{Config: f.config(orgHCL + `
resource "ohauthcat_directory" "d" {
  organization_id = ohauthcat_organization.acme.id
  idp             = "hibob"
}
resource "ohauthcat_directory_source" "s" {
  directory_id   = ohauthcat_directory.d.id
  credentials    = { token = "a" }
  credentials_wo = { token = "b" }
}`), PlanOnly: true, ExpectError: regexp.MustCompile(`set at most one of credentials, credentials_wo`)},
			// Plan-time validation must leave a valid configuration to destroy.
			{Config: cfg("t2", 2, 30)},
		},
	})
}

func TestDirectoryAcceptsNewSourceProviders(t *testing.T) {
	for _, p := range []string{"sftp_csv", "workday", "hibob", "personio", "gusto"} {
		if !slices.Contains(directoryProviders, p) {
			t.Fatalf("%s missing from directory providers", p)
		}
	}
}

func TestDirectorySourceSSHKeyResource(t *testing.T) {
	const a = "ohauthcat_directory_source_ssh_key.k"
	f := newFakeAPI(t)
	cfg := f.config(orgHCL + `
resource "ohauthcat_directory" "d" {
  organization_id = ohauthcat_organization.acme.id
  idp             = "sftp_csv"
}
resource "ohauthcat_directory_source_ssh_key" "k" {
  directory_id = ohauthcat_directory.d.id
}`)
	var first string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: cfg, Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrPair(a, "id", "ohauthcat_directory.d", "id"),
				resource.TestMatchResourceAttr(a, "public_key", regexp.MustCompile(`^ssh-ed25519 AAAAkey\d+ ohauthcat$`)),
				resource.TestMatchResourceAttr(a, "fingerprint", regexp.MustCompile(`^SHA256:fp\d+$`)),
				resource.TestCheckResourceAttr(a, "created_at", "2026-10-30T00:00:00Z"),
				func(s *terraform.State) error {
					first = s.RootModule().Resources[a].Primary.Attributes["fingerprint"]
					return nil
				},
			)},
			{ResourceName: a, ImportState: true, ImportStateVerify: true, ImportStateIdFunc: func(s *terraform.State) (string, error) {
				return s.RootModule().Resources[a].Primary.Attributes["directory_id"], nil
			}},
			// Replacing the resource rotates the key.
			{Config: cfg, ResourceName: a, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(a, plancheck.ResourceActionReplace)}}, Check: func(s *terraform.State) error {
				if got := s.RootModule().Resources[a].Primary.Attributes["fingerprint"]; got == first {
					return fmt.Errorf("fingerprint %s did not change after replace", got)
				}
				return nil
			}, Taint: []string{a}},
		},
	})
	if n := f.count("ssh_keys"); n != 1 {
		t.Fatalf("ssh key removed on destroy: %d left", n)
	}
}

func TestEnvironmentSettingsResource(t *testing.T) {
	const a = "ohauthcat_environment_settings.e"
	runTableCase(t, tableCase{
		addr: a, collection: "environment", importID: "environment",
		create: `
resource "ohauthcat_environment_settings" "e" {
  consent_screen_default = "off"
  disabled_notices       = ["cert_expiry"]
  support_email          = "help@acme.com"
  portal_embed_origins   = ["https://app.acme.com"]
}`,
		update: `
resource "ohauthcat_environment_settings" "e" {
  consent_screen_default = "on"
  portal_success_urls    = { sso = "https://app.acme.com/done" }
  portal_embed_origins   = []
}`,
		createChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(a, "id", "environment"),
			resource.TestCheckResourceAttr(a, "consent_screen_default", "off"),
			resource.TestCheckResourceAttr(a, "sign_in_failed_events", "false"),
			resource.TestCheckResourceAttr(a, "disabled_notices.#", "1"),
			resource.TestCheckTypeSetElemAttr(a, "portal_embed_origins.*", "https://app.acme.com"),
		},
		updateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(a, "portal_success_urls.sso", "https://app.acme.com/done"),
			resource.TestCheckNoResourceAttr(a, "support_email"),
			resource.TestCheckResourceAttr(a, "portal_embed_origins.#", "0"),
		},
		drift: func(o object) { o["consent_screen_default"] = "on" },
		after: kept("environment"),
		extra: func(_ *fakeAPI) []resource.TestStep {
			return []resource.TestStep{{ResourceName: a, ImportState: true, ImportStateId: "env_x", ExpectError: regexp.MustCompile(`Invalid import ID`)}}
		},
	})
}

func TestAuthorizationPermissionAndRoleResources(t *testing.T) {
	const a = "ohauthcat_authorization_role.r"
	cfg := func(perms, desc string) string {
		return `
resource "ohauthcat_authorization_permission" "read" {
  slug        = "invoices:read"
  name        = "Read invoices"
  description = "` + desc + `"
}
resource "ohauthcat_authorization_role" "r" {
  slug        = "billing"
  name        = "Billing"
  permissions = ` + perms + `
}`
	}
	runTableCase(t, tableCase{
		addr: a, collection: "roles",
		create: cfg(`[ohauthcat_authorization_permission.read.slug]`, "Lets a member read invoices"),
		update: cfg(`[]`, "Read"),
		createChecks: []resource.TestCheckFunc{
			resource.TestMatchResourceAttr(a, "id", regexp.MustCompile(`^role_`)),
			resource.TestCheckResourceAttr(a, "permissions.0", "invoices:read"),
			resource.TestCheckResourceAttr(a, "priority", "0"),
			resource.TestCheckNoResourceAttr(a, "organization_id"),
		},
		updateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(a, "permissions.#", "0"),
			resource.TestCheckResourceAttr("ohauthcat_authorization_permission.read", "description", "Read"),
		},
		drift: func(o object) { o["permissions"] = []any{"invoices:write"} },
		after: func(t *testing.T, f *fakeAPI) {
			t.Helper()
			gone("roles")(t, f)
			gone("permissions")(t, f)
		},
	})
}

func TestM2MClientResource(t *testing.T) {
	const a = "ohauthcat_m2m_client.m"
	cfg := func(name string) string {
		return `
resource "ohauthcat_m2m_client" "m" {
  name      = "` + name + `"
  audiences = ["https://api.acme.com"]
  scopes    = ["read"]
}`
	}
	runTableCase(t, tableCase{
		addr: a, collection: "m2m", ignore: []string{"client_secret"},
		create: cfg("worker"), update: cfg("worker-2"),
		createChecks: []resource.TestCheckFunc{
			resource.TestMatchResourceAttr(a, "client_secret", regexp.MustCompile(`^secret_m2m_`)),
			resource.TestCheckResourceAttr(a, "auth_method", "client_secret"),
			resource.TestCheckResourceAttr(a, "access_token_seconds", "3600"),
		},
		updateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(a, "name", "worker-2"),
			resource.TestMatchResourceAttr(a, "client_secret", regexp.MustCompile(`^secret_m2m_`)),
		},
		drift: func(o object) { o["audiences"] = []any{"https://evil"} },
		after: gone("m2m"),
	})
}

func TestOAuthScopeResourceAndClient(t *testing.T) {
	const a = "ohauthcat_oauth_client.c"
	cfg := func(desc, name string) string {
		logout := `  post_logout_redirect_uris = ["https://app.acme.com/bye"]`
		if name == "Acme" {
			logout = ""
		}
		return `
resource "ohauthcat_oauth_scope" "s" {
  name        = "invoices:read"
  description = "` + desc + `"
}
resource "ohauthcat_oauth_resource" "api" {
  identifier = "https://api.acme.com"
  name       = "Acme API"
  kind       = "api"
  scopes     = [ohauthcat_oauth_scope.s.name]
}
resource "ohauthcat_oauth_client" "c" {
  name          = "` + name + `"
  type          = "confidential"
  grant_types   = ["authorization_code", "refresh_token"]
  redirect_uris = ["https://app.acme.com/cb"]
  scopes        = [ohauthcat_oauth_scope.s.name]
` + logout + `
}`
	}
	runTableCase(t, tableCase{
		addr: a, collection: "oauth_clients", ignore: []string{"client_secret"},
		create: cfg("Read invoices", "Acme app"), update: cfg("Read all invoices", "Acme"),
		createChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("ohauthcat_oauth_scope.s", "id", "invoices:read"),
			resource.TestCheckResourceAttr("ohauthcat_oauth_resource.api", "issuer", "https://auth.ohauthcat.test"),
			resource.TestCheckResourceAttrSet(a, "client_secret"),
			resource.TestCheckResourceAttr(a, "registration", "managed"),
			resource.TestCheckNoResourceAttr(a, "consent_text"),
			resource.TestCheckTypeSetElemAttr(a, "post_logout_redirect_uris.*", "https://app.acme.com/bye"),
		},
		updateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("ohauthcat_oauth_scope.s", "description", "Read all invoices"),
			resource.TestCheckResourceAttr(a, "name", "Acme"),
			resource.TestCheckNoResourceAttr(a, "post_logout_redirect_uris.#"),
		},
		drift: func(o object) { o["redirect_uris"] = []any{"https://evil/cb"} },
		extra: func(f *fakeAPI) []resource.TestStep {
			return []resource.TestStep{
				{ResourceName: "ohauthcat_oauth_scope.s", ImportState: true, ImportStateId: "invoices:read", ImportStateVerify: true},
				driftStep(f.config(cfg("Read all invoices", "Acme")), func() {
					f.mu.Lock()
					defer f.mu.Unlock()
					delete(f.objs["scopes"], "invoices:read")
				}),
			}
		},
		after: func(t *testing.T, f *fakeAPI) {
			t.Helper()
			gone("oauth_clients")(t, f)
			gone("resources")(t, f)
		},
	})
}

func TestSignInHookResource(t *testing.T) {
	const a = "ohauthcat_sign_in_hook.h"
	cfg := func(timeout string) string {
		return `
resource "ohauthcat_sign_in_hook" "h" {
  point      = "pre_profile_issue"
  url        = "https://hooks.acme.com/sign-in"
  timeout_ms = ` + timeout + `
}`
	}
	runTableCase(t, tableCase{
		addr: a, collection: "hooks", ignore: []string{"secret"},
		create: cfg("1500"), update: cfg("3000"),
		createChecks: []resource.TestCheckFunc{
			resource.TestMatchResourceAttr(a, "secret", regexp.MustCompile(`^secret_hook_`)),
			resource.TestCheckResourceAttr(a, "fail_mode", "closed"),
			resource.TestCheckResourceAttr(a, "enabled", "true"),
		},
		updateChecks: []resource.TestCheckFunc{resource.TestCheckResourceAttr(a, "timeout_ms", "3000")},
		drift:        func(o object) { o["url"] = "https://evil" },
		after:        gone("hooks"),
	})
}

func TestSignInRiskPolicyResource(t *testing.T) {
	const a = "ohauthcat_sign_in_risk_policy.r"
	runTableCase(t, tableCase{
		addr: a, collection: "risk", importID: "sign_in_risk_policy",
		create: `
resource "ohauthcat_sign_in_risk_policy" "r" {
  min_score = 70
  action    = "step_up"
  reasons   = ["impossible_travel"]
}`,
		update: `
resource "ohauthcat_sign_in_risk_policy" "r" {
  min_score = 90
  action    = "deny"
}`,
		createChecks: []resource.TestCheckFunc{resource.TestCheckResourceAttr(a, "reasons.#", "1")},
		updateChecks: []resource.TestCheckFunc{resource.TestCheckResourceAttr(a, "action", "deny")},
		drift:        func(o object) { o["min_score"] = 1 },
		after:        gone("risk"),
	})
}

func TestBotProtectionResource(t *testing.T) {
	const a = "ohauthcat_bot_protection.b"
	runTableCase(t, tableCase{
		addr: a, collection: "bot", importID: "bot_protection", ignore: []string{"turnstile_secret"},
		create: `
resource "ohauthcat_bot_protection" "b" {
  captcha_mode       = "adaptive"
  captcha_provider   = "own"
  turnstile_site_key = "0x4AAA"
  turnstile_secret   = "0x4BBB"
  device_tracking    = true
  new_device_email   = false
  rules              = jsonencode([{ action = "block", match = { country = ["XX"] } }])
}`,
		update: `
resource "ohauthcat_bot_protection" "b" {
  captcha_mode     = "always"
  captcha_provider = "managed"
  device_tracking  = true
  new_device_email = true
}`,
		createChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(a, "turnstile_secret_set", "true"),
			resource.TestCheckResourceAttr(a, "turnstile_secret", "0x4BBB"),
		},
		updateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(a, "turnstile_secret_set", "false"),
			resource.TestCheckNoResourceAttr(a, "rules"),
		},
		drift: func(o object) { o["captcha_mode"] = "off" },
		after: kept("bot"),
	})
}

func TestFeatureFlagResource(t *testing.T) {
	const a = "ohauthcat_feature_flag.f"
	cfg := func(enabled string) string {
		return `
resource "ohauthcat_feature_flag" "f" {
  key     = "new-checkout"
  name    = "New checkout"
  kind    = "boolean"
  enabled = ` + enabled + `
}`
	}
	runTableCase(t, tableCase{
		addr: a, collection: "flags",
		create: cfg("false"), update: cfg("true"),
		createChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(a, "revision", "1"),
			resource.TestCheckResourceAttr(a, "off_variant", "off"),
			resource.TestCheckResourceAttrSet(a, "variants"),
		},
		updateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(a, "enabled", "true"),
			resource.TestCheckResourceAttr(a, "revision", "2"),
		},
		drift: func(o object) { o["name"] = "Old" },
		after: gone("flags"),
	})
}

func TestAuditLogSchemaResource(t *testing.T) {
	const a = "ohauthcat_audit_log_schema.s"
	cfg := func(target string) string {
		return `
resource "ohauthcat_audit_log_schema" "s" {
  action  = "invoice.paid"
  targets = jsonencode([{ type = "` + target + `" }])
}`
	}
	runTableCase(t, tableCase{
		addr: a, collection: "audit_schemas", importID: "invoice.paid",
		create: cfg("invoice"), update: cfg("payment"),
		createChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(a, "id", "invoice.paid"),
			resource.TestCheckResourceAttr(a, "version", "1"),
		},
		updateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(a, "version", "2"),
			resource.TestCheckResourceAttr(a, "created_at", "2026-10-29T00:00:02Z"),
			resource.TestCheckResourceAttr(a, "targets", `[{"type":"payment"}]`),
		},
		drift: func(o object) { o["targets"] = []any{object{"type": "x"}} },
		after: kept("audit_schemas"),
	})
}

func TestTrustedTokenIssuerResource(t *testing.T) {
	const a = "ohauthcat_trusted_token_issuer.i"
	cfg := func(aud string) string {
		return `
resource "ohauthcat_trusted_token_issuer" "i" {
  issuer     = "https://idp.acme.com"
  jwks_url   = "https://idp.acme.com/jwks"
  audiences  = ["` + aud + `"]
  algorithms = ["RS256"]
}`
	}
	runTableCase(t, tableCase{
		addr: a, collection: "issuers",
		create: cfg("api"), update: cfg("api2"),
		createChecks: []resource.TestCheckFunc{
			resource.TestMatchResourceAttr(a, "id", regexp.MustCompile(`^tiss_`)),
			resource.TestCheckResourceAttr(a, "skew_seconds", "60"),
			resource.TestCheckResourceAttr(a, "claim_mapping", `{"email":"email"}`),
		},
		updateChecks: []resource.TestCheckFunc{resource.TestCheckResourceAttr(a, "audiences.0", "api2")},
		drift:        func(o object) { o["jwks_url"] = "https://evil/jwks" },
		after:        gone("issuers"),
	})
}

func TestEncryptionKeyResource(t *testing.T) {
	const a = "ohauthcat_encryption_key.k"
	runTableCase(t, tableCase{
		addr: a, collection: "keys",
		create: `
resource "ohauthcat_encryption_key" "k" {
  key_arn = "arn:aws:kms:ap-south-1:111122223333:key/abcd"
}`,
		createChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(a, "state", "active"),
			resource.TestCheckResourceAttr(a, "version", "1"),
		},
		after: kept("keys"),
	})
}

func TestOrganizationAPIKeyResource(t *testing.T) {
	const a = "ohauthcat_organization_api_key.k"
	cfg := func(name string) string {
		return orgHCL + `
resource "ohauthcat_organization_api_key" "k" {
  organization_id = ohauthcat_organization.acme.id
  name            = "` + name + `"
  scopes          = ["users:read"]
}`
	}
	var first string
	runTableCase(t, tableCase{
		addr: a, collection: "org_keys", importPair: [2]string{"organization_id", "id"}, ignore: []string{"secret"},
		create: cfg("ci"), update: cfg("ci-rolled"),
		createChecks: []resource.TestCheckFunc{
			resource.TestMatchResourceAttr(a, "id", regexp.MustCompile(`^key_`)),
			resource.TestMatchResourceAttr(a, "secret", regexp.MustCompile(`^secret_key_`)),
			resource.TestCheckResourceAttr(a, "prefix", "sk_test_org"),
			func(s *terraform.State) error { first = s.RootModule().Resources[a].Primary.ID; return nil },
		},
		updateChecks: []resource.TestCheckFunc{
			func(s *terraform.State) error {
				if s.RootModule().Resources[a].Primary.ID == first {
					return errReplaced
				}
				return nil
			},
			resource.TestMatchResourceAttr(a, "secret", regexp.MustCompile(`^secret_key_`)),
		},
		// A key revoked out of band is planned for re-creation.
		drift: func(o object) { o["revoked_at"] = "2026-10-30T01:00:00Z" },
		after: func(t *testing.T, f *fakeAPI) {
			t.Helper()
			for id, o := range f.objs["org_keys"] {
				if o["revoked_at"] == nil {
					t.Fatalf("key %s was not revoked", id)
				}
			}
		},
	})
}

func TestOrganizationAllowedIntentsResource(t *testing.T) {
	const a = "ohauthcat_organization_allowed_intents.i"
	cfg := func(intents string) string {
		return orgHCL + `
resource "ohauthcat_organization_allowed_intents" "i" {
  organization_id = ohauthcat_organization.acme.id
  allowed_intents = ` + intents + `
}
data "ohauthcat_organization_allowed_intents" "i" {
  organization_id = ohauthcat_organization_allowed_intents.i.organization_id
}`
	}
	runTableCase(t, tableCase{
		addr: a, collection: "org_intents", importAttr: "organization_id",
		create: cfg(`["sso", "audit_logs"]`), update: cfg(`["dsync"]`),
		createChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(a, "allowed_intents.#", "2"),
			resource.TestCheckResourceAttr("data.ohauthcat_organization_allowed_intents.i", "allowed_intents.#", "2"),
		},
		updateChecks: []resource.TestCheckFunc{resource.TestCheckResourceAttr(a, "allowed_intents.0", "dsync")},
		drift:        func(o object) { o["allowed_intents"] = []any{"sso", "dsync", "migration"} },
		after:        kept("org_intents"),
	})
	f := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps:                    []resource.TestStep{{Config: f.config(cfg(`["nope"]`)), ExpectError: regexp.MustCompile(`Invalid set member`)}},
	})
}

func TestSSFStreamResource(t *testing.T) {
	const a = "ohauthcat_ssf_stream.s"
	cfg := func(status string) string {
		return `
resource "ohauthcat_ssf_stream" "s" {
  delivery_method      = "push"
  endpoint_url         = "https://receiver.example/ssf"
  authorization_header = "Bearer abc"
  events_requested     = ["https://schemas.openid.net/secevent/caep/event-type/session-revoked"]
  status               = "` + status + `"
}
data "ohauthcat_ssf_stream" "s" {
  id = ohauthcat_ssf_stream.s.id
}`
	}
	runTableCase(t, tableCase{
		addr: a, collection: "ssf", ignore: []string{"endpoint_url", "authorization_header"},
		create: cfg("enabled"), update: cfg("paused"),
		createChecks: []resource.TestCheckFunc{
			resource.TestMatchResourceAttr(a, "id", regexp.MustCompile(`^ssf_`)),
			resource.TestCheckResourceAttr(a, "delivery_url", "https://receiver.example/ssf"),
			resource.TestCheckResourceAttr(a, "has_authorization_header", "true"),
			resource.TestCheckResourceAttr(a, "audience", "https://receiver.example"),
			resource.TestCheckNoResourceAttr("data.ohauthcat_ssf_stream.s", "authorization_header"),
		},
		updateChecks: []resource.TestCheckFunc{resource.TestCheckResourceAttr(a, "status", "paused")},
		drift:        func(o object) { o["status"] = "disabled" },
		after:        gone("ssf"),
	})
}

func TestUserManagementSettingsResource(t *testing.T) {
	const a = "ohauthcat_user_management_settings.u"
	const body = `
  password_min_length      = 12
  password_history         = 5
  password_check_breached  = true
  bind_browser             = true
  mfa_policy               = "required"
  linking_rule             = "never"
  session_absolute_seconds = 86400
  session_idle_seconds     = 3600`
	runTableCase(t, tableCase{
		addr: a, collection: "um_settings", importID: "user_management_settings",
		create: `
resource "ohauthcat_user_management_settings" "u" {
  methods            = ["password", "passkey"]` + body + `
  app_name           = "Acme"
  require_name       = true
  native_app_origins = ["ios:ABCDE12345.com.acme.app", "android:apk-key-hash:` + testAPKHash + `"]
  android_apps = [{
    package_name = "com.acme.app"
    apk_key_hash = "` + testAPKHash + `"
  }]
}`,
		update: `
resource "ohauthcat_user_management_settings" "u" {
  methods = ["magic_code"]` + body + `
}`,
		createChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(a, "id", "user_management_settings"),
			resource.TestCheckResourceAttr(a, "methods.#", "2"),
			resource.TestCheckResourceAttr(a, "require_name", "true"),
			resource.TestCheckResourceAttr(a, "app_name", "Acme"),
			resource.TestCheckTypeSetElemAttr(a, "native_app_origins.*", "ios:ABCDE12345.com.acme.app"),
			resource.TestCheckResourceAttr(a, "android_apps.#", "1"),
			resource.TestCheckTypeSetElemNestedAttrs(a, "android_apps.*", map[string]string{"package_name": "com.acme.app", "apk_key_hash": testAPKHash}),
		},
		updateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(a, "methods.#", "1"),
			resource.TestCheckResourceAttr(a, "require_name", "true"),
			resource.TestCheckNoResourceAttr(a, "app_name"),
			resource.TestCheckResourceAttr(a, "native_app_origins.#", "0"),
			resource.TestCheckNoResourceAttr(a, "android_apps.#"),
		},
		drift: func(o object) { o["mfa_policy"] = "off" },
		after: kept("um_settings"),
	})
}

func TestUserManagementSettingsRejectsBadEnum(t *testing.T) {
	f := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{{Config: f.config(`
resource "ohauthcat_user_management_settings" "u" {
  methods                  = ["fingerprint"]
  password_min_length      = 12
  password_history         = 0
  password_check_breached  = true
  bind_browser             = false
  mfa_policy               = "sometimes"
  linking_rule             = "never"
  session_absolute_seconds = 86400
  session_idle_seconds     = 3600
}`), ExpectError: regexp.MustCompile(`(?s)Invalid (set member|value)`)}},
	})
}

const testAPKHash = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func TestUserManagementSettingsRejectsBadAndroidApps(t *testing.T) {
	cfg := func(origins, pkg, hash string) string {
		return `
resource "ohauthcat_user_management_settings" "u" {
  methods                  = ["passkey"]
  password_min_length      = 12
  password_history         = 0
  password_check_breached  = true
  bind_browser             = false
  mfa_policy               = "optional"
  linking_rule             = "never"
  session_absolute_seconds = 86400
  session_idle_seconds     = 3600
  native_app_origins       = [` + origins + `]
  android_apps = [{
    package_name = "` + pkg + `"
    apk_key_hash = "` + hash + `"
  }]
}`
	}
	listed := `"android:apk-key-hash:` + testAPKHash + `"`
	for name, tc := range map[string]struct{ cfg, want string }{
		"package":  {cfg(listed, "acme", testAPKHash), `not an Android application ID`},
		"hash":     {cfg(listed, "com.acme.app", "short"), `43 characters`},
		"unlisted": {cfg(`"ios:ABCDE12345.com.acme.app"`, "com.acme.app", testAPKHash), `native_app_origins for com.acme.app`},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeAPI(t)
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: f.providerFactories(),
				Steps:                    []resource.TestStep{{Config: f.config(tc.cfg), ExpectError: regexp.MustCompile(regexp.QuoteMeta(tc.want))}},
			})
		})
	}
}

// requests returns the "METHOD path" calls and bodies sent to path.
func (f *fakeAPI) requests(path string) (methods, bodies []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, call := range f.calls {
		if strings.HasSuffix(call, " "+path) {
			methods = append(methods, strings.SplitN(call, " ", 2)[0])
			bodies = append(bodies, f.bodies[i])
		}
	}
	return methods, bodies
}

func lastSourceRequest(f *fakeAPI, method, body string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		var path string
		f.mu.Lock()
		for key := range f.objs["dir_sources"] {
			path = "/v1/directories/" + key + "/source"
		}
		f.mu.Unlock()
		methods, bodies := f.requests(path)
		for i := len(methods) - 1; i >= 0; i-- {
			if methods[i] == http.MethodGet {
				continue
			}
			if methods[i] != method || bodies[i] != body {
				return fmt.Errorf("last write %s %s, want %s %s", methods[i], bodies[i], method, body)
			}
			return nil
		}
		return fmt.Errorf("no write to %s", path)
	}
}

func TestDirectorySourceIntervalChangeUsesPatch(t *testing.T) {
	f := newFakeAPI(t)
	cfg := func(interval int) string {
		return f.config(orgHCL + fmt.Sprintf(`
resource "ohauthcat_directory" "d" {
  organization_id = ohauthcat_organization.acme.id
  idp             = "rippling_hris"
}
resource "ohauthcat_directory_source" "s" {
  directory_id          = ohauthcat_directory.d.id
  credentials           = { api_token = "k1" }
  sync_interval_minutes = %d
}`, interval))
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: cfg(60), Check: lastSourceRequest(f, http.MethodPut, `{"credentials":{"api_token":"k1"},"sync_interval_minutes":60}`)},
			{Config: cfg(30), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("ohauthcat_directory_source.s", "sync_interval_minutes", "30"),
				resource.TestCheckResourceAttr("ohauthcat_directory_source.s", "credentials.api_token", "k1"),
				lastSourceRequest(f, http.MethodPatch, `{"sync_interval_minutes":30}`),
			)},
		},
	})
}

func TestDirectorySourceIntervalOnlyMode(t *testing.T) {
	f := newFakeAPI(t)
	cfg := func(interval string) string {
		return f.config(orgHCL + `
resource "ohauthcat_directory" "d" {
  organization_id = ohauthcat_organization.acme.id
  idp             = "gusto"
}
resource "ohauthcat_directory_source" "s" {
  directory_id = ohauthcat_directory.d.id
  ` + interval + `
}`)
	}
	const a = "ohauthcat_directory_source.s"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: cfg(""), ExpectError: regexp.MustCompile(`sync_interval_minutes alone`)},
			{Config: cfg("sync_interval_minutes = 120"), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(a, "sync_interval_minutes", "120"),
				resource.TestCheckNoResourceAttr(a, "credentials.%"),
				lastSourceRequest(f, http.MethodPatch, `{"sync_interval_minutes":120}`),
			)},
			{Config: cfg("sync_interval_minutes = 45"), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(a, "sync_interval_minutes", "45"),
				lastSourceRequest(f, http.MethodPatch, `{"sync_interval_minutes":45}`),
				func(*terraform.State) error {
					f.mu.Lock()
					defer f.mu.Unlock()
					for _, b := range f.bodies {
						if strings.Contains(b, "credentials") {
							return fmt.Errorf("credentials sent in interval-only mode: %s", b)
						}
					}
					return nil
				},
			)},
		},
	})
}

func TestOrganizationUserManagementSettingsResource(t *testing.T) {
	const a = "ohauthcat_organization_user_management_settings.s"
	runTableCase(t, tableCase{
		addr: a, collection: "org_um", importAttr: "organization_id",
		create: orgHCL + `
resource "ohauthcat_organization_user_management_settings" "s" {
  organization_id = ohauthcat_organization.acme.id
  sso_required    = true
  methods         = ["sso", "passkey"]
}`,
		update: orgHCL + `
resource "ohauthcat_organization_user_management_settings" "s" {
  organization_id = ohauthcat_organization.acme.id
  sso_required    = false
  mfa_required    = true
}`,
		createChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttrPair(a, "id", "ohauthcat_organization.acme", "id"),
			resource.TestCheckResourceAttr(a, "sso_required", "true"),
			resource.TestCheckResourceAttr(a, "mfa_required", "false"),
			resource.TestCheckResourceAttr(a, "methods.#", "2"),
		},
		updateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(a, "sso_required", "false"),
			resource.TestCheckResourceAttr(a, "mfa_required", "true"),
			resource.TestCheckNoResourceAttr(a, "methods.#"),
		},
		drift: func(o object) { o["sso_required"] = false },
		after: func(t *testing.T, f *fakeAPI) {
			t.Helper()
			if len(f.objs["org_um"]) != 0 {
				t.Fatalf("destroy kept the overrides: %v", f.objs["org_um"])
			}
		},
	})
}

func TestVersionCreatedAtIsNotStable(t *testing.T) {
	f := versionCreatedAt()
	if f.name != "created_at" || f.mode != mComputed {
		t.Fatalf("got %+v", f)
	}
	if f.stable {
		t.Error("a per-version creation time must not keep the prior value on update")
	}
	if !createdAt().stable {
		t.Error("createdAt must stay stable for objects that are not versioned")
	}
	for _, fld := range auditLogSchemaSpec.fields {
		if fld.name == "created_at" && fld.stable {
			t.Error("audit_log_schema created_at is marked stable")
		}
	}
}

func TestCheckAuditActor(t *testing.T) {
	cases := []struct {
		name    string
		actor   attr.Value
		wantErr string
	}{
		{"unset", types.StringNull(), ""},
		{"unknown", types.StringUnknown(), ""},
		{"metadata only", types.StringValue(`{"metadata":{"type":"object"}}`), ""},
		{"empty object", types.StringValue(`{}`), ""},
		{"other key", types.StringValue(`{"type":"object"}`), `only the metadata key, got "type"`},
		{"not an object", types.StringValue(`[1]`), "must be a JSON object"},
	}
	for _, c := range cases {
		err := checkAuditActor(map[string]attr.Value{"actor": c.actor})
		switch {
		case c.wantErr == "" && err != nil:
			t.Errorf("%s: unexpected error %v", c.name, err)
		case c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)):
			t.Errorf("%s: got %v, want %q", c.name, err, c.wantErr)
		}
	}
}

// TestAuditLogSchemaBadActorFailsAtPlan proves the actor check runs while
// planning, before any request reaches the API.
func TestAuditLogSchemaBadActorFailsAtPlan(t *testing.T) {
	f := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{{
			Config: f.config(`
resource "ohauthcat_audit_log_schema" "s" {
  action  = "invoice.paid"
  actor   = jsonencode({ type = "object" })
  targets = jsonencode([{ type = "invoice" }])
}`),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`actor supports only the metadata key`),
		}},
	})
	if n := len(f.calls); n > 1 { // at most the provider's key check
		t.Fatalf("plan sent %d requests: %v", n, f.calls)
	}
}

func TestCheckAuditTargets(t *testing.T) {
	for _, tc := range []struct {
		targets string
		wantErr string
	}{
		{`[{"type":"invoice"}]`, ""},
		{`[{"type":"invoice","metadata":{"type":"object"}}]`, ""},
		{`[{"type":"invoice","id":"x"}]`, `targets[0] supports only the type and metadata keys, got "id"`},
		{`{"type":"invoice"}`, "targets must be a JSON array of objects"},
	} {
		err := checkAuditTargets(map[string]attr.Value{"targets": types.StringValue(tc.targets)})
		if tc.wantErr == "" && err != nil {
			t.Errorf("%s: unexpected error %v", tc.targets, err)
		}
		if tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
			t.Errorf("%s: got %v, want %q", tc.targets, err, tc.wantErr)
		}
	}
	if err := checkAuditTargets(map[string]attr.Value{"targets": types.StringNull()}); err != nil {
		t.Errorf("unset targets: %v", err)
	}
}

func TestValidateKnown(t *testing.T) {
	ctx := context.Background()
	spec := tableSpec{
		atMostOne:  [][]string{{"a", "b"}},
		exactlyOne: [][]string{{"c", "d"}},
		check: func(v map[string]attr.Value) error {
			if strAttr(v, "c") == "bad" {
				return fmt.Errorf("c is bad")
			}
			return nil
		},
	}
	s := types.StringValue
	null, unknown := types.StringNull(), types.StringUnknown()
	cases := []struct {
		name    string
		vals    map[string]attr.Value
		wantErr string
	}{
		{"valid", map[string]attr.Value{"a": s("x"), "b": null, "c": s("ok"), "d": null}, ""},
		{"two of at most one", map[string]attr.Value{"a": s("x"), "b": s("y"), "c": s("ok"), "d": null}, "at most one of a, b"},
		{"none of exactly one", map[string]attr.Value{"a": null, "b": null, "c": null, "d": null}, "exactly one of c, d"},
		{"check fails", map[string]attr.Value{"a": null, "b": null, "c": s("bad"), "d": null}, "c is bad"},
		{"unknown group member skips the group", map[string]attr.Value{"a": s("x"), "b": unknown, "c": s("ok"), "d": null}, ""},
		{"unknown value skips the check", map[string]attr.Value{"a": unknown, "b": null, "c": s("bad"), "d": null}, ""},
	}
	for _, c := range cases {
		err := spec.validateKnown(ctx, c.vals)
		switch {
		case c.wantErr == "" && err != nil:
			t.Errorf("%s: unexpected error %v", c.name, err)
		case c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)):
			t.Errorf("%s: got %v, want %q", c.name, err, c.wantErr)
		}
	}
	nested := types.ListValueMust(types.StringType, []attr.Value{unknown})
	if allKnown(ctx, map[string]attr.Value{"l": nested}, nil) {
		t.Error("a list with an unknown element counted as known")
	}
}

// BambooHR connects only by OAuth, so the provider must not document API key
// credentials for it.
func TestDirectorySourceDocsOmitBambooHRAPIKey(t *testing.T) {
	if strings.Contains(sourceCredentialKeys, "bamboohr") {
		t.Fatalf("credential keys still list bamboohr: %s", sourceCredentialKeys)
	}
	if !strings.Contains(directorySourceSpec.desc, "BambooHR and Google Workspace connect only this way") {
		t.Fatal("description does not say BambooHR connects only by OAuth")
	}
}

// Google Workspace connects only by OAuth, so no key credentials are documented.
func TestDirectorySourceDocsOmitGoogleKeys(t *testing.T) {
	for _, key := range []string{"google_admin_sdk", "service_account_json", "admin_email", "customer_id"} {
		if strings.Contains(sourceCredentialKeys, key) {
			t.Fatalf("credential keys still list %s: %s", key, sourceCredentialKeys)
		}
	}
	if !strings.Contains(directorySourceSpec.desc, "BambooHR and Google Workspace connect only this way") {
		t.Fatal("description does not say Google Workspace connects only by OAuth")
	}
}

// The SCIM google provider is accepted and documented as the beta, with
// Connect Google named as the recommended source.
func TestDirectoryGoogleSCIMBeta(t *testing.T) {
	if !slices.Contains(directoryProviders, "google") {
		t.Fatal("google must be a valid directory provider")
	}
	r := newDirectoryResource()
	var resp fwresource.SchemaResponse
	r.Schema(context.Background(), fwresource.SchemaRequest{}, &resp)
	d := resp.Schema.Attributes["idp"].GetDescription()
	for _, want := range []string{"Google Workspace (SCIM, beta)", "never groups", "secondary domains", "bearer token only", "`google_admin_sdk` (Connect Google) is the recommended"} {
		if !strings.Contains(d, want) {
			t.Fatalf("idp description lacks %q: %s", want, d)
		}
	}
	if strings.Contains(d, "no longer offered") {
		t.Fatalf("idp description still says not offered: %s", d)
	}
}
