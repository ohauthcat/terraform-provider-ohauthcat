// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"ohauthcat.com/terraform-provider-ohauthcat/internal/client"
)

var (
	_ resource.ResourceWithImportState = (*organizationResource)(nil)
	_ resource.ResourceWithConfigure   = (*organizationResource)(nil)
)

var intentValues = []string{"sso", "dsync", "domain_verification", "edit_connection", "migration", "log_streams", "encryption_keys", "audit_logs"}

type organizationResource struct{ base }

type organizationModel struct {
	ID             types.String `tfsdk:"id"`
	Name           types.String `tfsdk:"name"`
	ExternalID     types.String `tfsdk:"external_id"`
	AllowedIntents types.Set    `tfsdk:"allowed_intents"`
	ConsentScreen  types.String `tfsdk:"consent_screen"`
	Metadata       types.Map    `tfsdk:"metadata"`
	Status         types.String `tfsdk:"status"`
	CreatedAt      types.String `tfsdk:"created_at"`
}

func newOrganizationResource() resource.Resource { return &organizationResource{} }

func (r *organizationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_organization"
}

func (r *organizationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "An organization: one of your customers, whose IT admin connects their identity provider.",
		Attributes: map[string]schema.Attribute{
			"id": idAttribute("Organization ID (`org_…`)."),
			"name": schema.StringAttribute{
				Description: "Display name, 1–200 characters.",
				Required:    true,
				Validators:  validators(nonEmpty{}),
			},
			"external_id": schema.StringAttribute{
				Description: "Your own identifier for the organization. Removing it clears it.",
				Optional:    true,
				Validators:  validators(nonEmpty{}),
			},
			"allowed_intents": schema.SetAttribute{
				Description: "Setup-portal intents the organization may use: " + joinValues(intentValues) + ". Defaults to the API's default.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Validators:  []validator.Set{setOf(intentValues)},
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.UseStateForUnknown(),
				},
			},
			"consent_screen": schema.StringAttribute{
				Description: "Consent screen override: `environment_default`, `on` or `off`.",
				Optional:    true,
				Computed:    true,
				Validators:  validators(oneOf{"environment_default", "on", "off"}),
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"metadata": schema.MapAttribute{
				Description: "Up to 50 string key-value pairs (values at most 500 characters).",
				ElementType: types.StringType,
				Optional:    true,
			},
			"status":     computedString("`active` or `inactive`."),
			"created_at": computedStableString("Creation time (RFC 3339)."),
		},
	}
}

func (r *organizationResource) toState(o *client.Organization, prior organizationModel) organizationModel {
	m := organizationModel{
		ID:             types.StringValue(o.ID),
		Name:           types.StringValue(o.Name),
		ExternalID:     ptrString(o.ExternalID),
		AllowedIntents: stringSet(o.AllowedIntents),
		ConsentScreen:  nullableString(o.ConsentScreen),
		Status:         nullableString(o.Status),
		CreatedAt:      nullableString(o.CreatedAt),
	}
	if len(o.Metadata) == 0 && (prior.Metadata.IsNull() || prior.Metadata.IsUnknown()) {
		m.Metadata = types.MapNull(types.StringType)
	} else {
		m.Metadata = stringMap(o.Metadata)
	}
	return m
}

func (r *organizationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan organizationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in := client.OrganizationCreate{
		Name:           plan.Name.ValueString(),
		ExternalID:     optString(plan.ExternalID),
		AllowedIntents: setStrings(ctx, plan.AllowedIntents, &resp.Diagnostics),
		ConsentScreen:  optString(plan.ConsentScreen),
		Metadata:       mapStrings(ctx, plan.Metadata, &resp.Diagnostics),
	}
	if resp.Diagnostics.HasError() {
		return
	}
	org, err := r.client.CreateOrganization(ctx, in)
	if err != nil {
		apiError(&resp.Diagnostics, "create organization", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, r.toState(org, plan))...)
}

func (r *organizationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state organizationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	org, err := r.client.GetOrganization(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "read organization", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, r.toState(org, state))...)
}

func (r *organizationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state organizationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in := client.OrganizationUpdate{Name: optString(plan.Name), ConsentScreen: optString(plan.ConsentScreen)}
	switch {
	case !plan.ExternalID.IsNull():
		in.ExternalID = client.Value(plan.ExternalID.ValueString())
	case !state.ExternalID.IsNull():
		in.ExternalID = client.Null[string]()
	}
	if !plan.AllowedIntents.IsUnknown() && !plan.AllowedIntents.IsNull() {
		intents := setStrings(ctx, plan.AllowedIntents, &resp.Diagnostics)
		in.AllowedIntents = &intents
	}
	md := mapStrings(ctx, plan.Metadata, &resp.Diagnostics)
	if md == nil {
		md = map[string]string{}
	}
	in.Metadata = &md
	if resp.Diagnostics.HasError() {
		return
	}
	org, err := r.client.UpdateOrganization(ctx, state.ID.ValueString(), in)
	if err != nil {
		apiError(&resp.Diagnostics, "update organization", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, r.toState(org, plan))...)
}

func (r *organizationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state organizationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteOrganization(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		apiError(&resp.Diagnostics, "delete organization", err)
	}
}

func (r *organizationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
