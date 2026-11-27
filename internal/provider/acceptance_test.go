// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/url"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Acceptance tests run only with TF_ACC=1, against a local core stack or the
// dedicated acceptance environment on dev (D211); accTargetAllowed refuses
// every other host, production included:
//
//	TF_ACC=1 OHAUTHCAT_BASE_URL=http://127.0.0.1:8080 OHAUTHCAT_API_KEY=sk_test_… \
//	  make testacc PKG=./internal/provider/...
//
// Every object they create is named with accPrefix and a random suffix, so
// parallel runs never collide and the sweepers (sweeper_test.go) can delete
// what an interrupted run leaves behind.

const accPrefix = "tf-acc-"

// accHosts are the only API hosts the acceptance tests and sweepers talk to.
var accHosts = map[string]bool{
	"127.0.0.1":                 true,
	"localhost":                 true,
	"dev-int-api.ohauthcat.com": true,
}

var accFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"ohauthcat": providerserver.NewProtocol6WithError(New("acc")()),
}

// accTargetAllowed refuses a base URL outside accHosts, and plain http
// outside the local hosts.
func accTargetAllowed(base string) error {
	if base == "" {
		return fmt.Errorf("%s must be set for acceptance tests", EnvBaseURL)
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return fmt.Errorf("%s is not a URL", EnvBaseURL)
	}
	host := u.Hostname()
	if !accHosts[host] {
		return fmt.Errorf("%s host %q is not an acceptance target (local stack or dev only)", EnvBaseURL, host)
	}
	local := host == "127.0.0.1" || host == "localhost"
	if u.Scheme != "https" && (!local || u.Scheme != "http") {
		return fmt.Errorf("%s must use https outside a local stack", EnvBaseURL)
	}
	return nil
}

func accPreCheck(t *testing.T) {
	t.Helper()
	if err := accTargetAllowed(os.Getenv(EnvBaseURL)); err != nil {
		t.Fatal(err)
	}
	if os.Getenv(EnvAPIKey) == "" {
		t.Fatalf("%s must be set for acceptance tests", EnvAPIKey)
	}
}

func accName() string { return accPrefix + acctest.RandString(8) }

func accOrgHCL(name string) string {
	return `
resource "ohauthcat_organization" "acc" {
  name     = "` + name + `"
  metadata = { source = "terraform-acceptance" }
}
`
}

// accCertificatePEM returns a throwaway self-signed certificate for a
// manually configured SAML connection. It signs nothing.
func accCertificatePEM(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: "tf-acc idp"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestAccOrganizationLifecycle(t *testing.T) {
	name := accName()
	domain := name + ".example.com"
	cfg := func(orgName string) string {
		return accOrgHCL(orgName) + `
resource "ohauthcat_organization_domain" "acc" {
  organization_id = ohauthcat_organization.acc.id
  domain          = "` + domain + `"
}
data "ohauthcat_environment" "current" {}
`
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg(name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("ohauthcat_organization.acc", "id"),
					resource.TestCheckResourceAttr("ohauthcat_organization_domain.acc", "state", "pending"),
					resource.TestCheckResourceAttr("data.ohauthcat_environment.current", "type", "sandbox"),
				),
			},
			{ResourceName: "ohauthcat_organization.acc", ImportState: true, ImportStateVerify: true},
			{
				Config: cfg(name + "-renamed"),
				Check:  resource.TestCheckResourceAttr("ohauthcat_organization.acc", "name", name+"-renamed"),
			},
		},
	})
}

func TestAccConnectionSAMLManual(t *testing.T) {
	name := accName()
	cert := accCertificatePEM(t)
	cfg := func(ssoURL string) string {
		return accOrgHCL(name) + `
resource "ohauthcat_connection" "acc" {
  organization_id = ohauthcat_organization.acc.id
  type            = "saml"
  name            = "` + name + `"
  saml_manual = {
    idp_entity_id   = "https://idp.example.com/` + name + `"
    sso_url         = "` + ssoURL + `"
    certificate_pem = <<-EOT
` + cert + `EOT
  }
}
`
	}
	const res = "ohauthcat_connection.acc"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg("https://idp.example.com/sso"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(res, "id", regexp.MustCompile(`^conn_`)),
					resource.TestCheckResourceAttr(res, "type", "saml"),
					resource.TestCheckResourceAttrSet(res, "sp_metadata_url"),
				),
			},
			{
				Config: cfg("https://idp.example.com/sso2"),
				Check:  resource.TestCheckResourceAttr(res, "saml_manual.sso_url", "https://idp.example.com/sso2"),
			},
		},
	})
}

func TestAccDirectorySCIM(t *testing.T) {
	name := accName()
	cfg := func(dirName string) string {
		return accOrgHCL(name) + `
resource "ohauthcat_directory" "acc" {
  organization_id = ohauthcat_organization.acc.id
  idp             = "okta"
  name            = "` + dirName + `"
}
`
	}
	const res = "ohauthcat_directory.acc"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg(name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(res, "id", regexp.MustCompile(`^dir_`)),
					resource.TestCheckResourceAttrSet(res, "scim_token"),
					resource.TestCheckResourceAttr(res, "state", "awaiting_first_request"),
				),
			},
			{ResourceName: res, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"scim_token"}},
			{Config: cfg(name + "-renamed"), Check: resource.TestCheckResourceAttr(res, "name", name+"-renamed")},
		},
	})
}

func TestAccSignInPolicy(t *testing.T) {
	name := accName()
	cfg := func(maxAge string) string {
		return accOrgHCL(name) + `
resource "ohauthcat_sign_in_policy" "acc" {
  organization_id = ohauthcat_organization.acc.id
  kind            = "session"
  config          = jsonencode({ max_age_seconds = ` + maxAge + ` })
}
`
	}
	const res = "ohauthcat_sign_in_policy.acc"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories,
		Steps: []resource.TestStep{
			{Config: cfg("3600"), Check: resource.TestCheckResourceAttr(res, "config", `{"max_age_seconds":3600}`)},
			{ResourceName: res, ImportState: true, ImportStateVerify: true},
			{Config: cfg("7200"), Check: resource.TestCheckResourceAttr(res, "config", `{"max_age_seconds":7200}`)},
		},
	})
}

func TestAccWebhookEndpoint(t *testing.T) {
	name := accName()
	cfg := func(enabled string) string {
		return `
resource "ohauthcat_webhook_endpoint" "acc" {
  url    = "https://example.com/` + name + `"
  events = ["connection.activated", "dsync.user.created"]
  ` + enabled + `
}
`
	}
	const res = "ohauthcat_webhook_endpoint.acc"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg(""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(res, "secret", regexp.MustCompile(`^whsec_`)),
					resource.TestCheckResourceAttr(res, "enabled", "true"),
					resource.TestCheckResourceAttr(res, "events.#", "2"),
				),
			},
			{ResourceName: res, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"secret"}},
			{Config: cfg("enabled = false"), Check: resource.TestCheckResourceAttr(res, "enabled", "false")},
		},
	})
}

func TestAccPortalProfile(t *testing.T) {
	name := accName()
	cfg := func(idps string) string {
		return `
resource "ohauthcat_portal_profile" "acc" {
  name             = "` + name + `"
  allowed_idps     = [` + idps + `]
  allowed_features = ["sso", "dsync"]
}
`
	}
	const res = "ohauthcat_portal_profile.acc"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories,
		Steps: []resource.TestStep{
			{Config: cfg(`"okta", "entra"`), Check: resource.TestCheckResourceAttr(res, "allowed_idps.#", "2")},
			{ResourceName: res, ImportState: true, ImportStateVerify: true},
			{Config: cfg(`"okta"`), Check: resource.TestCheckResourceAttr(res, "allowed_idps.#", "1")},
		},
	})
}

func TestAccRoleAssignmentRule(t *testing.T) {
	group := accName()
	cfg := func(priority string) string {
		return `
resource "ohauthcat_role_assignment_rule" "acc" {
  kind     = "group"
  match    = { idp_group = "` + group + `" }
  role     = "admin"
  priority = ` + priority + `
}
`
	}
	const res = "ohauthcat_role_assignment_rule.acc"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories,
		Steps: []resource.TestStep{
			{Config: cfg("10"), Check: resource.TestCheckResourceAttr(res, "match.idp_group", group)},
			{ResourceName: res, ImportState: true, ImportStateVerify: true},
			{Config: cfg("5"), Check: resource.TestCheckResourceAttr(res, "priority", "5")},
		},
	})
}

// TestAccTargetAllowed is a unit test of the target guard; it needs no API.
func TestAccTargetAllowed(t *testing.T) {
	for _, tc := range []struct {
		base string
		ok   bool
	}{
		{"http://127.0.0.1:8080", true},
		{"http://localhost:8080", true},
		{"https://dev-int-api.ohauthcat.com", true},
		{"http://dev-int-api.ohauthcat.com", false},
		{"https://api.ohauthcat.com", false},
		{"https://stg-int-api.ohauthcat.com", false},
		{"https://dev-int-api.ohauthcat.com.evil.example", false},
		{"", false},
		{"not a url", false},
	} {
		if err := accTargetAllowed(tc.base); (err == nil) != tc.ok {
			t.Errorf("accTargetAllowed(%q) = %v, want ok=%v", tc.base, err, tc.ok)
		}
	}
}
