// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"ohauthcat.com/terraform-provider-ohauthcat/internal/client"
)

var _ resource.ResourceWithImportState = (*customDomainResource)(nil)

var customDomainTypes = []string{"portal", "broker", "scim", "email", "signin", "broker_scim"}

type customDomainResource struct{ base }

type customDomainModel struct {
	ID          types.String `tfsdk:"id"`
	Type        types.String `tfsdk:"type"`
	Hostname    types.String `tfsdk:"hostname"`
	SPFRecord   types.String `tfsdk:"spf_record"`
	DKIMRecords types.List   `tfsdk:"dkim_records"`
	State       types.String `tfsdk:"state"`
	DNSRecords  types.List   `tfsdk:"dns_records"`
	CreatedAt   types.String `tfsdk:"created_at"`
}

type dnsRecordModel struct {
	Type  types.String `tfsdk:"type"`
	Name  types.String `tfsdk:"name"`
	Value types.String `tfsdk:"value"`
}

var dnsRecordObjectType = types.ObjectType{AttrTypes: dnsRecordAttrTypes}

func newCustomDomainResource() resource.Resource { return &customDomainResource{} }

func (r *customDomainResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_custom_domain"
}

func (r *customDomainResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A custom hostname for the setup portal, SSO broker, SCIM endpoint, email sender or hosted sign-in app " +
			"(`signin`, Pro and above; once verified it is accepted as a sign-in API and passkey origin for its own environment; `broker_scim`, Business and above, serves sign-in and SCIM on one hostname, " +
			"as a self-hosted Polis did: paths under `/scim/` and the legacy SCIM base paths of imported directories reach SCIM only). " +
			"Publish `dns_records`, then verify it. The API has no update, so every change replaces it.",
		Attributes: map[string]schema.Attribute{
			"id":         idAttribute("Custom domain ID (`cdom_…`)."),
			"type":       replaceString("What the hostname serves: "+joinValues(customDomainTypes)+".", oneOf(customDomainTypes)),
			"hostname":   replaceString("The hostname, such as `sso.acme.com`.", nonEmpty{}),
			"spf_record": notReturnedReplaceString("Email only: the exact SPF TXT value to verify.", nonEmpty{}),
			"dkim_records": schema.ListNestedAttribute{
				Description: "Email only: 1–3 DKIM records to verify. Changing them replaces the resource.",
				Optional:    true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"type":  schema.StringAttribute{Description: "`CNAME` or `TXT`.", Required: true, Validators: validators(oneOf{"CNAME", "TXT"})},
					"name":  schema.StringAttribute{Description: "Record name.", Required: true, Validators: validators(nonEmpty{})},
					"value": schema.StringAttribute{Description: "Record value.", Required: true, Validators: validators(nonEmpty{})},
				}},
				PlanModifiers: []planmodifier.List{listplanmodifier.RequiresReplaceIf(
					func(ctx context.Context, req planmodifier.ListRequest, resp *listplanmodifier.RequiresReplaceIfFuncResponse) {
						resp.RequiresReplace = !recordingAfterImport(ctx, req.StateValue, req.Private)
					}, adoptDescription, adoptDescription)},
			},
			"state": computedString("`pending`, `active` or `failed`."),
			"dns_records": schema.ListNestedAttribute{
				Description: "The DNS records to publish.",
				Computed:    true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"type":  computedString("Record type."),
					"name":  computedString("Record name."),
					"value": computedString("Record value."),
				}},
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			},
			"created_at": computedStableString("Creation time (RFC 3339)."),
		},
	}
}

func dnsRecordList(recs []client.DNSRecord) types.List {
	elems := make([]attr.Value, 0, len(recs))
	for _, r := range recs {
		elems = append(elems, types.ObjectValueMust(dnsRecordAttrTypes, map[string]attr.Value{
			"type": types.StringValue(r.Type), "name": types.StringValue(r.Name), "value": types.StringValue(r.Value),
		}))
	}
	return types.ListValueMust(dnsRecordObjectType, elems)
}

func customDomainToState(d *client.CustomDomain, prior customDomainModel) customDomainModel {
	m := prior
	m.ID = types.StringValue(d.ID)
	m.Type = types.StringValue(d.Type)
	m.Hostname = types.StringValue(d.Hostname)
	m.State = nullableString(d.State)
	m.DNSRecords = dnsRecordList(d.DNSRecords)
	m.CreatedAt = nullableString(d.CreatedAt)
	if m.DKIMRecords.IsUnknown() {
		m.DKIMRecords = types.ListNull(dnsRecordObjectType)
	}
	return m
}

func (r *customDomainResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan customDomainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in := client.CustomDomainCreate{Type: plan.Type.ValueString(), Hostname: plan.Hostname.ValueString(), SPFRecord: strValue(plan.SPFRecord)}
	if !plan.DKIMRecords.IsNull() && !plan.DKIMRecords.IsUnknown() {
		var recs []dnsRecordModel
		resp.Diagnostics.Append(plan.DKIMRecords.ElementsAs(ctx, &recs, false)...)
		for _, rec := range recs {
			in.DKIMRecords = append(in.DKIMRecords, client.DNSRecord{Type: rec.Type.ValueString(), Name: rec.Name.ValueString(), Value: rec.Value.ValueString()})
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	d, err := r.client.CreateCustomDomain(ctx, in)
	if err != nil {
		apiError(&resp.Diagnostics, "create custom domain", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, customDomainToState(d, plan))...)
}

func (r *customDomainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state customDomainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d, err := r.client.GetCustomDomain(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "read custom domain", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, customDomainToState(d, state))...)
}

// Update is never called with a change: every attribute requires replacement.
// After an import it records the email records, which the API never returns.
func (r *customDomainResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan customDomainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d, err := r.client.GetCustomDomain(ctx, plan.ID.ValueString())
	if err != nil {
		apiError(&resp.Diagnostics, "read custom domain", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, customDomainToState(d, plan))...)
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, adoptKey, nil)...)
}

func (r *customDomainResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state customDomainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteCustomDomain(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		apiError(&resp.Diagnostics, "delete custom domain", err)
	}
}

func (r *customDomainResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, adoptKey, []byte("true"))...)
}
