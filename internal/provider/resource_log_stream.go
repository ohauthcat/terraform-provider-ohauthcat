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

var _ resource.ResourceWithImportState = (*logStreamResource)(nil)

var logStreamTypes = []string{"datadog", "splunk_hec", "http", "s3"}

type logStreamResource struct{ base }

type logStreamModel struct {
	ID              types.String `tfsdk:"id"`
	Type            types.String `tfsdk:"type"`
	Endpoint        types.String `tfsdk:"endpoint"`
	Token           types.String `tfsdk:"token"`
	DeliveryFormat  types.String `tfsdk:"delivery_format"`
	Region          types.String `tfsdk:"region"`
	Bucket          types.String `tfsdk:"bucket"`
	Prefix          types.String `tfsdk:"prefix"`
	AccessKeyID     types.String `tfsdk:"access_key_id"`
	SecretAccessKey types.String `tfsdk:"secret_access_key"`
	SessionToken    types.String `tfsdk:"session_token"`
	OrganizationID  types.String `tfsdk:"organization_id"`
	CreatedAt       types.String `tfsdk:"created_at"`
}

func newLogStreamResource() resource.Resource { return &logStreamResource{} }

func (r *logStreamResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_log_stream"
}

func (r *logStreamResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A destination for the environment's sign-in records (Datadog, Splunk HEC, HTTPS or S3). " +
			"The API has no update, so every change replaces the stream. Credentials are write-only and are not read back.",
		Attributes: map[string]schema.Attribute{
			"id":       idAttribute("Log stream ID (`lst_…`)."),
			"type":     replaceString("Destination type: "+joinValues(logStreamTypes)+".", oneOf(logStreamTypes)),
			"endpoint": optReplaceString("HTTPS URL without user information, query or fragment (datadog, splunk_hec, http).", false, nonEmpty{}),
			"token":    writeOnlyReplaceString("API token or bearer token for the destination.", nonEmpty{}),
			"delivery_format": schema.StringAttribute{
				Description: "HTTP only: `batch` (the default) sends an array of records in each request, `single` one record. Changing it replaces the resource.",
				Optional:    true, Computed: true,
				Validators:    validators(oneOf{"batch", "single"}),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIfConfigured(), stringplanmodifier.UseStateForUnknown()},
			},
			"region":            optReplaceString("S3: AWS region.", false, nonEmpty{}),
			"bucket":            optReplaceString("S3: bucket name.", false, nonEmpty{}),
			"prefix":            optReplaceString("S3: key prefix.", false, nonEmpty{}),
			"access_key_id":     writeOnlyReplaceString("S3: access key ID.", nonEmpty{}),
			"secret_access_key": writeOnlyReplaceString("S3: secret access key.", nonEmpty{}),
			"session_token":     writeOnlyReplaceString("S3: session token.", nonEmpty{}),
			"organization_id":   computedStableString("Set when the stream was added in the setup portal for one organization."),
			"created_at":        computedStableString("Creation time (RFC 3339)."),
		},
	}
}

func logStreamToState(s *client.LogStream, prior logStreamModel) logStreamModel {
	m := prior
	m.ID = types.StringValue(s.ID)
	m.Type = types.StringValue(s.Type)
	m.Endpoint = nullableString(s.Endpoint)
	m.DeliveryFormat = nullableString(s.DeliveryFormat)
	m.Region = nullableString(s.Region)
	m.Bucket = nullableString(s.Bucket)
	m.Prefix = nullableString(s.Prefix)
	m.OrganizationID = nullableString(s.Organization)
	m.CreatedAt = nullableString(s.CreatedAt)
	return m
}

func (r *logStreamResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan logStreamModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	s, err := r.client.CreateLogStream(ctx, client.LogStreamCreate{
		Type: plan.Type.ValueString(), Endpoint: strValue(plan.Endpoint), Token: strValue(plan.Token), DeliveryFormat: strValue(plan.DeliveryFormat),
		Region: strValue(plan.Region), Bucket: strValue(plan.Bucket), Prefix: strValue(plan.Prefix),
		AccessKeyID: strValue(plan.AccessKeyID), SecretAccessKey: strValue(plan.SecretAccessKey), SessionToken: strValue(plan.SessionToken),
	})
	if err != nil {
		apiError(&resp.Diagnostics, "create log stream", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, logStreamToState(s, plan))...)
}

func (r *logStreamResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state logStreamModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	s, err := r.client.GetLogStream(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "read log stream", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, logStreamToState(s, state))...)
}

// Update is never called with a change: every attribute requires replacement.
// After an import it records the credentials the stream already uses, which
// the API never returns, without an API call.
func (r *logStreamResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan logStreamModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, adoptKey, nil)...)
}

func (r *logStreamResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state logStreamModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteLogStream(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		apiError(&resp.Diagnostics, "delete log stream", err)
	}
}

func (r *logStreamResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, adoptKey, []byte("true"))...)
}
