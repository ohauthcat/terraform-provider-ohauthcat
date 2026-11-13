// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"ohauthcat.com/terraform-provider-ohauthcat/internal/client"
)

var _ resource.ResourceWithImportState = (*domainResource)(nil)

type domainResource struct{ base }

type domainModel struct {
	ID                 types.String `tfsdk:"id"`
	OrganizationID     types.String `tfsdk:"organization_id"`
	Domain             types.String `tfsdk:"domain"`
	IncludeSubdomains  types.Bool   `tfsdk:"include_subdomains"`
	State              types.String `tfsdk:"state"`
	VerificationRecord types.Object `tfsdk:"verification_record"`
	VerifiedAt         types.String `tfsdk:"verified_at"`
	CreatedAt          types.String `tfsdk:"created_at"`
}

var dnsRecordAttrTypes = map[string]attr.Type{
	"type":  types.StringType,
	"name":  types.StringType,
	"value": types.StringType,
}

func newDomainResource() resource.Resource { return &domainResource{} }

func (r *domainResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_organization_domain"
}

func (r *domainResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A domain an organization claims. Publish `verification_record` in DNS to verify it. " +
			"Import with `<organization_id>/<domain_id>`.",
		Attributes: map[string]schema.Attribute{
			"id":              idAttribute("Domain ID (`dom_…`)."),
			"organization_id": replaceString("Organization ID (`org_…`).", nonEmpty{}),
			"domain":          replaceString("The domain, such as `acme.com`.", nonEmpty{}),
			"include_subdomains": schema.BoolAttribute{
				Description:   "Whether subdomains are covered too.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"state": computedString("`pending`, `verified` or `record_missing`."),
			"verification_record": schema.SingleNestedAttribute{
				Description: "The DNS TXT record that proves ownership.",
				Computed:    true,
				Attributes: map[string]schema.Attribute{
					"type":  computedString("Record type (`TXT`)."),
					"name":  computedString("Record name."),
					"value": computedString("Record value."),
				},
			},
			"verified_at": computedString("When the domain was verified (RFC 3339)."),
			"created_at":  computedStableString("Creation time (RFC 3339)."),
		},
	}
}

func domainToState(d *client.Domain, orgID string) domainModel {
	rec := types.ObjectNull(dnsRecordAttrTypes)
	if d.VerificationRecord != nil {
		rec = types.ObjectValueMust(dnsRecordAttrTypes, map[string]attr.Value{
			"type":  nullableString(d.VerificationRecord.Type),
			"name":  nullableString(d.VerificationRecord.Name),
			"value": nullableString(d.VerificationRecord.Value),
		})
	}
	if d.OrganizationID != "" {
		orgID = d.OrganizationID
	}
	return domainModel{
		ID:                 types.StringValue(d.ID),
		OrganizationID:     types.StringValue(orgID),
		Domain:             types.StringValue(d.Domain),
		IncludeSubdomains:  types.BoolValue(d.IncludeSubdomains),
		State:              nullableString(d.State),
		VerificationRecord: rec,
		VerifiedAt:         ptrString(d.VerifiedAt),
		CreatedAt:          nullableString(d.CreatedAt),
	}
}

func (r *domainResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan domainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d, err := r.client.CreateDomain(ctx, plan.OrganizationID.ValueString(), client.DomainCreate{
		Domain:            plan.Domain.ValueString(),
		IncludeSubdomains: optBool(plan.IncludeSubdomains),
	})
	if err != nil {
		apiError(&resp.Diagnostics, "create organization domain", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, domainToState(d, plan.OrganizationID.ValueString()))...)
}

func (r *domainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state domainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d, err := r.client.GetDomain(ctx, state.OrganizationID.ValueString(), state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "read organization domain", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, domainToState(d, state.OrganizationID.ValueString()))...)
}

func (r *domainResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state domainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	include := state.IncludeSubdomains.ValueBool()
	if b := optBool(plan.IncludeSubdomains); b != nil {
		include = *b
	}
	d, err := r.client.UpdateDomain(ctx, state.OrganizationID.ValueString(), state.ID.ValueString(), include)
	if err != nil {
		apiError(&resp.Diagnostics, "update organization domain", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, domainToState(d, state.OrganizationID.ValueString()))...)
}

func (r *domainResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state domainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteDomain(ctx, state.OrganizationID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		apiError(&resp.Diagnostics, "delete organization domain", err)
	}
}

func (r *domainResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	org, dom, ok := strings.Cut(req.ID, "/")
	if !ok || org == "" || dom == "" {
		resp.Diagnostics.AddError("Invalid import ID", "Use <organization_id>/<domain_id>, for example org_…/dom_….")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("organization_id"), org)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), dom)...)
}
