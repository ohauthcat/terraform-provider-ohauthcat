// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

// Package provider implements the OhAuthCat Terraform provider.
package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"ohauthcat.com/terraform-provider-ohauthcat/internal/client"
)

// Environment variables the provider reads when the block leaves a value out.
const (
	EnvAPIKey  = "OHAUTHCAT_API_KEY" //nolint:gosec // an environment variable name, not a credential
	EnvBaseURL = "OHAUTHCAT_BASE_URL"
)

var _ provider.Provider = (*ohauthcatProvider)(nil)

type ohauthcatProvider struct {
	version string
}

type providerModel struct {
	APIKey  types.String `tfsdk:"api_key"`
	BaseURL types.String `tfsdk:"base_url"`
}

// New returns a constructor for the provider.
func New(version string) func() provider.Provider {
	return func() provider.Provider { return &ohauthcatProvider{version: version} }
}

func (p *ohauthcatProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "ohauthcat"
	resp.Version = p.version
}

func (p *ohauthcatProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manage OhAuthCat enterprise SSO and SCIM configuration through the management API. " +
			"Every resource belongs to the environment of the API key.",
		Attributes: map[string]schema.Attribute{
			"api_key": schema.StringAttribute{
				Description: "Secret API key (`sk_test_…` or `sk_live_…`). Defaults to the `" + EnvAPIKey + "` environment variable. The provider checks the key with one read of `/v1/environment` when it is configured, so a rejected key fails at plan time.",
				Optional:    true,
				Sensitive:   true,
			},
			"base_url": schema.StringAttribute{
				Description: "Management API base URL. Defaults to `" + EnvBaseURL + "`, then `" + client.DefaultBaseURL + "`. " +
					"Must use https; plain http is accepted only for loopback hosts.",
				Optional: true,
			},
		},
	}
}

func (p *ohauthcatProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if cfg.APIKey.IsUnknown() || cfg.BaseURL.IsUnknown() {
		resp.Diagnostics.AddError("Provider configuration is not known yet",
			"api_key and base_url must be known when the provider is configured.")
		return
	}
	apiKey := os.Getenv(EnvAPIKey)
	if !cfg.APIKey.IsNull() {
		apiKey = cfg.APIKey.ValueString()
	}
	baseURL := os.Getenv(EnvBaseURL)
	if !cfg.BaseURL.IsNull() {
		baseURL = cfg.BaseURL.ValueString()
	}
	if apiKey == "" {
		resp.Diagnostics.AddAttributeError(path.Root("api_key"), "Missing API key",
			"Set api_key in the provider block or the "+EnvAPIKey+" environment variable.")
		return
	}
	c, err := client.New(client.Config{
		BaseURL:   baseURL,
		APIKey:    apiKey,
		UserAgent: "terraform-provider-ohauthcat/" + p.version + " terraform/" + req.TerraformVersion,
	})
	if err != nil {
		// client.New never includes the key in its errors.
		resp.Diagnostics.AddError("Invalid provider configuration", err.Error())
		return
	}
	resp.Diagnostics.Append(verifyAPIKey(ctx, c)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.ResourceData = c
	resp.DataSourceData = c
}

// verifyAPIKey makes one cheap authenticated read (GET /v1/environment) so a
// revoked or wrong key fails at plan time rather than at apply. A key that is
// valid but lacks the environment:read scope is accepted: resources check
// their own scopes.
func verifyAPIKey(ctx context.Context, c *client.Client) diag.Diagnostics {
	var diags diag.Diagnostics
	_, err := c.GetEnvironment(ctx)
	if err == nil {
		return diags
	}
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) {
		if ctxErr := ctx.Err(); ctxErr != nil {
			diags.AddError("OhAuthCat API check cancelled", ctxErr.Error())
			return diags
		}
		diags.AddError("Could not reach the OhAuthCat API",
			"The provider could not verify the API key because the request failed: "+err.Error()+
				". Check base_url ("+EnvBaseURL+") and your network connection.")
		return diags
	}
	rejected := apiErr.StatusCode == http.StatusUnauthorized ||
		(apiErr.StatusCode == http.StatusForbidden && apiErr.Code == "ip_not_allowed")
	if !rejected {
		return diags
	}
	code := apiErr.Code
	if code == "" {
		code = fmt.Sprintf("HTTP %d", apiErr.StatusCode)
	}
	detail := "The API key was rejected (" + code + "). Check " + EnvAPIKey + " or api_key in the provider block."
	if apiErr.Code == "ip_not_allowed" {
		detail = "The API key was rejected (ip_not_allowed): this machine's IP address is not on the key's allowlist."
	}
	if apiErr.Message != "" {
		detail += " API message: " + apiErr.Message + "."
	}
	if apiErr.RequestID != "" {
		detail += " Request ID: " + apiErr.RequestID + "."
	}
	diags.AddAttributeError(path.Root("api_key"), "Invalid OhAuthCat API key", detail)
	return diags
}

func (p *ohauthcatProvider) Resources(_ context.Context) []func() resource.Resource {
	return append([]func() resource.Resource{
		newOrganizationResource,
		newDomainResource,
		newConnectionResource,
		newDirectoryResource,
		newWebhookEndpointResource,
		newSignInPolicyResource,
		newRoleRuleResource,
		newPortalProfileResource,
		newBrandingResource,
		newSigninHostResource,
		newLogStreamResource,
		newCustomDomainResource,
	}, tableResources()...)
}

func (p *ohauthcatProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return append([]func() datasource.DataSource{
		newOrganizationDataSource,
		newConnectionDataSource,
		newEnvironmentDataSource,
	}, tableDataSources()...)
}
