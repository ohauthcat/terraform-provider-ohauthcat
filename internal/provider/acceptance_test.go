// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Acceptance tests run only with TF_ACC=1, against a LOCAL core stack:
//
//	TF_ACC=1 OHAUTHCAT_BASE_URL=http://127.0.0.1:8080 OHAUTHCAT_API_KEY=sk_test_… \
//	  make testacc PKG=./internal/provider/...
//
// Never point them at a cloud environment.

var accFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"ohauthcat": providerserver.NewProtocol6WithError(New("acc")()),
}

func accPreCheck(t *testing.T) {
	t.Helper()
	for _, k := range []string{EnvAPIKey, EnvBaseURL} {
		if os.Getenv(k) == "" {
			t.Fatalf("%s must be set for acceptance tests", k)
		}
	}
}

func TestAccOrganizationLifecycle(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "ohauthcat_organization" "acc" {
  name     = "tf-acc organization"
  metadata = { source = "terraform-acceptance" }
}
resource "ohauthcat_organization_domain" "acc" {
  organization_id = ohauthcat_organization.acc.id
  domain          = "tf-acc.example.com"
}
data "ohauthcat_environment" "current" {}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("ohauthcat_organization.acc", "id"),
					resource.TestCheckResourceAttr("ohauthcat_organization_domain.acc", "state", "pending"),
					resource.TestCheckResourceAttr("data.ohauthcat_environment.current", "type", "sandbox"),
				),
			},
			{ResourceName: "ohauthcat_organization.acc", ImportState: true, ImportStateVerify: true},
		},
	})
}
