// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"ohauthcat.com/terraform-provider-ohauthcat/internal/client"
)

var (
	_ datasource.DataSourceWithConfigure      = (*organizationDataSource)(nil)
	_ datasource.DataSourceWithValidateConfig = (*organizationDataSource)(nil)
	_ datasource.DataSourceWithConfigure      = (*connectionDataSource)(nil)
	_ datasource.DataSourceWithConfigure      = (*environmentDataSource)(nil)
)

func dsComputed(desc string) schema.StringAttribute {
	return schema.StringAttribute{Description: desc, Computed: true}
}

// ---- organization ----

type organizationDataSource struct{ dsBase }

type organizationDataModel struct {
	ID             types.String `tfsdk:"id"`
	ExternalID     types.String `tfsdk:"external_id"`
	Name           types.String `tfsdk:"name"`
	Status         types.String `tfsdk:"status"`
	AllowedIntents types.Set    `tfsdk:"allowed_intents"`
	ConsentScreen  types.String `tfsdk:"consent_screen"`
	Metadata       types.Map    `tfsdk:"metadata"`
	CreatedAt      types.String `tfsdk:"created_at"`
}

func newOrganizationDataSource() datasource.DataSource { return &organizationDataSource{} }

func (d *organizationDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_organization"
}

func (d *organizationDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Look up an organization by `id` or by `external_id`.",
		Attributes: map[string]schema.Attribute{
			"id":              schema.StringAttribute{Description: "Organization ID (`org_…`).", Optional: true, Computed: true},
			"external_id":     schema.StringAttribute{Description: "Your own identifier for the organization.", Optional: true, Computed: true},
			"name":            dsComputed("Display name."),
			"status":          dsComputed("`active` or `inactive`."),
			"allowed_intents": schema.SetAttribute{Description: "Setup-portal intents.", ElementType: types.StringType, Computed: true},
			"consent_screen":  dsComputed("Consent screen override."),
			"metadata":        schema.MapAttribute{Description: "Metadata.", ElementType: types.StringType, Computed: true},
			"created_at":      dsComputed("Creation time (RFC 3339)."),
		},
	}
}

func (d *organizationDataSource) ValidateConfig(ctx context.Context, req datasource.ValidateConfigRequest, resp *datasource.ValidateConfigResponse) {
	var cfg organizationDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || cfg.ID.IsUnknown() || cfg.ExternalID.IsUnknown() {
		return
	}
	if cfg.ID.IsNull() == cfg.ExternalID.IsNull() {
		resp.Diagnostics.AddError("Invalid lookup", "Set exactly one of id and external_id.")
	}
}

func (d *organizationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg organizationDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var (
		org *client.Organization
		err error
	)
	if !cfg.ID.IsNull() {
		org, err = d.client.GetOrganization(ctx, cfg.ID.ValueString())
	} else {
		org, err = d.client.FindOrganizationByExternalID(ctx, cfg.ExternalID.ValueString())
	}
	if err != nil {
		apiError(&resp.Diagnostics, "read organization", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, organizationDataModel{
		ID:             types.StringValue(org.ID),
		ExternalID:     ptrString(org.ExternalID),
		Name:           types.StringValue(org.Name),
		Status:         nullableString(org.Status),
		AllowedIntents: stringSet(org.AllowedIntents),
		ConsentScreen:  nullableString(org.ConsentScreen),
		Metadata:       stringMap(org.Metadata),
		CreatedAt:      nullableString(org.CreatedAt),
	})...)
}

// ---- connection ----

type connectionDataSource struct{ dsBase }

type connectionDataModel struct {
	ID             types.String `tfsdk:"id"`
	OrganizationID types.String `tfsdk:"organization_id"`
	Name           types.String `tfsdk:"name"`
	Type           types.String `tfsdk:"type"`
	State          types.String `tfsdk:"state"`
	SPEntityID     types.String `tfsdk:"sp_entity_id"`
	SPMetadataURL  types.String `tfsdk:"sp_metadata_url"`
	ACSURLs        types.List   `tfsdk:"acs_urls"`
	RoutingDomains types.Set    `tfsdk:"routing_domains"`
	IDPEntityID    types.String `tfsdk:"idp_entity_id"`
	OIDCIssuer     types.String `tfsdk:"oidc_issuer"`
	CreatedAt      types.String `tfsdk:"created_at"`
}

func newConnectionDataSource() datasource.DataSource { return &connectionDataSource{} }

func (d *connectionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_connection"
}

func (d *connectionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Look up an SSO connection by ID, for example to give its SP values to an IdP managed elsewhere.",
		Attributes: map[string]schema.Attribute{
			"id":              schema.StringAttribute{Description: "Connection ID (`conn_…`).", Required: true},
			"organization_id": dsComputed("Organization ID."),
			"name":            dsComputed("Display name."),
			"type":            dsComputed("`saml` or `oidc`."),
			"state":           dsComputed("Connection state."),
			"sp_entity_id":    dsComputed("SP entity ID."),
			"sp_metadata_url": dsComputed("SAML: SP metadata URL."),
			"acs_urls":        schema.ListAttribute{Description: "ACS URLs or redirect URIs, primary first.", ElementType: types.StringType, Computed: true},
			"routing_domains": schema.SetAttribute{Description: "Routed email domains.", ElementType: types.StringType, Computed: true},
			"idp_entity_id":   dsComputed("SAML: IdP entity ID."),
			"oidc_issuer":     dsComputed("OIDC: issuer."),
			"created_at":      dsComputed("Creation time (RFC 3339)."),
		},
	}
}

func (d *connectionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg connectionDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	c, err := d.client.GetConnection(ctx, cfg.ID.ValueString())
	if err != nil {
		apiError(&resp.Diagnostics, "read connection", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, connectionDataModel{
		ID: types.StringValue(c.ID), OrganizationID: nullableString(c.OrganizationID), Name: nullableString(c.Name),
		Type: types.StringValue(c.Type), State: nullableString(c.State), SPEntityID: nullableString(c.SPEntityID),
		SPMetadataURL: nullableString(c.SPMetadataURL), ACSURLs: stringList(c.ACSURLs), RoutingDomains: stringSet(c.RoutingDomains),
		IDPEntityID: ptrString(c.IDPEntityID), OIDCIssuer: ptrString(c.OIDCIssuer), CreatedAt: nullableString(c.CreatedAt),
	})...)
}

// ---- environment ----

type environmentDataSource struct{ dsBase }

func newEnvironmentDataSource() datasource.DataSource { return &environmentDataSource{} }

var environmentAttrs = []string{"id", "project_id", "name", "type", "consent_screen_default", "version_pin", "home_region"}

func (d *environmentDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_environment"
}

func (d *environmentDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The environment the provider's API key belongs to.",
		Attributes: map[string]schema.Attribute{
			"id":                     dsComputed("Environment ID (`env_…`)."),
			"project_id":             dsComputed("Project ID (`proj_…`)."),
			"name":                   dsComputed("Display name."),
			"type":                   dsComputed("`sandbox` or `production`."),
			"consent_screen_default": dsComputed("Default consent screen setting, `on` or `off`."),
			"version_pin":            dsComputed("API version pin, such as `1.0`."),
			"home_region":            dsComputed("Home region."),
			"sign_ins_disabled":      schema.BoolAttribute{Description: "Whether the environment kill switch is on.", Computed: true},
		},
	}
}

func (d *environmentDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	env, err := d.client.GetEnvironment(ctx)
	if err != nil {
		apiError(&resp.Diagnostics, "read environment", err)
		return
	}
	values := map[string]string{
		"id": env.ID, "project_id": env.Project, "name": env.Name, "type": env.Type,
		"consent_screen_default": env.ConsentScreenDefault, "version_pin": env.VersionPin, "home_region": env.HomeRegion,
	}
	for _, name := range environmentAttrs {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, pathRoot(name), nullableString(values[name]))...)
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, pathRoot("sign_ins_disabled"), types.BoolValue(env.SignInsDisabled))...)
}
