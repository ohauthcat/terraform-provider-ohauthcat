// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// tableDataSource reads one object of a table-described resource by ID (or
// by its parent, for per-parent singletons). Write-only values and one-time
// secrets are left out.
type tableDataSource struct {
	dsBase
	spec tableSpec
}

var _ datasource.DataSourceWithConfigure = (*tableDataSource)(nil)

// dataSpec drops the fields a data source never exposes.
func dataSpec(s tableSpec) tableSpec {
	out := s
	out.secrets = nil
	out.fields = nil
	for _, f := range s.fields {
		if !f.writeOnly && !f.ephemeral && !f.local {
			out.fields = append(out.fields, f)
		}
	}
	return out
}

func newTableDataSource(s tableSpec) func() datasource.DataSource {
	return func() datasource.DataSource { return &tableDataSource{spec: dataSpec(s)} }
}

func (d *tableDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + d.spec.typeName
}

func (d *tableDataSource) lookupAttr() string {
	if d.spec.singleton {
		return d.spec.parentAttr
	}
	return "id"
}

func (d *tableDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	key := d.lookupAttr()
	attrs := map[string]schema.Attribute{}
	attrs["id"] = schema.StringAttribute{Description: d.spec.idDesc, Required: key == "id", Computed: key != "id"}
	for _, f := range d.spec.fields {
		desc := f.description()
		required := f.name == key
		computed := !required
		switch f.kind {
		case kBool:
			attrs[f.name] = schema.BoolAttribute{Description: desc, Computed: true}
		case kInt:
			attrs[f.name] = schema.Int64Attribute{Description: desc, Computed: true}
		case kStrList:
			attrs[f.name] = schema.ListAttribute{Description: desc, ElementType: types.StringType, Computed: true}
		case kStrSet:
			attrs[f.name] = schema.SetAttribute{Description: desc, ElementType: types.StringType, Computed: true}
		case kStrMap:
			attrs[f.name] = schema.MapAttribute{Description: desc, ElementType: types.StringType, Computed: true, Sensitive: f.sensitive}
		case kObjSet:
			nested := make(map[string]schema.Attribute, len(f.objAttrs))
			for _, name := range f.objAttrs {
				nested[name] = schema.StringAttribute{Computed: true}
			}
			attrs[f.name] = schema.SetNestedAttribute{Description: desc, Computed: true, NestedObject: schema.NestedAttributeObject{Attributes: nested}}
		default:
			attrs[f.name] = schema.StringAttribute{Description: desc, Required: required, Computed: computed, Sensitive: f.sensitive}
		}
	}
	resp.Schema = schema.Schema{Description: "Reads one " + d.spec.typeName + ". " + d.spec.desc, Attributes: attrs}
}

func (d *tableDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	cfg := getObject(ctx, req.Config.Get, &resp.Diagnostics)
	if cfg == nil {
		return
	}
	s := d.spec
	id := strAttr(cfg, "id")
	if s.singleton {
		id = s.singletonID(cfg)
	}
	r := &tableResource{base: d.base, spec: s}
	obj, err := r.fetch(ctx, cfg, id)
	if err != nil {
		apiError(&resp.Diagnostics, "read "+s.typeName, err)
		return
	}
	if s.gone != nil && s.gone(obj) {
		resp.Diagnostics.AddError("Not found", s.typeName+" "+id+" was deleted")
		return
	}
	// Every attribute is computed: map from the API with no prior values,
	// except the lookup key.
	prior := map[string]attr.Value{}
	for k, v := range cfg {
		if k == d.lookupAttr() {
			prior[k] = v
		}
	}
	vals, err := s.toState(obj, id, prior)
	if err != nil {
		resp.Diagnostics.AddError("Unexpected API response", err.Error())
		return
	}
	o, diags := types.ObjectValue(s.attrTypes(), vals)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, o)...)
}

// tableDataSources lists the data sources backed by a resource table.
func tableDataSources() []func() datasource.DataSource {
	specs := []tableSpec{
		organizationProfileSpec, permissionSpec, roleSpec, m2mClientSpec, oauthResourceSpec, oauthClientSpec,
		signInHookSpec, featureFlagSpec, encryptionKeySpec, orgAllowedIntentsSpec, ssfStreamSpec, userManagementSettingsSpec,
	}
	out := make([]func() datasource.DataSource, 0, len(specs))
	for _, s := range specs {
		out = append(out, newTableDataSource(s))
	}
	return out
}
