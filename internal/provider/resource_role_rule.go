// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"ohauthcat.com/terraform-provider-ohauthcat/internal/client"
)

var _ resource.ResourceWithImportState = (*roleRuleResource)(nil)

var roleRuleKinds = []string{"group", "domain", "connection"}

type roleRuleResource struct{ base }

type roleRuleModel struct {
	ID             types.String `tfsdk:"id"`
	OrganizationID types.String `tfsdk:"organization_id"`
	Kind           types.String `tfsdk:"kind"`
	Match          types.Object `tfsdk:"match"`
	Role           types.String `tfsdk:"role"`
	Priority       types.Int64  `tfsdk:"priority"`
	Condition      types.Object `tfsdk:"condition"`
	CreatedAt      types.String `tfsdk:"created_at"`
}

type roleRuleMatchModel struct {
	IDPGroup   types.String `tfsdk:"idp_group"`
	SCIMGroup  types.String `tfsdk:"scim_group"`
	Domain     types.String `tfsdk:"domain"`
	Connection types.String `tfsdk:"connection"`
}

type roleRuleConditionModel struct {
	Action     types.String `tfsdk:"action"`
	Expression types.String `tfsdk:"expression"`
}

var roleRuleMatchAttrTypes = map[string]attr.Type{
	"idp_group": types.StringType, "scim_group": types.StringType, "domain": types.StringType, "connection": types.StringType,
}

var roleRuleConditionAttrTypes = map[string]attr.Type{"action": types.StringType, "expression": types.StringType}

func newRoleRuleResource() resource.Resource { return &roleRuleResource{} }

func (r *roleRuleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_role_assignment_rule"
}

func optStringAttr(desc string) schema.StringAttribute {
	return schema.StringAttribute{Description: desc, Optional: true, Validators: validators(nonEmpty{})}
}

func (r *roleRuleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A role assignment rule: users who match get `role` in the profile your app receives. Lower `priority` wins.",
		Attributes: map[string]schema.Attribute{
			"id":              idAttribute("Role rule ID (`rrule_…`)."),
			"organization_id": optReplaceString("Organization ID (`org_…`); leave it out for an environment-wide rule.", false, nonEmpty{}),
			"kind":            replaceString("Rule kind: "+joinValues(roleRuleKinds)+".", oneOf(roleRuleKinds)),
			"match": schema.SingleNestedAttribute{
				Description: "What the rule matches; set the field that fits `kind`.",
				Required:    true,
				Attributes: map[string]schema.Attribute{
					"idp_group":  optStringAttr("An IdP group name (kind `group`)."),
					"scim_group": optStringAttr("A directory group ID, `dgrp_…` (kind `group`)."),
					"domain":     optStringAttr("An email domain (kind `domain`)."),
					"connection": optStringAttr("A connection ID, `conn_…` (kind `connection`)."),
				},
			},
			"role": schema.StringAttribute{
				Description: "The role to assign, 1–128 characters.",
				Required:    true,
				Validators:  validators(nonEmpty{}),
			},
			"priority": schema.Int64Attribute{
				Description: "Evaluation order; lower values win.",
				Required:    true,
			},
			"condition": schema.SingleNestedAttribute{
				Description: "An optional extra allow or deny condition. Removing it clears the condition.",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"action": schema.StringAttribute{Description: "`allow` or `deny`.", Required: true, Validators: validators(oneOf{"allow", "deny"})},
					"expression": schema.StringAttribute{
						Description: "The expression as JSON (use `jsonencode`): `{kind, attribute, operator, values, children}`.",
						Required:    true,
						Validators:  validators(jsonOf[client.PolicyExpression]{what: "policy expression object"}),
					},
				},
			},
			"created_at": computedStableString("Creation time (RFC 3339)."),
		},
	}
}

func roleRuleToState(rr *client.RoleRule, prior roleRuleModel, diags *diagsT) roleRuleModel {
	m := roleRuleModel{
		ID:             types.StringValue(rr.ID),
		OrganizationID: nullableString(rr.Organization),
		Kind:           types.StringValue(rr.Kind),
		Match: types.ObjectValueMust(roleRuleMatchAttrTypes, map[string]attr.Value{
			"idp_group":  nullableString(rr.Match.IDPGroup),
			"scim_group": nullableString(rr.Match.SCIMGroup),
			"domain":     nullableString(rr.Match.Domain),
			"connection": nullableString(rr.Match.Connection),
		}),
		Role:      types.StringValue(rr.Role),
		Priority:  types.Int64Value(rr.Priority),
		Condition: types.ObjectNull(roleRuleConditionAttrTypes),
		CreatedAt: nullableString(rr.CreatedAt),
	}
	if rr.Condition != nil {
		expr, err := canonicalJSON(rr.Condition.Expr)
		if err != nil {
			diags.AddError("Encode role rule condition", err.Error())
		}
		priorExpr := types.StringNull()
		if !prior.Condition.IsNull() && !prior.Condition.IsUnknown() {
			if v, ok := prior.Condition.Attributes()["expression"].(types.String); ok {
				priorExpr = v
			}
		}
		m.Condition = types.ObjectValueMust(roleRuleConditionAttrTypes, map[string]attr.Value{
			"action":     types.StringValue(rr.Condition.Action),
			"expression": keepEquivalentJSON[client.PolicyExpression](priorExpr, expr),
		})
	}
	return m
}

func (r *roleRuleResource) parts(ctx context.Context, plan roleRuleModel, diags *diagsT) (client.RoleRuleMatch, *client.PolicyRule) {
	var mm roleRuleMatchModel
	diags.Append(plan.Match.As(ctx, &mm, basetypes.ObjectAsOptions{})...)
	match := client.RoleRuleMatch{
		IDPGroup: strValue(mm.IDPGroup), SCIMGroup: strValue(mm.SCIMGroup),
		Domain: strValue(mm.Domain), Connection: strValue(mm.Connection),
	}
	if plan.Condition.IsNull() || plan.Condition.IsUnknown() {
		return match, nil
	}
	var cm roleRuleConditionModel
	diags.Append(plan.Condition.As(ctx, &cm, basetypes.ObjectAsOptions{})...)
	cond := &client.PolicyRule{Action: cm.Action.ValueString()}
	if err := decodeStrict(cm.Expression.ValueString(), &cond.Expr); err != nil {
		diags.AddAttributeError(path.Root("condition").AtName("expression"), "Invalid JSON", err.Error())
	}
	return match, cond
}

func (r *roleRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan roleRuleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	match, cond := r.parts(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	rr, err := r.client.CreateRoleRule(ctx, client.RoleRuleCreate{
		Organization: strValue(plan.OrganizationID),
		Kind:         plan.Kind.ValueString(),
		Match:        match,
		Role:         plan.Role.ValueString(),
		Priority:     plan.Priority.ValueInt64(),
		Condition:    cond,
	})
	if err != nil {
		apiError(&resp.Diagnostics, "create role assignment rule", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, roleRuleToState(rr, plan, &resp.Diagnostics))...)
}

func (r *roleRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state roleRuleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	rr, err := r.client.GetRoleRule(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "read role assignment rule", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, roleRuleToState(rr, state, &resp.Diagnostics))...)
}

func (r *roleRuleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state roleRuleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	match, cond := r.parts(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	role, prio := plan.Role.ValueString(), plan.Priority.ValueInt64()
	in := client.RoleRuleUpdate{Match: &match, Role: &role, Priority: &prio, Condition: cond}
	if cond == nil && !state.Condition.IsNull() {
		clearCondition := true
		in.ClearCondition = &clearCondition
	}
	rr, err := r.client.UpdateRoleRule(ctx, state.ID.ValueString(), in)
	if err != nil {
		apiError(&resp.Diagnostics, "update role assignment rule", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, roleRuleToState(rr, plan, &resp.Diagnostics))...)
}

func (r *roleRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state roleRuleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteRoleRule(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		apiError(&resp.Diagnostics, "delete role assignment rule", err)
	}
}

func (r *roleRuleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
