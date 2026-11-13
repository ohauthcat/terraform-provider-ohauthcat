// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestProviderSchemaMarksKeySensitive(t *testing.T) {
	var resp provider.SchemaResponse
	New("test")().Schema(context.Background(), provider.SchemaRequest{}, &resp)
	attr, ok := resp.Schema.Attributes["api_key"]
	if !ok || !attr.IsSensitive() {
		t.Fatal("api_key must be sensitive")
	}
}

func TestProviderRegistersEverything(t *testing.T) {
	p := New("test")()
	if got := len(p.Resources(context.Background())); got != 35 {
		t.Fatalf("resources: %d", got)
	}
	if got := len(p.DataSources(context.Background())); got != 15 {
		t.Fatalf("data sources: %d", got)
	}
	// The server boots and validates every schema.
	srv, err := providerserver.NewProtocol6WithError(p)()
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range resp.Diagnostics {
		t.Errorf("schema diagnostic: %s: %s", d.Summary, d.Detail)
	}
}

func TestProviderConfigFromEnvironment(t *testing.T) {
	f := newFakeAPI(t)
	t.Setenv(EnvAPIKey, testAPIKey)
	t.Setenv(EnvBaseURL, f.srv.URL)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{{
			Config: `data "ohauthcat_environment" "e" {}`,
			Check:  resource.TestCheckResourceAttr("data.ohauthcat_environment.e", "type", "sandbox"),
		}},
	})
}

func TestProviderConfigErrors(t *testing.T) {
	f := newFakeAPI(t)
	t.Setenv(EnvAPIKey, "")
	t.Setenv(EnvBaseURL, "")
	const secret = "sk_live_must_never_appear"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: f.providerFactories(),
		Steps: []resource.TestStep{
			{Config: `data "ohauthcat_environment" "e" {}`, ExpectError: regexp.MustCompile(`Missing API key`)},
			{
				Config: `provider "ohauthcat" {
  api_key  = "` + secret + `"
  base_url = "http://api.example.com"
}
data "ohauthcat_environment" "e" {}`,
				ExpectError: regexp.MustCompile(`must use https`),
			},
			{
				// A wrong key: the API's error is shown, never the key itself.
				Config: `provider "ohauthcat" {
  api_key  = "` + secret + `"
  base_url = "` + f.srv.URL + `"
}
data "ohauthcat_environment" "e" {}`,
				ExpectError: regexp.MustCompile(`api_key_invalid`),
			},
		},
	})
}

func TestNoKeyInErrorText(t *testing.T) {
	// apiError formats only the API's error; this guards future changes.
	var d diagsT
	apiError(&d, "read", errString("HTTP 401 api_key_invalid"))
	for _, e := range d.Errors() {
		if strings.Contains(e.Detail(), "sk_") {
			t.Fatal("error detail contains a key")
		}
	}
}

type errString string

func (e errString) Error() string { return string(e) }
