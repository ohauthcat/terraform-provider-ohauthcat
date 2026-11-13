// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestOrganizationResource(t *testing.T) {
	f := newFakeAPI(t)
	const name = "ohauthcat_organization.acme"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{
				Config: f.config(`
resource "ohauthcat_organization" "acme" {
  name           = "Acme"
  external_id    = "acme"
  consent_screen = "off"
  metadata       = { tier = "gold" }
}`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^org_`)),
					resource.TestCheckResourceAttr(name, "consent_screen", "off"),
					resource.TestCheckResourceAttr(name, "status", "active"),
					resource.TestCheckResourceAttr(name, "metadata.tier", "gold"),
					resource.TestCheckResourceAttr(name, "allowed_intents.#", "2"),
					f.consentSentOnCreate,
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
			{
				// Out-of-band change: the next plan must show drift.
				PreConfig: func() { f.mutate("organizations", func(o object) { o["name"] = "Renamed elsewhere" }) },
				Config: f.config(`
resource "ohauthcat_organization" "acme" {
  name           = "Acme"
  external_id    = "acme"
  consent_screen = "off"
  metadata       = { tier = "gold" }
}`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				// Update: rename, clear external_id and metadata, narrow intents.
				Config: f.config(`
resource "ohauthcat_organization" "acme" {
  name            = "Acme Corp"
  allowed_intents = ["sso"]
}`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "Acme Corp"),
					resource.TestCheckNoResourceAttr(name, "external_id"),
					resource.TestCheckNoResourceAttr(name, "metadata.%"),
					resource.TestCheckResourceAttr(name, "allowed_intents.#", "1"),
					resource.TestCheckResourceAttr(name, "consent_screen", "off"),
				),
			},
			{
				// Deleted out of band: Terraform plans to create it again.
				PreConfig:          func() { f.remove("organizations") },
				Config:             f.config(`resource "ohauthcat_organization" "acme" { name = "Acme Corp" }`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
		CheckDestroy: nil,
	})
	for _, b := range f.bodies {
		if strings.Contains(b, testAPIKey) {
			t.Fatal("the API key appeared in a request body")
		}
	}
}

func TestOrganizationResourceValidation(t *testing.T) {
	f := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: f.config(`resource "ohauthcat_organization" "x" { name = "  " }`), ExpectError: regexp.MustCompile(`Empty value`)},
			{Config: f.config(`resource "ohauthcat_organization" "x" {
  name = "x"
  allowed_intents = ["bogus"]
}`), ExpectError: regexp.MustCompile(`Invalid set member`)},
			{Config: f.config(`resource "ohauthcat_organization" "x" {
  name = "x"
  consent_screen = "maybe"
}`), ExpectError: regexp.MustCompile(`Invalid value`)},
		},
	})
	if f.count("organizations") != 0 {
		t.Fatal("invalid configuration reached the API")
	}
}

// consentSentOnCreate proves consent_screen travels in the create body and no
// follow-up PATCH sets it afterwards.
func (f *fakeAPI) consentSentOnCreate(*terraform.State) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	created := false
	for _, body := range f.bodies {
		if strings.Contains(body, `"name":"Acme"`) && strings.Contains(body, `"consent_screen":"off"`) {
			created = true
		}
		if body == `{"consent_screen":"off"}` {
			return fmt.Errorf("consent_screen was set by a follow-up update")
		}
	}
	if !created {
		return fmt.Errorf("create body did not carry consent_screen: %v", f.bodies)
	}
	return nil
}
