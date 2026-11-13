// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"ohauthcat.com/terraform-provider-ohauthcat/internal/client"
)

var (
	_ resource.ResourceWithImportState = (*signinHostResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*signinHostResource)(nil)
)

// signinHostID is the fixed ID of the environment's active sign-in host.
const signinHostID = "signin_host"

type signinHostResource struct{ base }

type signinHostModel struct {
	ID                types.String `tfsdk:"id"`
	Hostname          types.String `tfsdk:"hostname"`
	RPIDScope         types.String `tfsdk:"rp_id_scope"`
	Acknowledge       types.Bool   `tfsdk:"acknowledge_passkey_reset"`
	DefaultHostname   types.String `tfsdk:"default_hostname"`
	RPID              types.String `tfsdk:"rp_id"`
	PasskeysNotUsable types.Int64  `tfsdk:"passkeys_not_usable"`
}

func newSigninHostResource() resource.Resource { return &signinHostResource{} }

func (r *signinHostResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_environment_signin_host"
}

func (r *signinHostResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The environment's active hosted sign-in host (one per environment). Its host is the WebAuthn relying " +
			"party ID that NEW end-user passkeys bind to; existing passkeys keep working only on the host they were created " +
			"on (`signin.<domain>` for passkeys created before the change). Every change needs `acknowledge_passkey_reset = " +
			"true`; the plan warns how many existing passkeys will not work on the new host. The provider sends the typed " +
			"confirmation the API requires. Destroying the resource only removes it from state; the active host stays. " +
			"Import with the ID `signin_host`.",
		Attributes: map[string]schema.Attribute{
			"id": idAttribute("Always `signin_host`."),
			"hostname": optStringAttr("A verified `signin` custom domain hostname of this environment. Null (left out) " +
				"selects the default host `signin.<domain>`."),
			"rp_id_scope": schema.StringAttribute{
				Description: "How the custom host becomes the passkey relying party ID: `hostname` (default) or " +
					"`registrable_domain` (its eTLD+1, so passkeys also work on the domain's other subdomains).",
				Optional:   true,
				Computed:   true,
				Validators: validators(oneOf{"hostname", "registrable_domain"}),
			},
			"acknowledge_passkey_reset": schema.BoolAttribute{
				Description: "Must be `true` to apply a change of host or scope: existing passkeys will not work on the new host.",
				Optional:    true,
			},
			"default_hostname":    schema.StringAttribute{Description: "The platform sign-in host, `signin.<domain>`.", Computed: true},
			"rp_id":               schema.StringAttribute{Description: "The relying party ID new end-user passkeys bind to.", Computed: true},
			"passkeys_not_usable": schema.Int64Attribute{Description: "End-user passkeys of the environment that do not work on the active host.", Computed: true},
		},
	}
}

func signinHostToState(h *client.EnvironmentSigninHost, prior signinHostModel) signinHostModel {
	return signinHostModel{
		ID:                types.StringValue(signinHostID),
		Hostname:          ptrString(h.Hostname),
		RPIDScope:         types.StringValue(scopeOrDefault(h.RPIDScope)),
		Acknowledge:       prior.Acknowledge,
		DefaultHostname:   types.StringValue(h.DefaultHostname),
		RPID:              types.StringValue(h.RPID),
		PasskeysNotUsable: types.Int64Value(h.PasskeysNotUsable),
	}
}

func scopeOrDefault(scope string) string {
	if scope == "" {
		return "hostname"
	}
	return scope
}

// signinHostChange reports whether the plan changes the active host or scope.
func signinHostChange(current *client.EnvironmentSigninHost, plan signinHostModel) bool {
	want := ""
	if !plan.Hostname.IsNull() {
		want = plan.Hostname.ValueString()
	}
	have := ""
	if current.Hostname != nil {
		have = *current.Hostname
	}
	if want != have {
		return true
	}
	return want != "" && !plan.RPIDScope.IsNull() && !plan.RPIDScope.IsUnknown() &&
		plan.RPIDScope.ValueString() != scopeOrDefault(current.RPIDScope)
}

// ModifyPlan previews a change of host: it warns how many existing passkeys
// will stop working and refuses the plan without acknowledge_passkey_reset.
func (r *signinHostResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || r.client == nil {
		return
	}
	var plan signinHostModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || plan.Hostname.IsUnknown() {
		return
	}
	current, err := r.client.GetEnvironmentSigninHost(ctx, "", "")
	if err != nil {
		apiError(&resp.Diagnostics, "read the active sign-in host", err)
		return
	}
	if !signinHostChange(current, plan) {
		return
	}
	target, scope := current.DefaultHostname, ""
	if !plan.Hostname.IsNull() {
		target = plan.Hostname.ValueString()
		if !plan.RPIDScope.IsNull() && !plan.RPIDScope.IsUnknown() {
			scope = plan.RPIDScope.ValueString()
		}
	}
	preview, err := r.client.GetEnvironmentSigninHost(ctx, target, scope)
	if err != nil {
		apiError(&resp.Diagnostics, "preview the sign-in host change", err)
		return
	}
	resp.Diagnostics.AddWarning("Existing passkeys will not work on the new sign-in host",
		fmt.Sprintf("Switching to %s binds new passkeys to %s. %d existing end-user passkey(s) will not work on %s; "+
			"they keep working on the host they were created on.", target, preview.RPID, preview.PasskeysNotUsable, target))
	if !plan.Acknowledge.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root("acknowledge_passkey_reset"), "Acknowledgement required",
			"Set acknowledge_passkey_reset = true to change the active sign-in host.")
	}
}

func (r *signinHostResource) apply(ctx context.Context, plan signinHostModel, diags *diagsT) *client.EnvironmentSigninHost {
	current, err := r.client.GetEnvironmentSigninHost(ctx, "", "")
	if err != nil {
		apiError(diags, "read the active sign-in host", err)
		return nil
	}
	if !signinHostChange(current, plan) {
		return current
	}
	if !plan.Acknowledge.ValueBool() {
		diags.AddAttributeError(path.Root("acknowledge_passkey_reset"), "Acknowledgement required",
			"Set acknowledge_passkey_reset = true to change the active sign-in host.")
		return nil
	}
	in := client.EnvironmentSigninHostUpdate{Confirm: current.DefaultHostname}
	if !plan.Hostname.IsNull() {
		host := plan.Hostname.ValueString()
		in.Hostname, in.Confirm = &host, host
		if !plan.RPIDScope.IsNull() && !plan.RPIDScope.IsUnknown() {
			in.RPIDScope = plan.RPIDScope.ValueString()
		}
	}
	out, err := r.client.SetEnvironmentSigninHost(ctx, in)
	if err != nil {
		apiError(diags, "change the active sign-in host", err)
		return nil
	}
	return out
}

func (r *signinHostResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan signinHostModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if h := r.apply(ctx, plan, &resp.Diagnostics); h != nil {
		resp.Diagnostics.Append(resp.State.Set(ctx, signinHostToState(h, plan))...)
	}
}

func (r *signinHostResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state signinHostModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	h, err := r.client.GetEnvironmentSigninHost(ctx, "", "")
	if err != nil {
		apiError(&resp.Diagnostics, "read the active sign-in host", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, signinHostToState(h, state))...)
}

func (r *signinHostResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan signinHostModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if h := r.apply(ctx, plan, &resp.Diagnostics); h != nil {
		resp.Diagnostics.Append(resp.State.Set(ctx, signinHostToState(h, plan))...)
	}
}

// Delete leaves the active host as it is: switching hosts is a deliberate,
// acknowledged change, never a side effect of removing the resource.
func (r *signinHostResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}

func (r *signinHostResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID != signinHostID {
		resp.Diagnostics.AddError("Invalid import ID", "Import the active sign-in host with the ID \"signin_host\".")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), signinHostID)...)
}
