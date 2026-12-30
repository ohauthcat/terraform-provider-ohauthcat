// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"ohauthcat.com/terraform-provider-ohauthcat/internal/client"
)

var (
	_ resource.ResourceWithImportState    = (*connectionResource)(nil)
	_ resource.ResourceWithValidateConfig = (*connectionResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*connectionResource)(nil)
)

// adoptKey marks, in private state, a connection that was imported and whose
// write-only IdP inputs Terraform has not recorded yet.
const adoptKey = "adopt_write_only"

// writeOnlyInputs returns the IdP inputs the API accepts but never returns.
func writeOnlyInputs(m connectionModel) map[string]attr.Value {
	return map[string]attr.Value{
		"saml_metadata_url":  m.SAMLMetadataURL,
		"saml_metadata_xml":  m.SAMLMetadataXML,
		"saml_manual":        m.SAMLManual,
		"oidc_discovery_url": m.OIDCDiscoveryURL,
		"oidc_client_id":     m.OIDCClientID,
		"oidc_client_secret": m.OIDCClientSecret,
	}
}

// adoptingOnly reports whether every difference between plan and state is a
// write-only input that state does not hold yet (null after an import), so
// applying the plan only records values the connection already uses.
func adoptingOnly(plan, state connectionModel) bool {
	adoptable := writeOnlyInputs(state)
	for k, pv := range writeOnlyInputs(plan) {
		if sv := adoptable[k]; !pv.Equal(sv) && !sv.IsNull() {
			return false
		}
	}
	return computedAgnosticEqual(plan, state)
}

// computedAgnosticEqual compares two models, treating a planned unknown as
// equal to the stored value.
func computedAgnosticEqual(plan, state connectionModel) bool {
	pairs := [][2]attr.Value{
		{plan.ID, state.ID}, {plan.OrganizationID, state.OrganizationID}, {plan.Type, state.Type},
		{plan.Name, state.Name}, {plan.CatalogueIDP, state.CatalogueIDP}, {plan.RoutingDomains, state.RoutingDomains},
		{plan.SPEntityID, state.SPEntityID}, {plan.StandbyACSSelection, state.StandbyACSSelection},
		{plan.IDPInitiated, state.IDPInitiated}, {plan.State, state.State}, {plan.SPMetadataURL, state.SPMetadataURL},
		{plan.ACSURLs, state.ACSURLs}, {plan.IDPEntityID, state.IDPEntityID}, {plan.OIDCIssuer, state.OIDCIssuer},
		{plan.CreatedAt, state.CreatedAt},
	}
	for _, pr := range pairs {
		if !pr[0].IsUnknown() && !pr[0].Equal(pr[1]) {
			return false
		}
	}
	return true
}

// adopting reports whether private state carries the import marker.
func adopting(ctx context.Context, get func(context.Context, string) ([]byte, diag.Diagnostics)) bool {
	b, d := get(ctx, adoptKey)
	return !d.HasError() && string(b) == "true"
}

var catalogueIDPs = []string{"okta", "entra", "google_workspace", "onelogin", "jumpcloud", "adfs", "generic_saml", "generic_oidc", "generic_scim",
	"okta_oidc", "entra_oidc", "google_oidc", "pingfederate", "pingone", "keycloak", "adp", "auth0", "cas", "classlink", "clever_oidc",
	"cloudflare_access", "cyberark", "duo", "lastpass", "login_gov", "miniorange", "netiq", "oracle", "rippling", "salesforce", "shibboleth",
	"shibboleth_unsolicited", "simplesamlphp", "vmware"}

type connectionResource struct{ base }

type connectionModel struct {
	ID                  types.String `tfsdk:"id"`
	OrganizationID      types.String `tfsdk:"organization_id"`
	Type                types.String `tfsdk:"type"`
	Name                types.String `tfsdk:"name"`
	CatalogueIDP        types.String `tfsdk:"catalogue_idp"`
	SAMLMetadataURL     types.String `tfsdk:"saml_metadata_url"`
	SAMLMetadataXML     types.String `tfsdk:"saml_metadata_xml"`
	SAMLManual          types.Object `tfsdk:"saml_manual"`
	OIDCDiscoveryURL    types.String `tfsdk:"oidc_discovery_url"`
	OIDCClientID        types.String `tfsdk:"oidc_client_id"`
	OIDCClientSecret    types.String `tfsdk:"oidc_client_secret"`
	RoutingDomains      types.Set    `tfsdk:"routing_domains"`
	SPEntityID          types.String `tfsdk:"sp_entity_id"`
	StandbyACSSelection types.String `tfsdk:"standby_acs_selection"`
	IDPInitiated        types.Object `tfsdk:"idp_initiated"`
	State               types.String `tfsdk:"state"`
	SPMetadataURL       types.String `tfsdk:"sp_metadata_url"`
	ACSURLs             types.List   `tfsdk:"acs_urls"`
	IDPEntityID         types.String `tfsdk:"idp_entity_id"`
	OIDCIssuer          types.String `tfsdk:"oidc_issuer"`
	CreatedAt           types.String `tfsdk:"created_at"`
}

type samlManualModel struct {
	IDPEntityID    types.String `tfsdk:"idp_entity_id"`
	SSOURL         types.String `tfsdk:"sso_url"`
	CertificatePEM types.String `tfsdk:"certificate_pem"`
}

type idpInitiatedModel struct {
	Enabled            types.Bool   `tfsdk:"enabled"`
	ClientID           types.String `tfsdk:"client_id"`
	DefaultRedirectURI types.String `tfsdk:"default_redirect_uri"`
}

var idpInitiatedAttrTypes = map[string]attr.Type{
	"enabled":              types.BoolType,
	"client_id":            types.StringType,
	"default_redirect_uri": types.StringType,
}

// replaceUnlessAdopting replaces the resource when a create-only value
// changes, but not when the prior value is unknown to Terraform (null after
// an import, because the API never returns it).
func replaceUnlessAdopting() planmodifier.String {
	return stringplanmodifier.RequiresReplaceIf(func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
		resp.RequiresReplace = !req.StateValue.IsNull()
	}, "Changing this value replaces the connection (unless it was unknown, as after an import).",
		"Changing this value replaces the connection (unless it was unknown, as after an import).")
}

func newConnectionResource() resource.Resource { return &connectionResource{} }

func (r *connectionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_connection"
}

func (r *connectionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "An SSO connection (SAML 2.0 or OIDC) for an organization. The IdP values are write-only in the API, " +
			"so Terraform detects drift only on the values the API returns. A connection must still be tested and activated (in the dashboard or setup portal) before it signs users in.",
		Attributes: map[string]schema.Attribute{
			"id":              idAttribute("Connection ID (`conn_…`)."),
			"organization_id": replaceString("Organization ID (`org_…`).", nonEmpty{}),
			"type":            replaceString("`saml` or `oidc`.", oneOf{"saml", "oidc"}),
			"name": schema.StringAttribute{
				Description:   "Display name.",
				Optional:      true,
				Computed:      true,
				Validators:    validators(nonEmpty{}),
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"catalogue_idp": schema.StringAttribute{
				Description:   "Catalogue IdP for the setup portal's guided steps: " + joinValues(catalogueIDPs) + ". Changing it replaces the connection.",
				Optional:      true,
				Validators:    validators(oneOf(catalogueIDPs)),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"saml_metadata_url": schema.StringAttribute{
				Description: "SAML: the IdP metadata URL.",
				Optional:    true,
				Validators:  validators(nonEmpty{}),
			},
			"saml_metadata_xml": schema.StringAttribute{
				Description: "SAML: the IdP metadata document.",
				Optional:    true,
				Sensitive:   true,
				Validators:  validators(nonEmpty{}),
			},
			"saml_manual": schema.SingleNestedAttribute{
				Description: "SAML: the IdP values entered by hand. Changing them replaces the connection.",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"idp_entity_id":   schema.StringAttribute{Description: "IdP entity ID.", Required: true, Validators: validators(nonEmpty{})},
					"sso_url":         schema.StringAttribute{Description: "IdP single sign-on URL.", Required: true, Validators: validators(nonEmpty{})},
					"certificate_pem": schema.StringAttribute{Description: "IdP signing certificate (PEM).", Required: true, Validators: validators(nonEmpty{})},
				},
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.RequiresReplaceIf(func(_ context.Context, req planmodifier.ObjectRequest, resp *objectplanmodifier.RequiresReplaceIfFuncResponse) {
						resp.RequiresReplace = !req.StateValue.IsNull()
					}, "Changing the manual SAML values replaces the connection.", "Changing the manual SAML values replaces the connection."),
				},
			},
			"oidc_discovery_url": schema.StringAttribute{
				Description:   "OIDC: the IdP discovery URL (`…/.well-known/openid-configuration`). Changing it replaces the connection.",
				Optional:      true,
				Validators:    validators(nonEmpty{}),
				PlanModifiers: []planmodifier.String{replaceUnlessAdopting()},
			},
			"oidc_client_id": schema.StringAttribute{
				Description: "OIDC: the client ID registered at the IdP.",
				Optional:    true,
				Validators:  validators(nonEmpty{}),
			},
			"oidc_client_secret": schema.StringAttribute{
				Description: "OIDC: the client secret registered at the IdP.",
				Optional:    true,
				Sensitive:   true,
				Validators:  validators(nonEmpty{}),
			},
			"routing_domains": schema.SetAttribute{
				Description:   "Email domains routed to this connection.",
				ElementType:   types.StringType,
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
			"sp_entity_id": schema.StringAttribute{
				Description:   "SP entity ID. Overriding it is allowed only on imported or forwarding connections.",
				Optional:      true,
				Computed:      true,
				Validators:    validators(nonEmpty{}),
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"standby_acs_selection": schema.StringAttribute{
				Description:   "SAML: how requests from the standby host name the standby ACS, `url` or `index`.",
				Optional:      true,
				Computed:      true,
				Validators:    validators(oneOf{"url", "index"}),
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"idp_initiated": schema.SingleNestedAttribute{
				Description: "SAML: IdP-initiated sign-in (Business plan). Set `enabled = false` to turn it off.",
				Optional:    true,
				Computed:    true,
				Attributes: map[string]schema.Attribute{
					"enabled":              schema.BoolAttribute{Description: "Whether IdP-initiated sign-in is on.", Required: true},
					"client_id":            schema.StringAttribute{Description: "A live publishable key in this environment.", Optional: true, Validators: validators(nonEmpty{})},
					"default_redirect_uri": schema.StringAttribute{Description: "A registered redirect URI.", Optional: true, Validators: validators(nonEmpty{})},
				},
				PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
			},
			"state":           computedString("`draft`, `pending_test`, `tested`, `active`, `inactive` or `error`."),
			"sp_metadata_url": computedStableString("SAML: the SP metadata URL to give the IdP."),
			"acs_urls": schema.ListAttribute{
				Description:   "URLs the IdP sends sign-ins to, primary first, then standby.",
				ElementType:   types.StringType,
				Computed:      true,
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			},
			"idp_entity_id": computedString("SAML: the IdP entity ID in use."),
			"oidc_issuer":   computedString("OIDC: the issuer in use."),
			"created_at":    computedStableString("Creation time (RFC 3339)."),
		},
	}
}

func (r *connectionResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg connectionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || cfg.Type.IsUnknown() || cfg.Type.IsNull() {
		return
	}
	set := func(v attr.Value) bool { return !v.IsNull() }
	switch cfg.Type.ValueString() {
	case "saml":
		for name, v := range map[string]attr.Value{"oidc_discovery_url": cfg.OIDCDiscoveryURL, "oidc_client_id": cfg.OIDCClientID, "oidc_client_secret": cfg.OIDCClientSecret} {
			if set(v) {
				resp.Diagnostics.AddAttributeError(path.Root(name), "Not valid for SAML", name+" applies only to type = \"oidc\".")
			}
		}
		n := 0
		for _, v := range []attr.Value{cfg.SAMLMetadataURL, cfg.SAMLMetadataXML, cfg.SAMLManual} {
			if set(v) {
				n++
			}
		}
		if n > 1 {
			resp.Diagnostics.AddError("Conflicting SAML configuration", "Set only one of saml_metadata_url, saml_metadata_xml and saml_manual.")
		}
	case "oidc":
		for name, v := range map[string]attr.Value{"saml_metadata_url": cfg.SAMLMetadataURL, "saml_metadata_xml": cfg.SAMLMetadataXML, "saml_manual": cfg.SAMLManual, "standby_acs_selection": cfg.StandbyACSSelection} {
			if set(v) {
				resp.Diagnostics.AddAttributeError(path.Root(name), "Not valid for OIDC", name+" applies only to type = \"saml\".")
			}
		}
	}
}

func idpInitiatedFromObject(ctx context.Context, o types.Object, diags *diagsT) *client.IDPInitiated {
	if o.IsNull() || o.IsUnknown() {
		return nil
	}
	var m idpInitiatedModel
	diags.Append(o.As(ctx, &m, basetypes.ObjectAsOptions{})...)
	return &client.IDPInitiated{
		Enabled:            m.Enabled.ValueBool(),
		ClientID:           strValue(m.ClientID),
		DefaultRedirectURI: strValue(m.DefaultRedirectURI),
	}
}

// idpInitiatedIsDefault reports the API's value for a connection whose
// IdP-initiated sign-in was never configured.
func idpInitiatedIsDefault(v *client.IDPInitiated) bool {
	return !v.Enabled && v.ClientID == "" && v.DefaultRedirectURI == ""
}

// connectionToState maps the API object, keeping the write-only values
// from prior (the plan or the last state).
func connectionToState(c *client.Connection, prior connectionModel) connectionModel {
	idp := types.ObjectNull(idpInitiatedAttrTypes)
	// The API reports idp_initiated on every SAML connection, {enabled:false}
	// when it is off. Terraform proposes null for an unset nested attribute, so
	// storing the default object while the configuration leaves it unset would
	// plan an update after every apply. Keep it null until it is configured or
	// turned on outside Terraform.
	unset := prior.IDPInitiated.IsNull() || prior.IDPInitiated.IsUnknown()
	if c.IDPInitiated != nil && (!unset || !idpInitiatedIsDefault(c.IDPInitiated)) {
		idp = types.ObjectValueMust(idpInitiatedAttrTypes, map[string]attr.Value{
			"enabled":              types.BoolValue(c.IDPInitiated.Enabled),
			"client_id":            nullableString(c.IDPInitiated.ClientID),
			"default_redirect_uri": nullableString(c.IDPInitiated.DefaultRedirectURI),
		})
	}
	m := prior
	m.ID = types.StringValue(c.ID)
	m.OrganizationID = types.StringValue(c.OrganizationID)
	m.Type = types.StringValue(c.Type)
	m.Name = nullableString(c.Name)
	m.CatalogueIDP = nullableString(c.CatalogueIDP)
	m.RoutingDomains = stringSet(c.RoutingDomains)
	m.SPEntityID = nullableString(c.SPEntityID)
	m.StandbyACSSelection = nullableString(c.StandbyACSSelection)
	m.IDPInitiated = idp
	m.State = nullableString(c.State)
	m.SPMetadataURL = nullableString(c.SPMetadataURL)
	m.ACSURLs = stringList(c.ACSURLs)
	m.IDPEntityID = ptrString(c.IDPEntityID)
	m.OIDCIssuer = ptrString(c.OIDCIssuer)
	m.CreatedAt = nullableString(c.CreatedAt)
	if c.Type == "oidc" {
		m.StandbyACSSelection = types.StringNull()
	}
	return m
}

func (r *connectionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan connectionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in := client.ConnectionCreate{
		Organization:     plan.OrganizationID.ValueString(),
		Name:             strValue(plan.Name),
		Type:             plan.Type.ValueString(),
		SAMLMetadataURL:  strValue(plan.SAMLMetadataURL),
		SAMLMetadataXML:  strValue(plan.SAMLMetadataXML),
		OIDCDiscoveryURL: strValue(plan.OIDCDiscoveryURL),
		OIDCClientID:     strValue(plan.OIDCClientID),
		OIDCClientSecret: strValue(plan.OIDCClientSecret),
		RoutingDomains:   setStrings(ctx, plan.RoutingDomains, &resp.Diagnostics),
		IDPInitiated:     idpInitiatedFromObject(ctx, plan.IDPInitiated, &resp.Diagnostics),
		CatalogueIDP:     strValue(plan.CatalogueIDP),
	}
	if !plan.SAMLManual.IsNull() && !plan.SAMLManual.IsUnknown() {
		var m samlManualModel
		resp.Diagnostics.Append(plan.SAMLManual.As(ctx, &m, basetypes.ObjectAsOptions{})...)
		in.SAMLManual = &client.SAMLManual{IDPEntityID: m.IDPEntityID.ValueString(), SSOURL: m.SSOURL.ValueString(), CertificatePEM: m.CertificatePEM.ValueString()}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	conn, err := r.client.CreateConnection(ctx, in)
	if err != nil {
		apiError(&resp.Diagnostics, "create connection", err)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), conn.ID)...)
	// sp_entity_id and standby_acs_selection are update-only fields.
	upd := client.ConnectionUpdate{}
	needs := false
	if v := optString(plan.SPEntityID); v != nil && *v != conn.SPEntityID {
		upd.SPEntityID, needs = v, true
	}
	if v := optString(plan.StandbyACSSelection); v != nil && *v != conn.StandbyACSSelection {
		upd.StandbyACSSelection, needs = v, true
	}
	if needs {
		conn, err = r.client.UpdateConnection(ctx, conn.ID, upd)
		if err != nil {
			apiError(&resp.Diagnostics, "configure connection", err)
			return
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, connectionToState(conn, plan))...)
}

func (r *connectionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state connectionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	conn, err := r.client.GetConnection(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "read connection", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, connectionToState(conn, state))...)
}

func changedString(plan, state types.String) *string {
	if plan.IsNull() || plan.IsUnknown() || plan.Equal(state) {
		return nil
	}
	s := plan.ValueString()
	return &s
}

// ModifyPlan keeps the server-derived values (state, IdP entity ID, OIDC
// issuer) known when the only change records write-only inputs on an
// imported connection, so that apply makes no API call and changes nothing.
func (r *connectionResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() || !adopting(ctx, req.Private.GetKey) {
		return
	}
	var plan, state connectionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !adoptingOnly(plan, state) {
		return
	}
	plan.State, plan.IDPEntityID, plan.OIDCIssuer = state.State, state.IDPEntityID, state.OIDCIssuer
	resp.Diagnostics.Append(resp.Plan.Set(ctx, plan)...)
}

func (r *connectionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state connectionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if adopting(ctx, req.Private.GetKey) {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, adoptKey, nil)...)
		if adoptingOnly(plan, state) {
			// Record the inputs the imported connection already uses.
			resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
			return
		}
		// Send only real changes, not inputs that were merely unknown.
		state = adoptedState(plan, state)
	}
	in := client.ConnectionUpdate{
		Name:                changedString(plan.Name, state.Name),
		SAMLMetadataURL:     changedString(plan.SAMLMetadataURL, state.SAMLMetadataURL),
		SAMLMetadataXML:     changedString(plan.SAMLMetadataXML, state.SAMLMetadataXML),
		OIDCClientID:        changedString(plan.OIDCClientID, state.OIDCClientID),
		OIDCClientSecret:    changedString(plan.OIDCClientSecret, state.OIDCClientSecret),
		SPEntityID:          changedString(plan.SPEntityID, state.SPEntityID),
		StandbyACSSelection: changedString(plan.StandbyACSSelection, state.StandbyACSSelection),
	}
	if !plan.IDPInitiated.Equal(state.IDPInitiated) {
		in.IDPInitiated = idpInitiatedFromObject(ctx, plan.IDPInitiated, &resp.Diagnostics)
	}
	if !plan.RoutingDomains.IsUnknown() && !plan.RoutingDomains.IsNull() && !plan.RoutingDomains.Equal(state.RoutingDomains) {
		d := setStrings(ctx, plan.RoutingDomains, &resp.Diagnostics)
		in.RoutingDomains = &d
	}
	if resp.Diagnostics.HasError() {
		return
	}
	conn, err := r.client.UpdateConnection(ctx, state.ID.ValueString(), in)
	if err != nil {
		apiError(&resp.Diagnostics, "update connection", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, connectionToState(conn, plan))...)
}

func (r *connectionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state connectionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteConnection(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		apiError(&resp.Diagnostics, "delete connection", err)
	}
}

func (r *connectionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, adoptKey, []byte("true"))...)
}

// adoptedState fills the write-only inputs that state lacks (after an import)
// from the plan, so an update does not resend them.
func adoptedState(plan, state connectionModel) connectionModel {
	if state.SAMLMetadataURL.IsNull() {
		state.SAMLMetadataURL = plan.SAMLMetadataURL
	}
	if state.SAMLMetadataXML.IsNull() {
		state.SAMLMetadataXML = plan.SAMLMetadataXML
	}
	if state.SAMLManual.IsNull() {
		state.SAMLManual = plan.SAMLManual
	}
	if state.OIDCDiscoveryURL.IsNull() {
		state.OIDCDiscoveryURL = plan.OIDCDiscoveryURL
	}
	if state.OIDCClientID.IsNull() {
		state.OIDCClientID = plan.OIDCClientID
	}
	if state.OIDCClientSecret.IsNull() {
		state.OIDCClientSecret = plan.OIDCClientSecret
	}
	return state
}
