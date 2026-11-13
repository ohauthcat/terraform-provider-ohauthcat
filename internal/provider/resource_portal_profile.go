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
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"ohauthcat.com/terraform-provider-ohauthcat/internal/client"
)

var _ resource.ResourceWithImportState = (*portalProfileResource)(nil)

type portalProfileResource struct{ base }

type portalProfileModel struct {
	ID                 types.String `tfsdk:"id"`
	Name               types.String `tfsdk:"name"`
	AllowedIDPs        types.Set    `tfsdk:"allowed_idps"`
	AllowedFeatures    types.Set    `tfsdk:"allowed_features"`
	RequiredAttributes types.Set    `tfsdk:"required_attributes"`
	CreatedAt          types.String `tfsdk:"created_at"`
}

func newPortalProfileResource() resource.Resource { return &portalProfileResource{} }

func (r *portalProfileResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_portal_profile"
}

func (r *portalProfileResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A setup-portal profile: which IdPs and features an IT admin is offered, and which attributes they must map.",
		Attributes: map[string]schema.Attribute{
			"id": idAttribute("Portal profile ID (`pprof_…`)."),
			"name": schema.StringAttribute{
				Description: "Name, 1–200 characters.",
				Required:    true,
				Validators:  validators(nonEmpty{}),
			},
			"allowed_idps": schema.SetAttribute{
				Description: "IdPs offered (at least one): " + joinValues(catalogueIDPs) + ".",
				ElementType: types.StringType,
				Required:    true,
				Validators:  []validator.Set{setNotEmpty{}, setOf(catalogueIDPs)},
			},
			"allowed_features": schema.SetAttribute{
				Description: "Features offered: `sso`, `dsync` (at least one).",
				ElementType: types.StringType,
				Required:    true,
				Validators:  []validator.Set{setNotEmpty{}, setOf{"sso", "dsync"}},
			},
			"required_attributes": schema.SetAttribute{
				Description:   "Attributes the IT admin must map. Defaults to none.",
				ElementType:   types.StringType,
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
			"created_at": computedStableString("Creation time (RFC 3339)."),
		},
	}
}

func portalProfileToState(p *client.PortalProfile) portalProfileModel {
	return portalProfileModel{
		ID:                 types.StringValue(p.ID),
		Name:               types.StringValue(p.Name),
		AllowedIDPs:        stringSet(p.AllowedIDPs),
		AllowedFeatures:    stringSet(p.AllowedFeatures),
		RequiredAttributes: stringSet(p.RequiredAttributes),
		CreatedAt:          nullableString(p.CreatedAt),
	}
}

func (r *portalProfileResource) config(ctx context.Context, plan portalProfileModel, diags *diagsT) client.PortalProfileConfig {
	req := setStrings(ctx, plan.RequiredAttributes, diags)
	if req == nil {
		req = []string{}
	}
	return client.PortalProfileConfig{
		Name:               plan.Name.ValueString(),
		AllowedIDPs:        setStrings(ctx, plan.AllowedIDPs, diags),
		AllowedFeatures:    setStrings(ctx, plan.AllowedFeatures, diags),
		RequiredAttributes: req,
	}
}

func (r *portalProfileResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan portalProfileModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	in := r.config(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := r.client.CreatePortalProfile(ctx, in)
	if err != nil {
		apiError(&resp.Diagnostics, "create portal profile", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, portalProfileToState(p))...)
}

func (r *portalProfileResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state portalProfileModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := r.client.GetPortalProfile(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "read portal profile", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, portalProfileToState(p))...)
}

func (r *portalProfileResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state portalProfileModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	in := r.config(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := r.client.ReplacePortalProfile(ctx, state.ID.ValueString(), in)
	if err != nil {
		apiError(&resp.Diagnostics, "update portal profile", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, portalProfileToState(p))...)
}

func (r *portalProfileResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state portalProfileModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeletePortalProfile(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		apiError(&resp.Diagnostics, "delete portal profile", err)
	}
}

func (r *portalProfileResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
