// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestDataSources(t *testing.T) {
	f := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: f.config(`
resource "ohauthcat_organization" "acme" {
  name        = "Acme"
  external_id = "acme"
}
resource "ohauthcat_connection" "c" {
  organization_id   = ohauthcat_organization.acme.id
  type              = "saml"
  saml_metadata_url = "https://idp.example/meta"
}
data "ohauthcat_organization" "by_id" { id = ohauthcat_organization.acme.id }
data "ohauthcat_organization" "by_external_id" {
  external_id = "acme"
  depends_on  = [ohauthcat_organization.acme]
}
data "ohauthcat_connection" "c" { id = ohauthcat_connection.c.id }
data "ohauthcat_environment" "current" {}
`), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.ohauthcat_organization.by_id", "name", "Acme"),
				resource.TestCheckResourceAttrPair("data.ohauthcat_organization.by_external_id", "id", "ohauthcat_organization.acme", "id"),
				resource.TestCheckResourceAttrPair("data.ohauthcat_connection.c", "sp_entity_id", "ohauthcat_connection.c", "sp_entity_id"),
				resource.TestCheckResourceAttr("data.ohauthcat_connection.c", "acs_urls.#", "2"),
				resource.TestCheckResourceAttr("data.ohauthcat_environment.current", "type", "sandbox"),
				resource.TestCheckResourceAttr("data.ohauthcat_environment.current", "version_pin", "1.0"),
				resource.TestCheckResourceAttr("data.ohauthcat_environment.current", "sign_ins_disabled", "false"),
			)},
		},
	})
}

func TestDataSourceErrors(t *testing.T) {
	f := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: f.config(`data "ohauthcat_organization" "x" {}`), ExpectError: regexp.MustCompile(`Set exactly one of id and external_id`)},
			{Config: f.config(`data "ohauthcat_organization" "x" { external_id = "missing" }`), ExpectError: regexp.MustCompile(`not found`)},
			{Config: f.config(`data "ohauthcat_connection" "x" { id = "conn_missing" }`), ExpectError: regexp.MustCompile(`HTTP 404`)},
		},
	})
}

func TestTableDataSources(t *testing.T) {
	f := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: f.config(orgHCL + `
resource "ohauthcat_authorization_role" "r" {
  slug        = "admin"
  permissions = ["a"]
}
resource "ohauthcat_m2m_client" "m" {
  name      = "worker"
  audiences = ["https://api.acme.com"]
}
resource "ohauthcat_organization_profile" "p" {
  organization_id = ohauthcat_organization.acme.id
  slug            = "acme"
}
data "ohauthcat_authorization_role" "r" {
  id = ohauthcat_authorization_role.r.id
}
data "ohauthcat_m2m_client" "m" {
  id = ohauthcat_m2m_client.m.id
}
data "ohauthcat_organization_profile" "p" {
  organization_id = ohauthcat_organization_profile.p.organization_id
}
data "ohauthcat_user_management_settings" "u" {}`), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.ohauthcat_user_management_settings.u", "id", "user_management_settings"),
				resource.TestCheckResourceAttr("data.ohauthcat_user_management_settings.u", "mfa_policy", "optional"),
				resource.TestCheckResourceAttr("data.ohauthcat_user_management_settings.u", "require_name", "false"),
				resource.TestCheckResourceAttr("data.ohauthcat_authorization_role.r", "slug", "admin"),
				resource.TestCheckResourceAttr("data.ohauthcat_authorization_role.r", "permissions.0", "a"),
				resource.TestCheckResourceAttr("data.ohauthcat_m2m_client.m", "auth_method", "client_secret"),
				resource.TestCheckNoResourceAttr("data.ohauthcat_m2m_client.m", "client_secret"),
				resource.TestCheckResourceAttr("data.ohauthcat_organization_profile.p", "slug", "acme"),
			)},
			{Config: f.config(`
data "ohauthcat_feature_flag" "missing" {
  id = "ff_missing"
}`), ExpectError: regexp.MustCompile(`resource_not_found`)},
		},
	})
}
