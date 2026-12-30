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
	"github.com/hashicorp/terraform-plugin-framework/types"

	"ohauthcat.com/terraform-provider-ohauthcat/internal/client"
)

var _ resource.ResourceWithImportState = (*signInPolicyResource)(nil)

var policyKinds = []string{"force_sso", "session", "idp_initiated", "jit", "expression", "guest_sso"}

type signInPolicyResource struct{ base }

type signInPolicyModel struct {
	ID             types.String `tfsdk:"id"`
	OrganizationID types.String `tfsdk:"organization_id"`
	Kind           types.String `tfsdk:"kind"`
	Config         types.String `tfsdk:"config"`
	Exclusions     types.Set    `tfsdk:"exclusions"`
	CreatedAt      types.String `tfsdk:"created_at"`
}

func newSignInPolicyResource() resource.Resource { return &signInPolicyResource{} }

func (r *signInPolicyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sign_in_policy"
}

func (r *signInPolicyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A sign-in policy for the environment or one organization: forced SSO, session length, IdP-initiated sign-in, JIT provisioning or allow/deny expressions.",
		Attributes: map[string]schema.Attribute{
			"id":              idAttribute("Policy ID (`pol_…`)."),
			"organization_id": optReplaceString("Organization ID (`org_…`); leave it out for an environment-wide policy.", false, nonEmpty{}),
			"kind":            replaceString("Policy kind: "+joinValues(policyKinds)+".", oneOf(policyKinds)),
			"config": schema.StringAttribute{
				Description: "The kind's configuration as JSON (use `jsonencode`). Keys: `domains`, `max_age_seconds`, `allow`, " +
					"`verified_domain_email`, `idp_groups`, `scim_groups`, `rules` (each `{action, expr}`).",
				Required:   true,
				Validators: validators(jsonOf[client.PolicyConfig]{what: "policy config object"}),
			},
			"exclusions": schema.SetAttribute{
				Description:   "Users or groups excluded from the policy.",
				ElementType:   types.StringType,
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
			"created_at": computedStableString("Creation time (RFC 3339)."),
		},
	}
}

func policyToState(p *client.Policy, prior signInPolicyModel, diags *diagsT) signInPolicyModel {
	cfg, err := canonicalJSON(p.Config)
	if err != nil {
		diags.AddError("Encode policy config", err.Error())
	}
	return signInPolicyModel{
		ID:             types.StringValue(p.ID),
		OrganizationID: nullableString(p.Organization),
		Kind:           types.StringValue(p.Kind),
		Config:         keepEquivalentJSON[client.PolicyConfig](prior.Config, cfg),
		Exclusions:     stringSet(p.Exclusions),
		CreatedAt:      nullableString(p.CreatedAt),
	}
}

func parsePolicyConfig(v types.String, diags *diagsT) client.PolicyConfig {
	var cfg client.PolicyConfig
	if err := decodeStrict(v.ValueString(), &cfg); err != nil {
		diags.AddAttributeError(path.Root("config"), "Invalid JSON", err.Error())
	}
	return cfg
}

func (r *signInPolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan signInPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in := client.PolicyCreate{
		Organization: strValue(plan.OrganizationID),
		Kind:         plan.Kind.ValueString(),
		Config:       parsePolicyConfig(plan.Config, &resp.Diagnostics),
		Exclusions:   setStrings(ctx, plan.Exclusions, &resp.Diagnostics),
	}
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := r.client.CreatePolicy(ctx, in)
	if err != nil {
		apiError(&resp.Diagnostics, "create sign-in policy", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, policyToState(p, plan, &resp.Diagnostics))...)
}

func (r *signInPolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state signInPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := r.client.GetPolicy(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "read sign-in policy", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, policyToState(p, state, &resp.Diagnostics))...)
}

func (r *signInPolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state signInPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg := parsePolicyConfig(plan.Config, &resp.Diagnostics)
	in := client.PolicyUpdate{Config: &cfg}
	if !plan.Exclusions.IsUnknown() && !plan.Exclusions.IsNull() {
		ex := setStrings(ctx, plan.Exclusions, &resp.Diagnostics)
		in.Exclusions = &ex
	}
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := r.client.UpdatePolicy(ctx, state.ID.ValueString(), in)
	if err != nil {
		apiError(&resp.Diagnostics, "update sign-in policy", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, policyToState(p, plan, &resp.Diagnostics))...)
}

func (r *signInPolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state signInPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeletePolicy(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		apiError(&resp.Diagnostics, "delete sign-in policy", err)
	}
}

func (r *signInPolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
