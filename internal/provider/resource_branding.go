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

var _ resource.ResourceWithImportState = (*brandingResource)(nil)

// brandingID is the fixed ID of the environment's single branding object.
const brandingID = "branding"

type brandingResource struct{ base }

type brandingModel struct {
	ID         types.String `tfsdk:"id"`
	AppName    types.String `tfsdk:"app_name"`
	LogoURL    types.String `tfsdk:"logo_url"`
	Font       types.String `tfsdk:"font"`
	Radius     types.Int64  `tfsdk:"radius"`
	PrivacyURL types.String `tfsdk:"privacy_url"`
	TermsURL   types.String `tfsdk:"terms_url"`
	FaviconURL types.String `tfsdk:"favicon_url"`
	FontURL    types.String `tfsdk:"font_url"`
	Surfaces   types.String `tfsdk:"surfaces"`
	Light      types.Object `tfsdk:"light"`
	Dark       types.Object `tfsdk:"dark"`
}

type themeModel struct {
	Primary    types.String `tfsdk:"primary"`
	Background types.String `tfsdk:"background"`
	Foreground types.String `tfsdk:"foreground"`
	Accent     types.String `tfsdk:"accent"`
}

var themeAttrTypes = map[string]attr.Type{
	"primary": types.StringType, "background": types.StringType, "foreground": types.StringType, "accent": types.StringType,
}

func newBrandingResource() resource.Resource { return &brandingResource{} }

func (r *brandingResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_branding"
}

func themeAttribute(desc string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Description: desc + " Colours are hex (`#rgb` or `#rrggbb`).",
		Optional:    true,
		Attributes: map[string]schema.Attribute{
			"primary":    optStringAttr("Primary colour."),
			"background": optStringAttr("Background colour (stored; the portal ignores it)."),
			"foreground": optStringAttr("Foreground colour (stored; the portal ignores it)."),
			"accent":     optStringAttr("Accent colour (hosted consent screen)."),
		},
	}
}

func (r *brandingResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The environment's branding (one per environment). Destroying it clears every field except the themes, " +
			"which the API cannot clear. Import with the ID `branding`.",
		Attributes: map[string]schema.Attribute{
			"id":          idAttribute("Always `branding`."),
			"app_name":    optStringAttr("App name shown in portal invite emails, 1–100 characters."),
			"logo_url":    optStringAttr("A logo URL returned by the logo upload for this environment."),
			"font":        optStringAttr("Font family name; `system`, `serif` and `mono` are recognised by the hosted consent screen."),
			"radius":      schema.Int64Attribute{Description: "Corner radius in pixels, 0–12 recommended.", Optional: true},
			"privacy_url": optStringAttr("Privacy policy URL."),
			"terms_url":   optStringAttr("Terms of service URL."),
			"favicon_url": optStringAttr("A favicon URL returned by the favicon upload for this environment."),
			"font_url":    optStringAttr("A font file URL returned by the font upload for this environment."),
			"surfaces": schema.StringAttribute{
				Description: "Separate branding sets for the setup portal, the consent screen and emails, as JSON " +
					"(`jsonencode({ portal = {...}, consent = {...}, email = {...} })`). Each set takes `light`, `dark`, " +
					"`radius`, `logo_url`, `logo_url_dark` (Pro and above), `font`, `favicon_url` and `font_url`, falling back to the main branding field by " +
					"field. The `email` set also takes `colors` (Business plan and above): `page_background`, " +
					"`card_background`, `text`, `muted_text`, `accent` and `border`, each `{ light, dark }` as `#rrggbb`, " +
					"checked against WCAG AA contrast by the API. Left out, the sets are not managed; destroying the " +
					"branding removes them.",
				Optional:   true,
				Validators: validators(jsonOf[map[string]any]{what: "object"}),
			},
			"light": themeAttribute("Light theme."),
			"dark":  themeAttribute("Dark theme."),
		},
	}
}

func themeToObject(t *client.BrandingTheme, prior types.Object) types.Object {
	// The API cannot clear a theme, so a theme left out of the
	// configuration is not managed and never shows as drift.
	if prior.IsNull() || prior.IsUnknown() {
		return types.ObjectNull(themeAttrTypes)
	}
	if t == nil {
		t = &client.BrandingTheme{}
	}
	return types.ObjectValueMust(themeAttrTypes, map[string]attr.Value{
		"primary": nullableString(t.Primary), "background": nullableString(t.Background),
		"foreground": nullableString(t.Foreground), "accent": nullableString(t.Accent),
	})
}

func brandingToState(b *client.Branding, prior brandingModel) brandingModel {
	radius := types.Int64Null()
	if b.Radius != nil {
		radius = types.Int64Value(*b.Radius)
	}
	return brandingModel{
		ID:         types.StringValue(brandingID),
		AppName:    ptrString(b.AppName),
		LogoURL:    ptrString(b.LogoURL),
		Font:       ptrString(b.Font),
		Radius:     radius,
		PrivacyURL: ptrString(b.PrivacyURL),
		TermsURL:   ptrString(b.TermsURL),
		FaviconURL: ptrString(b.FaviconURL),
		FontURL:    ptrString(b.FontURL),
		Surfaces:   surfacesToState(b.Surfaces, prior.Surfaces),
		Light:      themeToObject(b.Light, prior.Light),
		Dark:       themeToObject(b.Dark, prior.Dark),
	}
}

func nullableField(v types.String) client.Nullable[string] {
	if v.IsNull() || v.IsUnknown() {
		return client.Null[string]()
	}
	return client.Value(v.ValueString())
}

func themeFromObject(ctx context.Context, o types.Object, diags *diagsT) *client.BrandingTheme {
	if o.IsNull() || o.IsUnknown() {
		return nil
	}
	var m themeModel
	diags.Append(o.As(ctx, &m, basetypes.ObjectAsOptions{})...)
	return &client.BrandingTheme{
		Primary: strValue(m.Primary), Background: strValue(m.Background),
		Foreground: strValue(m.Foreground), Accent: strValue(m.Accent),
	}
}

// update sends every scalar field: set values, and null for unset ones.
func (r *brandingResource) update(ctx context.Context, plan brandingModel, diags *diagsT) *client.Branding {
	in := client.BrandingUpdate{
		AppName:    nullableField(plan.AppName),
		LogoURL:    nullableField(plan.LogoURL),
		Font:       nullableField(plan.Font),
		Radius:     client.Null[int64](),
		PrivacyURL: nullableField(plan.PrivacyURL),
		TermsURL:   nullableField(plan.TermsURL),
		FaviconURL: nullableField(plan.FaviconURL),
		FontURL:    nullableField(plan.FontURL),
		Light:      themeFromObject(ctx, plan.Light, diags),
		Dark:       themeFromObject(ctx, plan.Dark, diags),
	}
	if !plan.Surfaces.IsNull() && !plan.Surfaces.IsUnknown() {
		var sets map[string]any
		if err := decodeStrict(plan.Surfaces.ValueString(), &sets); err != nil {
			diags.AddAttributeError(pathRoot("surfaces"), "Invalid JSON", err.Error())
			return nil
		}
		in.Surfaces = &sets
	}
	if !plan.Radius.IsNull() && !plan.Radius.IsUnknown() {
		in.Radius = client.Value(plan.Radius.ValueInt64())
	}
	if diags.HasError() {
		return nil
	}
	b, err := r.client.UpdateBranding(ctx, in)
	if err != nil {
		apiError(diags, "update branding", err)
		return nil
	}
	return b
}

func (r *brandingResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan brandingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if b := r.update(ctx, plan, &resp.Diagnostics); b != nil {
		resp.Diagnostics.Append(resp.State.Set(ctx, brandingToState(b, plan))...)
	}
}

func (r *brandingResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state brandingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	b, err := r.client.GetBranding(ctx)
	if err != nil {
		apiError(&resp.Diagnostics, "read branding", err)
		return
	}
	if adopting(ctx, req.Private.GetKey) {
		// First read after an import: bring in the themes and surfaces the
		// environment has, so they are managed from now on.
		state = importedBranding(b, state)
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, adoptKey, nil)...)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, brandingToState(b, state))...)
}

func (r *brandingResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan brandingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if b := r.update(ctx, plan, &resp.Diagnostics); b != nil {
		resp.Diagnostics.Append(resp.State.Set(ctx, brandingToState(b, plan))...)
	}
}

func (r *brandingResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	empty := brandingModel{Light: types.ObjectNull(themeAttrTypes), Dark: types.ObjectNull(themeAttrTypes),
		Surfaces: types.StringValue("{}")}
	r.update(ctx, empty, &resp.Diagnostics)
}

func (r *brandingResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID != brandingID {
		resp.Diagnostics.AddError("Invalid import ID", "Import the environment's branding with the ID \"branding\".")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), brandingID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("light"), types.ObjectNull(themeAttrTypes))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("dark"), types.ObjectNull(themeAttrTypes))...)
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, adoptKey, []byte("true"))...)
}

// importedBranding marks as managed each theme and the surfaces the API holds
// a value for, so that brandingToState reads them back instead of leaving them
// unmanaged as it does for a theme left out of the configuration.
func importedBranding(b *client.Branding, prior brandingModel) brandingModel {
	empty := types.ObjectValueMust(themeAttrTypes, map[string]attr.Value{
		"primary": types.StringNull(), "background": types.StringNull(),
		"foreground": types.StringNull(), "accent": types.StringNull(),
	})
	if b.Light != nil && *b.Light != (client.BrandingTheme{}) {
		prior.Light = empty
	}
	if b.Dark != nil && *b.Dark != (client.BrandingTheme{}) {
		prior.Dark = empty
	}
	if len(b.Surfaces) > 0 {
		prior.Surfaces = types.StringValue("{}")
	}
	return prior
}

// surfacesToState follows themeToObject: sets left out of the configuration
// are not managed, and equivalent JSON keeps the configured text.
func surfacesToState(sets map[string]any, prior types.String) types.String {
	if prior.IsNull() || prior.IsUnknown() {
		return types.StringNull()
	}
	if sets == nil {
		sets = map[string]any{}
	}
	canon, err := canonicalJSON(sets)
	if err != nil {
		return prior
	}
	return keepEquivalentJSON[map[string]any](prior, canon)
}
