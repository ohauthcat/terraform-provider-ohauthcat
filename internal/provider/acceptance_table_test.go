// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	tfjson "github.com/hashicorp/terraform-json"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// accCase is one resource against a real API: created, imported, changed in
// place and deleted. The framework fails a step whose second plan is not empty.
type accCase struct { //nolint:govet // read top to bottom
	typ string
	// variant tells several cases of one resource apart.
	variant string
	// before and after are the bodies of the resource; {name} is a random name.
	before, after string
	// extra holds other blocks that the resource needs.
	extra string
	// importBy names the attributes joined with "/", or one fixed ID after "=".
	importBy []string
	// writeOnly attributes come back only at creation.
	writeOnly []string
	// verify names a resource in extra whose DNS records are published and
	// checked before the resource itself is created.
	verify string
	// data is the lookup of the data source with the same name, if there is one.
	data string
}

const accSCIMDirectory = `
resource "ohauthcat_directory" "sftp" {
  organization_id = ohauthcat_organization.acc.id
  idp             = "sftp_csv"
  name            = "{name}"
}
`

const byID = `id = {self}.id`

var accCases = []accCase{
	{
		typ: "audit_log_schema", importBy: []string{"action"},
		before: `action = "{under}.paid"
targets = jsonencode([{ type = "invoice" }])`,
		after: `action = "{under}.paid"
targets = jsonencode([{ type = "invoice" }, { type = "user" }])`,
	},
	{
		typ: "authorization_permission", importBy: []string{"id"}, data: byID,
		before: `slug = "{name}:read"
name = "Read"`,
		after: `slug = "{name}:read"
name = "Read invoices"
description = "View invoices."`,
	},
	{
		typ: "authorization_role", importBy: []string{"id"}, data: byID,
		extra: `resource "ohauthcat_authorization_permission" "p" {
  slug = "{name}:read"
  name = "Read"
}`,
		before: `slug = "{name}"
name = "Billing"
priority = 10
permissions = [ohauthcat_authorization_permission.p.slug]`,
		after: `slug = "{name}"
name = "Billing admin"
priority = 20
permissions = []`,
	},
	{
		typ: "bot_protection", importBy: []string{"=bot_protection"}, writeOnly: []string{"turnstile_secret"},
		before: `captcha_mode = "adaptive"
captcha_provider = "own"
turnstile_site_key = "1x00000000000000000000AA"
turnstile_secret = "1x0000000000000000000000000000000AA"
device_tracking = true
new_device_email = true`,
		after: `captcha_mode = "off"
captcha_provider = "own"
turnstile_site_key = "1x00000000000000000000AA"
turnstile_secret = "1x0000000000000000000000000000000AA"
device_tracking = false
new_device_email = false`,
	},
	{
		typ: "branding", importBy: []string{"=branding"},
		before: `app_name = "Acme"
radius = 8
light = { primary = "#4f46e5" }
dark = { primary = "#818cf8" }`,
		after: `app_name = "Acme Two"
radius = 4
privacy_url = "https://example.com/privacy"
light = { primary = "#1a73e8" }
dark = { primary = "#818cf8" }`,
	},
	{
		typ: "connection_share", verify: "ohauthcat_organization_domain.d", importBy: []string{"connection_id", "id"}, writeOnly: []string{"owner_consent"},
		extra: `resource "ohauthcat_organization" "other" { name = "{name}-other" }
resource "ohauthcat_organization_domain" "d" {
  organization_id = ohauthcat_organization.other.id
  domain = "{name}-other.example.com"
}
resource "ohauthcat_connection" "c" {
  organization_id = ohauthcat_organization.acc.id
  type = "saml"
  name = "{name}"
  saml_manual = {
    idp_entity_id = "https://idp.example.com/{name}"
    sso_url = "https://idp.example.com/sso"
    certificate_pem = <<-EOT
{cert}EOT
  }
}`,
		before: `connection_id = ohauthcat_connection.c.id
organization_id = ohauthcat_organization.other.id
routing_domains = ["{name}-other.example.com"]
owner_consent = true`,
	},
	{
		typ: "custom_domain", importBy: []string{"id"},
		before: `type = "portal"
hostname = "{name}.example.com"`,
	},
	{
		typ: "directory_source_ssh_key", importBy: []string{"directory_id"}, extra: accSCIMDirectory,
		before: `directory_id = ohauthcat_directory.sftp.id`,
	},
	{
		typ: "directory_source", importBy: []string{"directory_id"}, writeOnly: []string{"credentials_wo_version", "credentials"},
		extra: accSCIMDirectory + `
resource "ohauthcat_directory_source_ssh_key" "k" { directory_id = ohauthcat_directory.sftp.id }`,
		before: accSource("60"), after: accSource("240"),
	},
	{
		typ: "encryption_key", importBy: []string{"id"}, data: byID,
		before: `key_arn = "arn:aws:kms:ap-south-1:111122223333:key/1234abcd-12ab-34cd-56ef-acce97a9ce12"`,
	},
	{
		typ: "environment_settings", importBy: []string{"=environment"},
		before: `consent_screen_default = "on"
support_email = "it-help@example.com"
disabled_notices = ["cert_expiry"]
portal_success_urls = { sso = "https://app.example.com/settings/sso" }`,
		after: `consent_screen_default = "off"
support_email = "help@example.com"
disabled_notices = []
portal_success_urls = {}`,
	},
	{
		typ: "environment_signin_host", verify: "ohauthcat_custom_domain.d",
		extra: `resource "ohauthcat_custom_domain" "d" {
  type = "signin"
  hostname = "{name}.example.com"
}`, importBy: []string{"=signin_host"}, writeOnly: []string{"acknowledge_passkey_reset"},
		before: `hostname = ohauthcat_custom_domain.d.hostname
rp_id_scope = "hostname"
acknowledge_passkey_reset = true`,
	},
	{
		typ: "feature_flag", importBy: []string{"id"}, data: byID,
		before: `key = "{name}"
name = "New checkout"
kind = "boolean"
enabled = true`,
		after: `key = "{name}"
name = "Checkout"
kind = "boolean"
enabled = false`,
	},
	{
		typ: "log_stream", importBy: []string{"id"}, writeOnly: []string{"token"},
		before: `type = "datadog"
endpoint = "https://http-intake.logs.datadoghq.com/api/v2/logs"
token = "acceptance-placeholder"`,
	},
	{
		typ: "m2m_client", importBy: []string{"id"}, writeOnly: []string{"client_secret"}, data: byID,
		before: `name = "{name}"
audiences = ["https://api.example.com"]
access_token_seconds = 900`,
		after: `name = "{name}-two"
audiences = ["https://api.example.com"]
access_token_seconds = 1800`,
	},
	{
		typ: "oauth_client", importBy: []string{"id"}, writeOnly: []string{"client_secret"}, data: byID,
		extra: accScope,
		before: `name = "{name}"
type = "confidential"
grant_types = ["authorization_code", "refresh_token"]
redirect_uris = ["https://app.example.com/callback"]
scopes = [ohauthcat_oauth_scope.s.name]`,
		after: `name = "{name}-two"
type = "confidential"
grant_types = ["authorization_code", "refresh_token"]
redirect_uris = ["https://app.example.com/callback", "https://app.example.com/two"]
post_logout_redirect_uris = ["https://app.example.com/signed-out"]
scopes = [ohauthcat_oauth_scope.s.name]`,
	},
	{
		typ: "oauth_resource", importBy: []string{"id"}, data: byID, extra: accScope,
		before: `identifier = "https://{name}.example.com"
name = "API"
kind = "api"
scopes = [ohauthcat_oauth_scope.s.name]`,
		after: `identifier = "https://{name}.example.com"
name = "Example API"
kind = "api"
scopes = [ohauthcat_oauth_scope.s.name]`,
	},
	{
		typ: "oauth_scope", importBy: []string{"name"},
		before: `name = "{name}:read"
description = "Read"`,
		after: `name = "{name}:read"
description = "Read your invoices"`,
	},
	{
		typ: "organization_allowed_intents", importBy: []string{"organization_id"},
		data: `organization_id = {self}.organization_id`,
		before: `organization_id = ohauthcat_organization.acc.id
allowed_intents = ["sso", "dsync"]`,
		after: `organization_id = ohauthcat_organization.acc.id
allowed_intents = ["sso"]`,
	},
	{
		typ: "organization_api_key", importBy: []string{"organization_id", "id"}, writeOnly: []string{"secret"},
		before: `organization_id = ohauthcat_organization.acc.id
name = "ci"
scopes = ["users:read"]`,
	},
	{
		typ: "organization_profile", importBy: []string{"organization_id"},
		data: `organization_id = {self}.organization_id`,
		before: `organization_id = ohauthcat_organization.acc.id
slug = "{name}"
primary_color = "#1a73e8"`,
		after: `organization_id = ohauthcat_organization.acc.id
slug = "{name}-two"
primary_color = "#4f46e5"`,
	},
	{
		typ: "organization_user_management_settings", importBy: []string{"organization_id"},
		before: `organization_id = ohauthcat_organization.acc.id
mfa_required = true
methods = ["passkey"]`,
		after: `organization_id = ohauthcat_organization.acc.id
mfa_required = false
methods = ["password", "passkey"]`,
	},
	{
		typ: "sign_in_hook", importBy: []string{"id"}, writeOnly: []string{"secret"}, data: byID,
		before: `point = "pre_profile_issue"
url = "https://example.com/{name}"
fail_mode = "open"
timeout_ms = 1500
name = "Enrich"
position = 1`,
		after: `point = "pre_profile_issue"
url = "https://example.com/{name}"
fail_mode = "closed"
timeout_ms = 1000
name = "Enrich profiles"
position = 1`,
	},
	{
		typ: "sign_in_risk_policy", importBy: []string{"=sign_in_risk_policy"},
		before: `min_score = 70
action = "step_up"
reasons = ["impossible_travel", "new_country"]`,
		after: `min_score = 90
action = "deny"
reasons = ["impossible_travel"]`,
	},
	{
		typ: "ssf_stream", importBy: []string{"id"}, writeOnly: []string{"endpoint_url", "authorization_header"}, data: byID,
		before: `delivery_method = "push"
endpoint_url = "https://example.com/{name}"
authorization_header = "Bearer acceptance-placeholder"
events_requested = ["https://schemas.openid.net/secevent/caep/event-type/session-revoked"]`,
	},
	{
		typ: "trusted_token_issuer", importBy: []string{"id"},
		before: `issuer = "https://{name}.example.com"
jwks_url = "https://{name}.example.com/.well-known/jwks.json"
audiences = ["https://api.example.com"]
algorithms = ["RS256"]`,
	},
	{
		typ: "user_management_settings", importBy: []string{"=user_management_settings"}, data: ` `,
		before: `methods = ["password", "passkey"]
password_min_length = 12
password_history = 5
mfa_policy = "optional"
password_check_breached = true
bind_browser = true
linking_rule = "verified_email"
session_absolute_seconds = 604800
session_idle_seconds = 86400
app_name = "Acme"`,
		after: `methods = ["password"]
password_min_length = 14
password_history = 0
mfa_policy = "required"
password_check_breached = false
password_require_character_types = false
bind_browser = false
linking_rule = "never"
session_absolute_seconds = 86400
session_idle_seconds = 3600
app_name = "Acme Two"`,
	},
}

func init() {
	policy := func(variant, before, after string) accCase {
		head := "organization_id = ohauthcat_organization.acc.id\nkind = \"" + variant + "\"\nconfig = jsonencode("
		c := accCase{typ: "sign_in_policy", variant: variant, importBy: []string{"id"}, before: head + before + ")"}
		if after != "" {
			c.after = head + after + ")"
		}
		return c
	}
	accCases = append(accCases,
		policy("force_sso", `{ domains = ["example.com"] }`, `{ domains = ["example.com", "example.org"] }`),
		policy("idp_initiated", `{ allow = true }`, `{ allow = false }`),
		policy("jit", `{ verified_domain_email = true }`, `{ idp_groups = ["Engineering"] }`),
		policy("guest_sso", `{ domains = ["example.com"] }`, `{ domains = ["example.org"] }`),
		policy("expression", `{ rules = [{ action = "deny", expr = { kind = "leaf", attribute = "email", operator = "equals", values = ["a@example.com"] } }] }`, ""),
		accCase{typ: "log_stream", variant: "http", importBy: []string{"id"}, writeOnly: []string{"token"},
			before: "type = \"http\"\nendpoint = \"https://example.com/logs\"\ntoken = \"acceptance-placeholder\"\ndelivery_format = \"batch\"",
			after:  "type = \"http\"\nendpoint = \"https://example.com/logs\"\ntoken = \"acceptance-placeholder\"\ndelivery_format = \"single\""},
		accCase{typ: "log_stream", variant: "http_default", importBy: []string{"id"}, writeOnly: []string{"token"},
			before: "type = \"http\"\nendpoint = \"https://example.com/logs\"\ntoken = \"acceptance-placeholder\"\n",
			after:  "type = \"http\"\nendpoint = \"https://example.com/logs\"\ntoken = \"acceptance-placeholder\"\n"},
		accCase{typ: "log_stream", variant: "splunk", importBy: []string{"id"}, writeOnly: []string{"token"},
			before: "type = \"splunk_hec\"\nendpoint = \"https://splunk.example.com/services/collector/event\"\ntoken = \"acceptance-placeholder\""},
		accCase{typ: "log_stream", variant: "s3", importBy: []string{"id"}, writeOnly: []string{"access_key_id", "secret_access_key"},
			before: "type = \"s3\"\nregion = \"ap-south-1\"\nbucket = \"example-logs\"\nprefix = \"sso/\"\naccess_key_id = \"AKIAIOSFODNN7EXAMPLE\"\nsecret_access_key = \"wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY\""},
		accCase{typ: "ssf_stream", variant: "poll", importBy: []string{"id"}, before: `description = "one"`, after: `description = "two"
status = "paused"`},
		accCase{typ: "oauth_client", variant: "public", importBy: []string{"id"}, writeOnly: []string{"client_secret"},
			before: `name = "{name}"
type = "public"
grant_types = ["authorization_code"]
redirect_uris = ["https://app.example.com/callback"]`},
		accCase{typ: "oauth_resource", variant: "mcp", importBy: []string{"id"},
			before: `identifier = "https://{name}.example.com/mcp"
name = "MCP"
kind = "mcp"
dynamic_registration = true`},
		accCase{typ: "connection", variant: "oidc", importBy: []string{"id"}, writeOnly: []string{"oidc_client_secret", "oidc_client_id", "oidc_discovery_url"}, data: byID,
			before: `organization_id = ohauthcat_organization.acc.id
type = "oidc"
name = "{name}"
catalogue_idp = "google_oidc"
oidc_discovery_url = "https://accounts.google.com/.well-known/openid-configuration"
oidc_client_id = "one"
oidc_client_secret = "acceptance-placeholder"`,
			after: `organization_id = ohauthcat_organization.acc.id
type = "oidc"
name = "{name}-two"
catalogue_idp = "google_oidc"
oidc_discovery_url = "https://accounts.google.com/.well-known/openid-configuration"
oidc_client_id = "two"
oidc_client_secret = "acceptance-placeholder"`},
		accCase{typ: "connection", variant: "routed", verify: "ohauthcat_organization_domain.d", importBy: []string{"id"}, writeOnly: []string{"saml_manual", "saml_metadata_url"},
			extra: "resource \"ohauthcat_organization_domain\" \"d\" {\n  organization_id = ohauthcat_organization.acc.id\n  domain = \"{name}.example.com\"\n}",
			before: `organization_id = ohauthcat_organization.acc.id
type = "saml"
name = "{name}"
catalogue_idp = "keycloak"
routing_domains = [ohauthcat_organization_domain.d.domain]
saml_metadata_url = "https://login.microsoftonline.com/72f988bf-86f1-41af-91ab-2d7cd011db47/federationmetadata/2007-06/federationmetadata.xml"`},
	)
	for _, kind := range []string{"broker", "scim", "broker_scim", "email"} {
		c := accCase{typ: "custom_domain", variant: kind, importBy: []string{"id"}, writeOnly: []string{"spf_record", "dkim_records"}, before: "type = \"" + kind + "\"\nhostname = \"{name}.example.com\""}
		if kind == "email" {
			c.before += "\nspf_record = \"v=spf1 include:amazonses.com -all\"\ndkim_records = [{ type = \"CNAME\", name = \"k1._domainkey.{name}.example.com\", value = \"k1.dkim.example.net\" }]"
		}
		accCases = append(accCases, c)
	}
	for _, point := range []string{"post_directory_event", "post_sign_in"} {
		accCases = append(accCases, accCase{typ: "sign_in_hook", variant: point, importBy: []string{"id"}, writeOnly: []string{"secret"},
			before: "point = \"" + point + "\"\nurl = \"https://example.com/{name}\""})
	}
	for _, idp := range directoryProviders {
		if idp == "rippling_hris" || idp == "gusto" {
			continue // the API does not offer them for new directories yet
		}
		accCases = append(accCases, accCase{typ: "directory", variant: idp, importBy: []string{"id"}, writeOnly: []string{"scim_token"},
			before: "organization_id = ohauthcat_organization.acc.id\nidp = \"" + idp + "\"\nname = \"{name}\""})
	}
	accCases = append(accCases,
		accCase{typ: "organization", importBy: []string{"id"}, data: byID, before: `name = "{name}-x"
external_id = "{name}"`, after: `name = "{name}-y"
external_id = "{name}"`},
		accCase{typ: "role_assignment_rule", variant: "domain", importBy: []string{"id"}, before: `kind = "domain"
match = { domain = "{name}.example.com" }
role = "admin"
priority = 7`},
	)
}

const accScope = `resource "ohauthcat_oauth_scope" "s" {
  name = "{name}:read"
  description = "Read"
}`

func accSource(minutes string) string {
	return `directory_id = ohauthcat_directory.sftp.id
credentials_wo = {
  host = "sftp.e2e.ohauthcat.test"
  username = "ohauthcat"
  host_key_fingerprint = "` + os.Getenv(envAccSFTPKey) + `"
  path = "` + os.Getenv(envAccSFTPPath) + `"
}
credentials_wo_version = 1
sync_interval_minutes = ` + minutes + `
depends_on = [ohauthcat_directory_source_ssh_key.k]`
}

func (c accCase) importID(res string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		if fixed, ok := strings.CutPrefix(c.importBy[0], "="); ok {
			return fixed, nil
		}
		found, ok := s.RootModule().Resources[res]
		if !ok {
			return "", fmt.Errorf("%s is not in the state", res)
		}
		parts := make([]string, 0, len(c.importBy))
		for _, name := range c.importBy {
			parts = append(parts, found.Primary.Attributes[name])
		}
		return strings.Join(parts, "/"), nil
	}
}

// The table runs only against a local stack: it changes settings of the whole
// environment and needs a DNS zone and an SFTP server under the test's control.
const (
	envAccDNSZone  = "OHAUTHCAT_ACC_DNS_ZONE" // JSON file: record name to TXT values
	envAccSFTPKey  = "OHAUTHCAT_ACC_SFTP_KEY"
	envAccSFTPPath = "OHAUTHCAT_ACC_SFTP_PATH"
)

// accVerify publishes the TXT records of a domain and asks the API to check them.
func accVerify(ctx context.Context, s *terraform.State, res string) error {
	found, ok := s.RootModule().Resources[res]
	if !ok {
		return fmt.Errorf("%s is not in the state", res)
	}
	attrs := found.Primary.Attributes
	zone := map[string]any{}
	raw, err := os.ReadFile(os.Getenv(envAccDNSZone)) //nolint:gosec // the tester names it
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if len(raw) > 0 {
		if err = json.Unmarshal(raw, &zone); err != nil {
			return err
		}
	}
	for key, value := range attrs {
		if record, isType := strings.CutSuffix(key, ".type"); isType && value == "TXT" {
			zone[strings.ToLower(attrs[record+".name"])] = []string{attrs[record+".value"]}
		}
	}
	if raw, err = json.Marshal(zone); err != nil {
		return err
	}
	if err = os.WriteFile(os.Getenv(envAccDNSZone), raw, 0o600); err != nil { //nolint:gosec // the tester names it
		return err
	}
	path := "/v1/custom_domains/" + attrs["id"] + "/verify"
	if org := attrs["organization_id"]; org != "" {
		path = "/v1/organizations/" + org + "/domains/" + attrs["id"] + "/verify"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, os.Getenv(EnvBaseURL)+path, http.NoBody) //nolint:gosec // the tester names it
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+os.Getenv(EnvAPIKey))
	resp, err := http.DefaultClient.Do(req) //nolint:gosec // the tester names it
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	var got struct {
		State string `json:"state"`
	}
	if err = json.Unmarshal(body, &got); err != nil || (got.State != "verified" && got.State != "active") {
		return fmt.Errorf("verify %s: HTTP %d %s", res, resp.StatusCode, body)
	}
	return nil
}

func TestAccTable(t *testing.T) {
	if os.Getenv(envAccDNSZone) == "" {
		t.Skipf("%s is not set: the table needs a local stack", envAccDNSZone)
	}
	for _, c := range accCases {
		t.Run(strings.TrimSuffix(c.typ+"_"+c.variant, "_"), func(t *testing.T) {
			name := accName()
			res := "ohauthcat_" + c.typ + ".acc"
			cert := accCertificatePEM(t)
			hcl := func(body string) string {
				base := accOrgHCL(name)
				if c.typ == "organization" {
					base = ""
				}
				out := base + c.extra + "\nresource \"ohauthcat_" + c.typ + "\" \"acc\" {\n" + body + "\n}\n"
				if c.data != "" {
					out += "data \"ohauthcat_" + c.typ + "\" \"acc\" {\n" + c.data + "\ndepends_on = [" + res + "]\n}\n"
				}
				return strings.NewReplacer("{name}", name, "{under}", strings.ReplaceAll(name, "-", "_"), "{self}", res, "{cert}", cert).Replace(out)
			}
			created := hcl(c.before)
			key := c.importBy[0]
			if strings.HasPrefix(key, "=") {
				key = ""
			}
			var steps []resource.TestStep
			if c.verify != "" {
				replace := strings.NewReplacer("{name}", name, "{cert}", cert)
				steps = append(steps, resource.TestStep{
					Config: replace.Replace(accOrgHCL(name) + c.extra),
					Check:  func(s *terraform.State) error { return accVerify(t.Context(), s, c.verify) },
				})
			}
			var id importedID
			forgotten, _, _ := strings.Cut(hcl(""), "\nresource \""+strings.TrimSuffix(res, ".acc")+"\" \"acc\"")
			forgotten +=
				"\nremoved {\n  from = " + res + "\n  lifecycle { destroy = false }\n}\n"
			steps = append(steps, []resource.TestStep{
				{Config: created, Check: func(s *terraform.State) (err error) {
					id.value, err = c.importID(res)(s)
					return err
				}},
				{ResourceName: res, ImportState: true, ImportStateIdFunc: c.importID(res), ImportStateVerify: true,
					ImportStateVerifyIgnore: c.writeOnly, ImportStateVerifyIdentifierAttribute: accIdentifier(key)},
				// Terraform forgets the object, imports it and applies the same
				// configuration: that may record inputs, never replace the object.
				{Config: forgotten},
				{Config: created + "variable \"import_id\" { type = string }\nimport {\n  to = " + res + "\n  id = var.import_id\n}\n",
					ConfigVariables:  importVariables(&id),
					ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{neverReplaced(res)}}},
			}...)
			if c.after != "" {
				steps = append(steps, resource.TestStep{Config: hcl(c.after)})
			}
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { accPreCheck(t) },
				ProtoV6ProviderFactories: accFactories,
				Steps:                    steps,
			})
		})
	}
}

// importedID is a variable whose value an earlier step finds out.
type importedID struct{ value string }

func (i *importedID) MarshalJSON() ([]byte, error) { return json.Marshal(i.value) }

func importVariables(id *importedID) config.Variables { return config.Variables{"import_id": id} }

// neverReplaced fails a plan that deletes the resource, also to recreate it.
type neverReplaced string

func (n neverReplaced) CheckPlan(_ context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	for _, change := range req.Plan.ResourceChanges {
		if change.Address == string(n) && slices.Contains(change.Change.Actions, tfjson.ActionDelete) {
			resp.Error = fmt.Errorf("%s would be replaced after an import: %v", n, change.Change.ReplacePaths)
		}
	}
}

// accIdentifier is the attribute that matches an imported object with the one in the state.
func accIdentifier(first string) string {
	if first == "" || first == "connection_id" {
		return "id"
	}
	return first
}

// TestAccTableCoversEveryResource needs no API: a resource without a real run fails it.
func TestAccTableCoversEveryResource(t *testing.T) {
	covered := map[string]bool{
		"organization": true, "organization_domain": true, "connection": true, "directory": true,
		"sign_in_policy": true, "webhook_endpoint": true, "portal_profile": true, "role_assignment_rule": true,
	}
	for _, c := range accCases {
		covered[c.typ] = true
	}
	for _, name := range accResourceTypes(t) {
		if !covered[name] {
			t.Errorf("ohauthcat_%s has no acceptance test", name)
		}
	}
}

func accResourceTypes(t *testing.T) []string {
	t.Helper()
	srv, err := accFactories["ohauthcat"]()
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.GetProviderSchema(t.Context(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(resp.ResourceSchemas))
	for name := range resp.ResourceSchemas {
		names = append(names, strings.TrimPrefix(name, "ohauthcat_"))
	}
	return names
}
