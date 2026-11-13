// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"ohauthcat.com/terraform-provider-ohauthcat/internal/client"
)

var _ resource.ResourceWithImportState = (*webhookEndpointResource)(nil)

type webhookEndpointResource struct{ base }

type webhookEndpointModel struct {
	ID        types.String `tfsdk:"id"`
	URL       types.String `tfsdk:"url"`
	Events    types.Set    `tfsdk:"events"`
	Format    types.String `tfsdk:"format"`
	Version   types.String `tfsdk:"version"`
	Enabled   types.Bool   `tfsdk:"enabled"`
	Secret    types.String `tfsdk:"secret"`
	CreatedAt types.String `tfsdk:"created_at"`
}

func newWebhookEndpointResource() resource.Resource { return &webhookEndpointResource{} }

func (r *webhookEndpointResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_webhook_endpoint"
}

func (r *webhookEndpointResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A webhook endpoint that receives signed event deliveries.",
		Attributes: map[string]schema.Attribute{
			"id": idAttribute("Webhook endpoint ID (`whep_…`)."),
			"url": schema.StringAttribute{
				Description: "HTTPS URL that receives deliveries.",
				Required:    true,
				Validators:  validators(nonEmpty{}),
			},
			"events": schema.SetAttribute{
				Description: "Event types to deliver (at least one), such as `connection.activated`.",
				ElementType: types.StringType,
				Required:    true,
				Validators:  []validator.Set{setNotEmpty{}},
			},
			"format": schema.StringAttribute{
				Description:   "Delivery format, `native` (default) or `workos`.",
				Optional:      true,
				Computed:      true,
				Validators:    validators(oneOf{"native", "workos"}),
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"version": schema.StringAttribute{
				Description:   "API version of the payloads, such as `1.0`. Defaults to the environment's pin.",
				Optional:      true,
				Computed:      true,
				Validators:    validators(nonEmpty{}),
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"enabled": schema.BoolAttribute{
				Description:   "Whether deliveries are sent. Defaults to true.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"secret": schema.StringAttribute{
				Description:   "The signing secret, returned only when the endpoint is created (empty after an import). Stored in state; treat state as secret.",
				Computed:      true,
				Sensitive:     true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_at": computedStableString("Creation time (RFC 3339)."),
		},
	}
}

func webhookToState(e *client.WebhookEndpoint, prior webhookEndpointModel) webhookEndpointModel {
	m := prior
	m.ID = types.StringValue(e.ID)
	m.URL = types.StringValue(e.URL)
	m.Events = stringSet(e.Events)
	m.Format = nullableString(e.Format)
	m.Version = nullableString(e.Version)
	m.Enabled = types.BoolValue(e.Enabled)
	m.CreatedAt = nullableString(e.CreatedAt)
	if m.Secret.IsUnknown() {
		m.Secret = types.StringNull()
	}
	return m
}

func (r *webhookEndpointResource) input(ctx context.Context, plan webhookEndpointModel, diags *diagsT) client.WebhookEndpointInput {
	return client.WebhookEndpointInput{
		Format:  optString(plan.Format),
		URL:     optString(plan.URL),
		Events:  setStrings(ctx, plan.Events, diags),
		Version: optString(plan.Version),
		Enabled: optBool(plan.Enabled),
	}
}

func (r *webhookEndpointResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan webhookEndpointModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	in := r.input(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.client.CreateWebhookEndpoint(ctx, in)
	if err != nil {
		apiError(&resp.Diagnostics, "create webhook endpoint", err)
		return
	}
	plan.Secret = nullableString(out.Secret)
	resp.Diagnostics.Append(resp.State.Set(ctx, webhookToState(&out.Endpoint, plan))...)
}

func (r *webhookEndpointResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state webhookEndpointModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	e, err := r.client.GetWebhookEndpoint(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "read webhook endpoint", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, webhookToState(e, state))...)
}

func (r *webhookEndpointResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state webhookEndpointModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	in := r.input(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	e, err := r.client.UpdateWebhookEndpoint(ctx, state.ID.ValueString(), in)
	if err != nil {
		apiError(&resp.Diagnostics, "update webhook endpoint", err)
		return
	}
	plan.Secret = state.Secret
	resp.Diagnostics.Append(resp.State.Set(ctx, webhookToState(e, plan))...)
}

func (r *webhookEndpointResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state webhookEndpointModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteWebhookEndpoint(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		apiError(&resp.Diagnostics, "delete webhook endpoint", err)
	}
}

func (r *webhookEndpointResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
