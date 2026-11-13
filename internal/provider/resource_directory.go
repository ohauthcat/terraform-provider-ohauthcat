// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"ohauthcat.com/terraform-provider-ohauthcat/internal/client"
)

var _ resource.ResourceWithImportState = (*directoryResource)(nil)

var directoryProviders = []string{"okta", "entra", "google", "onelogin", "jumpcloud", "generic", "cyberark", "pingfederate", "rippling", "sailpoint", "csv", "bamboohr", "rippling_hris", "google_admin_sdk", "sftp_csv", "workday", "hibob", "personio", "gusto"}

type directoryResource struct{ base }

type directoryModel struct {
	ID             types.String `tfsdk:"id"`
	OrganizationID types.String `tfsdk:"organization_id"`
	Name           types.String `tfsdk:"name"`
	Provider       types.String `tfsdk:"idp"`
	State          types.String `tfsdk:"state"`
	SCIMBaseURL    types.String `tfsdk:"scim_base_url"`
	SCIMToken      types.String `tfsdk:"scim_token"`
	CreatedAt      types.String `tfsdk:"created_at"`
}

func newDirectoryResource() resource.Resource { return &directoryResource{} }

func (r *directoryResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_directory"
}

func (r *directoryResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A directory that syncs an organization's users and groups, pushed by SCIM or pulled from an HRIS, Google Workspace, SFTP or CSV source. Only SCIM directories have `scim_base_url` and `scim_token`.",
		Attributes: map[string]schema.Attribute{
			"id":              idAttribute("Directory ID (`dir_…`)."),
			"organization_id": replaceString("Organization ID (`org_…`).", nonEmpty{}),
			"idp": replaceString("Directory provider (the API's `provider`): "+joinValues(directoryProviders)+". "+
				"`google` is Google Workspace (SCIM, beta): Google pushes people (never groups) from the custom SAML app's Autoprovisioning, "+
				"which only Workspaces admitted to Google's beta see; people on secondary domains are not sent and auth is bearer token only. "+
				"`google_admin_sdk` (Connect Google) is the recommended Google Workspace source: it syncs people and groups and works in every Workspace.", oneOf(directoryProviders)),
			"name": schema.StringAttribute{
				Description: "Display name. Removing it clears the name.",
				Optional:    true,
				Validators:  validators(nonEmpty{}),
			},
			"state":         computedString("`awaiting_first_request` (a SCIM directory with no SCIM request yet), `awaiting_first_sync` (a pulled or CSV directory with no successful sync yet), `active` or `inactive`."),
			"scim_base_url": computedStableString("The SCIM base URL to give the IdP. Null for pulled and CSV directories, which have no SCIM endpoint."),
			"scim_token": schema.StringAttribute{
				Description:   "The SCIM bearer token, returned only when a SCIM directory is created (null after an import, and always null for pulled and CSV directories). Stored in state; treat state as secret.",
				Computed:      true,
				Sensitive:     true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_at": computedStableString("Creation time (RFC 3339)."),
		},
	}
}

func directoryToState(d *client.Directory, prior directoryModel) directoryModel {
	m := prior
	m.ID = types.StringValue(d.ID)
	m.OrganizationID = types.StringValue(d.OrganizationID)
	m.Name = nullableString(d.Name)
	m.Provider = types.StringValue(d.Provider)
	m.State = nullableString(d.State)
	m.SCIMBaseURL = nullableString(d.SCIMBaseURL)
	m.CreatedAt = nullableString(d.CreatedAt)
	if m.SCIMToken.IsUnknown() {
		m.SCIMToken = types.StringNull()
	}
	return m
}

func (r *directoryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan directoryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	creds, err := r.client.CreateDirectory(ctx, client.DirectoryCreate{
		Organization: plan.OrganizationID.ValueString(),
		Name:         strValue(plan.Name),
		Provider:     plan.Provider.ValueString(),
	})
	if err != nil {
		apiError(&resp.Diagnostics, "create directory", err)
		return
	}
	plan.SCIMToken = nullableString(creds.Token)
	resp.Diagnostics.Append(resp.State.Set(ctx, directoryToState(&creds.Directory, plan))...)
}

func (r *directoryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state directoryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d, err := r.client.GetDirectory(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "read directory", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, directoryToState(d, state))...)
}

func (r *directoryResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state directoryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The API documents "" as the way to clear a directory name.
	d, err := r.client.UpdateDirectoryName(ctx, state.ID.ValueString(), strValue(plan.Name))
	if err != nil {
		apiError(&resp.Diagnostics, "update directory", err)
		return
	}
	plan.SCIMToken = state.SCIMToken
	resp.Diagnostics.Append(resp.State.Set(ctx, directoryToState(d, plan))...)
}

func (r *directoryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state directoryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteDirectory(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		apiError(&resp.Diagnostics, "delete directory", err)
	}
}

func (r *directoryResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
