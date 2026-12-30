// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"ohauthcat.com/terraform-provider-ohauthcat/internal/client"
)

// This file holds a table-driven resource: each resource below is described
// by a tableSpec (routes and lifecycle) and a list of fields (attributes and
// their JSON keys). The mapping rules are the same as the hand-written
// resources: empty API values never show as "", write-only values stay as
// configured, and drift is detected by reading the object back.

type fieldKind int

const (
	kString  fieldKind = iota
	kBool              // boolean
	kInt               // integer
	kStrList           // ordered list of strings
	kStrSet            // set of strings
	kStrMap            // map of strings
	kJSON              // any JSON value, as a jsonencode string
	kObjSet            // set of objects whose attributes are all required strings (objAttrs)
)

type fieldMode int

const (
	mRequired    fieldMode = iota
	mOptional              // absent stays absent
	mOptComputed           // absent takes the API's default
	mComputed              // set by the API only
)

type tableField struct {
	name string // Terraform attribute
	api  string // request JSON key ("" = name)
	out  string // response JSON key ("" = api)
	kind fieldKind
	mode fieldMode
	desc string
	enum []string

	replace   bool // changing it replaces the resource; never sent on update
	sensitive bool
	writeOnly bool // the API never returns it: state keeps the configured value
	stable    bool // computed and fixed at creation
	noClear   bool // removing it from the configuration sends nothing
	pathParam bool // goes into the route ({parent}), never into the body
	// sendDefault is sent on create and full updates when the value is unset.
	sendDefault any
	// ephemeral marks a Terraform write-only attribute: the value is read
	// from the configuration on apply and never stored in plan or state.
	ephemeral bool
	// local is a Terraform-only value (e.g. a version that triggers a
	// re-send): never sent to the API, state keeps the configured value.
	local bool
	// intMin and intMax bound an integer when intMax is set.
	intMin, intMax int64
	// objAttrs names the string attributes of each kObjSet member, and
	// objCheck (optional) returns a problem with one member, or "".
	objAttrs []string
	objCheck func(map[string]string) string
}

func (f tableField) reqKey() string {
	if f.api != "" {
		return f.api
	}
	return f.name
}

func (f tableField) outKey() string {
	if f.out != "" {
		return f.out
	}
	return f.reqKey()
}

func (f tableField) settable() bool { return f.mode != mComputed && !f.pathParam && !f.local }

type tableSpec struct {
	typeName string // without the provider prefix
	desc     string
	idDesc   string
	fields   []tableField

	collection string // POST target and list route; may hold {parent}
	item       string // single-object route: {parent} then {id}

	// parentAttr names the attribute that fills {parent}; it must also be a
	// pathParam field.
	parentAttr string
	// singleton: the item route is the object itself (no {id}). The ID is
	// fixedID, or the parent ID when fixedID is empty.
	singleton bool
	fixedID   string

	idKey      string // response key holding the ID ("id")
	idFromAttr string // the ID is this user-set attribute (e.g. a scope name)
	// createMethod: POST (collection), PUT (item, with idFromAttr) or, for
	// singletons, the update method.
	createMethod string
	createWrap   string            // the create response nests the object under this key
	secrets      map[string]string // create-response key -> attribute (returned once)

	// updateMethod: PATCH or PUT on the item; POST re-posts the full body to
	// the collection (versioned objects). "" means every change replaces.
	updateMethod string
	fullUpdate   bool // send every settable field on update (PUT semantics)
	updateExtra  func(plan, state map[string]attr.Value) map[string]any

	readFromList bool                     // no single GET: walk the collection
	gone         func(client.Object) bool // a returned object that counts as deleted

	// exactlyOne lists attribute groups of which exactly one must be set.
	exactlyOne [][]string
	// atMostOne lists attribute groups of which at most one may be set.
	atMostOne [][]string
	// writeOverride (singletons only) may replace a create or update
	// request with another method and body on the item route (e.g. a PATCH
	// that changes one field); it returns "" to keep the default request.
	writeOverride func(plan, state, config map[string]attr.Value, update bool) (string, map[string]any, error)
	// check validates the planned values together before a request.
	check func(plan map[string]attr.Value) error

	// deleteMode: "" sends DELETE to the item; "forget" only removes it from
	// state; "reset" sends resetBody with the update method; "post" sends
	// POST to the item route plus deleteSuffix (e.g. "/revoke").
	deleteMode   string
	deleteSuffix string
	resetBody    map[string]any
}

type tableResource struct {
	base
	spec tableSpec
}

var (
	_ resource.ResourceWithImportState    = (*tableResource)(nil)
	_ resource.ResourceWithConfigure      = (*tableResource)(nil)
	_ resource.ResourceWithValidateConfig = (*tableResource)(nil)
)

// ValidateConfig runs the spec's cross-attribute checks at plan time, on the
// values the configuration already knows. Groups or checks that depend on a
// value known only after apply are left to the request-time checks in body.
func (r *tableResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	config := getObject(ctx, req.Config.Get, &resp.Diagnostics)
	if config == nil {
		return
	}
	if err := r.spec.validateKnown(ctx, config); err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
	}
}

// validateKnown applies exactlyOne, atMostOne and check to config, skipping
// any rule whose inputs are not fully known yet.
func (s tableSpec) validateKnown(ctx context.Context, config map[string]attr.Value) error {
	for _, group := range s.exactlyOne {
		if allKnown(ctx, config, group) && s.countSet(group, config, config) != 1 {
			return fmt.Errorf("set exactly one of %s", strings.Join(group, ", "))
		}
	}
	for _, group := range s.atMostOne {
		if allKnown(ctx, config, group) && s.countSet(group, config, config) > 1 {
			return fmt.Errorf("set at most one of %s", strings.Join(group, ", "))
		}
	}
	if s.check != nil && allKnown(ctx, config, nil) {
		return s.check(config)
	}
	return nil
}

// allKnown reports whether the named values (every value when names is nil)
// are fully known, including nested elements.
func allKnown(ctx context.Context, vals map[string]attr.Value, names []string) bool {
	if names == nil {
		for n := range vals {
			names = append(names, n)
		}
	}
	for _, n := range names {
		v := vals[n]
		if v == nil {
			continue
		}
		tv, err := v.ToTerraformValue(ctx)
		if err != nil || !tv.IsFullyKnown() {
			return false
		}
	}
	return true
}

func newTableResource(s tableSpec) func() resource.Resource {
	return func() resource.Resource { return &tableResource{spec: s} }
}

func (r *tableResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.spec.typeName
}

func (s tableSpec) attrTypes() map[string]attr.Type {
	t := map[string]attr.Type{"id": types.StringType}
	for _, f := range s.fields {
		t[f.name] = f.attrType()
	}
	for _, a := range s.secrets {
		t[a] = types.StringType
	}
	return t
}

func (f tableField) attrType() attr.Type {
	switch f.kind {
	case kBool:
		return types.BoolType
	case kInt:
		return types.Int64Type
	case kStrList:
		return types.ListType{ElemType: types.StringType}
	case kStrSet:
		return types.SetType{ElemType: types.StringType}
	case kStrMap:
		return types.MapType{ElemType: types.StringType}
	case kObjSet:
		return types.SetType{ElemType: f.objType()}
	default:
		return types.StringType
	}
}

// objType is the element type of a kObjSet field.
func (f tableField) objType() types.ObjectType {
	t := make(map[string]attr.Type, len(f.objAttrs))
	for _, name := range f.objAttrs {
		t[name] = types.StringType
	}
	return types.ObjectType{AttrTypes: t}
}

func (f tableField) description() string {
	d := f.desc
	if len(f.enum) > 0 {
		d += " One of " + joinValues(f.enum) + "."
	}
	if f.kind == kJSON {
		d += " A JSON document (use `jsonencode`)."
	}
	if f.ephemeral {
		d += " Write-only (Terraform 1.11 or later): never stored in plan or state."
	} else if f.writeOnly {
		d += " Write-only: the API never returns it, so out-of-band changes are not detected."
	}
	if f.replace {
		d += " Changing it replaces the resource."
	}
	return strings.TrimSpace(d)
}

//nolint:gocyclo // one switch per attribute kind keeps the mapping readable
func (f tableField) schemaAttr() schema.Attribute {
	req := f.mode == mRequired
	opt := f.mode == mOptional || f.mode == mOptComputed
	comp := f.mode == mOptComputed || f.mode == mComputed
	useState := f.mode == mOptComputed || f.stable
	desc := f.description()
	switch f.kind {
	case kBool:
		var pm []planmodifier.Bool
		if f.replace && f.writeOnly {
			pm = append(pm, boolplanmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.BoolRequest, resp *boolplanmodifier.RequiresReplaceIfFuncResponse) {
				resp.RequiresReplace = !recordingAfterImport(ctx, req.StateValue, req.Private)
			}, adoptDescription, adoptDescription))
		} else if f.replace {
			pm = append(pm, boolplanmodifier.RequiresReplace())
		}
		if useState {
			pm = append(pm, boolplanmodifier.UseStateForUnknown())
		}
		return schema.BoolAttribute{Description: desc, Required: req, Optional: opt, Computed: comp, Sensitive: f.sensitive, PlanModifiers: pm}
	case kInt:
		var pm []planmodifier.Int64
		if f.replace {
			pm = append(pm, int64planmodifier.RequiresReplace())
		}
		if useState {
			pm = append(pm, int64planmodifier.UseStateForUnknown())
		}
		var v []validator.Int64
		if f.intMax != 0 {
			v = append(v, intRange{f.intMin, f.intMax})
		}
		return schema.Int64Attribute{Description: desc, Required: req, Optional: opt, Computed: comp, Sensitive: f.sensitive, PlanModifiers: pm, Validators: v}
	case kStrList:
		var pm []planmodifier.List
		if f.replace {
			pm = append(pm, listplanmodifier.RequiresReplace())
		}
		if useState {
			pm = append(pm, listplanmodifier.UseStateForUnknown())
		}
		return schema.ListAttribute{Description: desc, ElementType: types.StringType, Required: req, Optional: opt, Computed: comp, Sensitive: f.sensitive, PlanModifiers: pm}
	case kStrSet:
		var pm []planmodifier.Set
		if f.replace {
			pm = append(pm, setplanmodifier.RequiresReplace())
		}
		if useState {
			pm = append(pm, setplanmodifier.UseStateForUnknown())
		}
		var v []validator.Set
		if len(f.enum) > 0 {
			v = append(v, setOf(f.enum))
		}
		return schema.SetAttribute{Description: desc, ElementType: types.StringType, Required: req, Optional: opt, Computed: comp, Sensitive: f.sensitive, PlanModifiers: pm, Validators: v}
	case kStrMap:
		if f.ephemeral {
			return schema.MapAttribute{Description: desc, ElementType: types.StringType, Required: req, Optional: opt, Sensitive: f.sensitive, WriteOnly: true}
		}
		var pm []planmodifier.Map
		if f.replace {
			pm = append(pm, mapplanmodifier.RequiresReplace())
		}
		if useState {
			pm = append(pm, mapplanmodifier.UseStateForUnknown())
		}
		return schema.MapAttribute{Description: desc, ElementType: types.StringType, Required: req, Optional: opt, Computed: comp, Sensitive: f.sensitive, PlanModifiers: pm}
	case kObjSet:
		nested := make(map[string]schema.Attribute, len(f.objAttrs))
		for _, name := range f.objAttrs {
			nested[name] = schema.StringAttribute{Required: true, Validators: []validator.String{nonEmpty{}}}
		}
		var pm []planmodifier.Set
		if f.replace {
			pm = append(pm, setplanmodifier.RequiresReplace())
		}
		if useState {
			pm = append(pm, setplanmodifier.UseStateForUnknown())
		}
		var v []validator.Set
		if f.objCheck != nil {
			v = append(v, objSetCheck{attrs: f.objAttrs, check: f.objCheck})
		}
		return schema.SetNestedAttribute{Description: desc, NestedObject: schema.NestedAttributeObject{Attributes: nested},
			Required: req, Optional: opt, Computed: comp, Sensitive: f.sensitive, PlanModifiers: pm, Validators: v}
	default:
		var pm []planmodifier.String
		if f.replace && f.writeOnly {
			pm = append(pm, stringplanmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
				resp.RequiresReplace = !recordingAfterImport(ctx, req.StateValue, req.Private)
			}, adoptDescription, adoptDescription))
		} else if f.replace {
			pm = append(pm, stringplanmodifier.RequiresReplace())
		}
		if useState {
			pm = append(pm, stringplanmodifier.UseStateForUnknown())
		}
		var v []validator.String
		if f.mode != mComputed {
			v = append(v, nonEmpty{})
		}
		if len(f.enum) > 0 {
			v = append(v, oneOf(f.enum))
		}
		if f.kind == kJSON {
			v = append(v, jsonOf[any]{what: "value"})
		}
		return schema.StringAttribute{Description: desc, Required: req, Optional: opt, Computed: comp, Sensitive: f.sensitive, PlanModifiers: pm, Validators: v}
	}
}

func (r *tableResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{"id": idAttribute(r.spec.idDesc)}
	for _, f := range r.spec.fields {
		attrs[f.name] = f.schemaAttr()
	}
	for key, a := range r.spec.secrets {
		attrs[a] = schema.StringAttribute{
			Description: "The `" + key + "` the API returns once, when the resource is created. Empty after an import.",
			Computed:    true, Sensitive: true,
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		}
	}
	resp.Schema = schema.Schema{Description: r.spec.desc, Attributes: attrs}
}

// ---- value conversion ----

func isSet(v attr.Value) bool { return v != nil && !v.IsNull() && !v.IsUnknown() }

func strElems(elems []attr.Value) []string {
	out := make([]string, 0, len(elems))
	for _, e := range elems {
		if s, ok := e.(types.String); ok && !s.IsNull() && !s.IsUnknown() {
			out = append(out, s.ValueString())
		}
	}
	return out
}

// toAPI converts a set Terraform value into its JSON form.
func (f tableField) toAPI(v attr.Value) (any, error) {
	switch tv := v.(type) {
	case types.String:
		if f.kind == kJSON {
			var doc any
			if err := json.Unmarshal([]byte(tv.ValueString()), &doc); err != nil {
				return nil, fmt.Errorf("%s: %w", f.name, err)
			}
			return doc, nil
		}
		return tv.ValueString(), nil
	case types.Bool:
		return tv.ValueBool(), nil
	case types.Int64:
		return tv.ValueInt64(), nil
	case types.List:
		return strElems(tv.Elements()), nil
	case types.Set:
		if f.kind == kObjSet {
			return objElems(tv.Elements(), f.objAttrs), nil
		}
		return strElems(tv.Elements()), nil
	case types.Map:
		out := map[string]string{}
		for k, e := range tv.Elements() {
			if s, ok := e.(types.String); ok && !s.IsNull() && !s.IsUnknown() {
				out[k] = s.ValueString()
			}
		}
		return out, nil
	}
	return nil, fmt.Errorf("%s: unsupported value %T", f.name, v)
}

// clearValue is what an update sends when an optional value is removed.
func (f tableField) clearValue() any {
	switch f.kind {
	case kStrList, kStrSet:
		return []string{}
	case kObjSet:
		return []map[string]string{}
	case kStrMap:
		return map[string]string{}
	default:
		return nil // JSON null
	}
}

func (f tableField) null() attr.Value {
	switch f.kind {
	case kBool:
		return types.BoolNull()
	case kInt:
		return types.Int64Null()
	case kStrList:
		return types.ListNull(types.StringType)
	case kStrSet:
		return types.SetNull(types.StringType)
	case kStrMap:
		return types.MapNull(types.StringType)
	case kObjSet:
		return types.SetNull(f.objType())
	default:
		return types.StringNull()
	}
}

// emptyCollection reports a known list, set or map without elements.
func emptyCollection(v attr.Value) bool {
	if v == nil || v.IsNull() || v.IsUnknown() {
		return false
	}
	switch tv := v.(type) {
	case types.List:
		return len(tv.Elements()) == 0
	case types.Set:
		return len(tv.Elements()) == 0
	case types.Map:
		return len(tv.Elements()) == 0
	}
	return false
}

func anyStrings(raw any) ([]string, bool) {
	arr, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(arr))
	for _, e := range arr {
		s, ok := e.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

func emptyJSON(raw any) bool {
	switch v := raw.(type) {
	case nil:
		return true
	case map[string]any:
		return len(v) == 0
	case []any:
		return len(v) == 0
	}
	return false
}

// fromAPI converts an API value into state. prior is the planned value on
// create and update, and the state on read.
//
//nolint:gocyclo // one case per attribute kind
func (f tableField) fromAPI(raw any, present bool, prior attr.Value) (attr.Value, error) {
	if f.ephemeral {
		return f.null(), nil
	}
	if f.writeOnly || f.local {
		if isSet(prior) {
			return prior, nil
		}
		return f.null(), nil
	}
	// An optional value left out of the configuration stays null when the
	// API answers with its empty form.
	unconfigured := f.mode == mOptional && (prior == nil || prior.IsNull())
	if !present || raw == nil {
		// The API leaves an emptied collection out. Terraform refuses a plan
		// of "empty" that comes back as null.
		if emptyCollection(prior) {
			return prior, nil
		}
		return f.null(), nil
	}
	switch f.kind {
	case kString:
		s, ok := raw.(string)
		if !ok {
			s = fmt.Sprint(raw)
		}
		return nullableString(s), nil
	case kJSON:
		canon, err := canonicalJSON(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.name, err)
		}
		if unconfigured && emptyJSON(raw) {
			return f.null(), nil
		}
		if p, ok := prior.(types.String); ok && isSet(p) {
			var doc any
			if json.Unmarshal([]byte(p.ValueString()), &doc) == nil {
				if c, err := canonicalJSON(doc); err == nil && c == canon {
					return p, nil
				}
			}
		}
		return types.StringValue(canon), nil
	case kBool:
		b, ok := raw.(bool)
		if !ok {
			return nil, fmt.Errorf("%s: expected a boolean, got %T", f.name, raw)
		}
		return types.BoolValue(b), nil
	case kInt:
		n, ok := raw.(float64)
		if !ok || n != math.Trunc(n) {
			return nil, fmt.Errorf("%s: expected an integer, got %v", f.name, raw)
		}
		return types.Int64Value(int64(n)), nil
	case kStrList, kStrSet:
		vals, ok := anyStrings(raw)
		if !ok {
			return nil, fmt.Errorf("%s: expected a list of strings", f.name)
		}
		if unconfigured && len(vals) == 0 {
			return f.null(), nil
		}
		if f.kind == kStrSet {
			return stringSet(vals), nil
		}
		return stringList(vals), nil
	case kStrMap:
		m, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s: expected an object of strings", f.name)
		}
		if unconfigured && len(m) == 0 {
			return f.null(), nil
		}
		out := make(map[string]string, len(m))
		for k, v := range m {
			s, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("%s.%s: expected a string", f.name, k)
			}
			out[k] = s
		}
		return stringMap(out), nil
	case kObjSet:
		return f.objSetFromAPI(raw, unconfigured)
	}
	return nil, fmt.Errorf("%s: unsupported kind", f.name)
}

// ---- reading and writing the whole object ----

func getObject(ctx context.Context, get func(context.Context, any) diag.Diagnostics, diags *diag.Diagnostics) map[string]attr.Value {
	var obj types.Object
	diags.Append(get(ctx, &obj)...)
	if diags.HasError() {
		return nil
	}
	return obj.Attributes()
}

func strAttr(vals map[string]attr.Value, name string) string {
	if s, ok := vals[name].(types.String); ok && isSet(s) {
		return s.ValueString()
	}
	return ""
}

// body builds a request body from the planned values; write-only
// attributes come from the configuration.
func (s tableSpec) body(plan, state, config map[string]attr.Value, update bool) (map[string]any, error) {
	for _, group := range s.exactlyOne {
		if s.countSet(group, plan, config) != 1 {
			return nil, fmt.Errorf("set exactly one of %s", strings.Join(group, ", "))
		}
	}
	for _, group := range s.atMostOne {
		if s.countSet(group, plan, config) > 1 {
			return nil, fmt.Errorf("set at most one of %s", strings.Join(group, ", "))
		}
	}
	if s.check != nil {
		if err := s.check(plan); err != nil {
			return nil, err
		}
	}
	out := map[string]any{}
	for _, f := range s.fields {
		if !f.settable() || (update && f.replace) {
			continue
		}
		v := plan[f.name]
		if f.ephemeral {
			v = config[f.name]
		}
		switch {
		case isSet(v):
			val, err := f.toAPI(v)
			if err != nil {
				return nil, err
			}
			out[f.reqKey()] = val
		case f.sendDefault != nil && (!update || s.fullUpdate):
			out[f.reqKey()] = f.sendDefault
		case update && !s.fullUpdate && f.mode == mOptional && !f.noClear && isSet(state[f.name]):
			out[f.reqKey()] = f.clearValue()
		}
	}
	if update && s.updateExtra != nil {
		for k, v := range s.updateExtra(plan, state) {
			out[k] = v
		}
	}
	return out, nil
}

// countSet counts the attributes of group that are set; write-only
// (ephemeral) attributes are read from the configuration.
func (s tableSpec) countSet(group []string, plan, config map[string]attr.Value) int {
	count := 0
	for _, name := range group {
		source := plan
		if s.field(name).ephemeral {
			source = config
		}
		if source[name] != nil && !source[name].IsNull() {
			count++
		}
	}
	return count
}

// override returns the replacement request of writeOverride, if any.
func (s tableSpec) override(plan, state, config map[string]attr.Value, update bool) (string, map[string]any, error) {
	if s.writeOverride == nil {
		return "", nil, nil
	}
	return s.writeOverride(plan, state, config, update)
}

func (s tableSpec) field(name string) tableField {
	for _, f := range s.fields {
		if f.name == name {
			return f
		}
	}
	return tableField{}
}

// toState maps an API object onto every attribute.
func (s tableSpec) toState(obj client.Object, id string, prior map[string]attr.Value) (map[string]attr.Value, error) {
	out := map[string]attr.Value{"id": types.StringValue(id)}
	for _, f := range s.fields {
		if f.pathParam {
			if v, ok := obj[f.outKey()].(string); ok && v != "" && f.out != "" {
				out[f.name] = types.StringValue(v)
			} else {
				out[f.name] = prior[f.name]
			}
			if out[f.name] == nil {
				out[f.name] = types.StringNull()
			}
			continue
		}
		raw, present := obj[f.outKey()]
		v, err := f.fromAPI(raw, present, prior[f.name])
		if err != nil {
			return nil, err
		}
		out[f.name] = v
	}
	for _, a := range s.secrets {
		if isSet(prior[a]) {
			out[a] = prior[a]
		} else {
			out[a] = types.StringNull()
		}
	}
	return out, nil
}

func (s tableSpec) parentID(vals map[string]attr.Value) string {
	if s.parentAttr == "" {
		return ""
	}
	return strAttr(vals, s.parentAttr)
}

func (s tableSpec) itemPath(vals map[string]attr.Value, id string) (string, error) {
	var params []string
	if p := s.parentID(vals); s.parentAttr != "" {
		params = append(params, p)
	}
	if !s.singleton {
		params = append(params, id)
	}
	return client.Expand(s.item, params...)
}

func (s tableSpec) collectionPath(vals map[string]attr.Value) (string, error) {
	if s.parentAttr != "" {
		return client.Expand(s.collection, s.parentID(vals))
	}
	return client.Expand(s.collection)
}

func (s tableSpec) idKeyOr() string {
	if s.idKey != "" {
		return s.idKey
	}
	return "id"
}

func (s tableSpec) singletonID(vals map[string]attr.Value) string {
	if s.fixedID != "" {
		return s.fixedID
	}
	return s.parentID(vals)
}

func (r *tableResource) setState(ctx context.Context, st interface {
	Set(context.Context, any) diag.Diagnostics
}, obj client.Object, id string, prior map[string]attr.Value, diags *diag.Diagnostics) {
	vals, err := r.spec.toState(obj, id, prior)
	if err != nil {
		diags.AddError("Unexpected API response", err.Error())
		return
	}
	o, d := types.ObjectValue(r.spec.attrTypes(), vals)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	diags.Append(st.Set(ctx, o)...)
}

func (r *tableResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	s := r.spec
	plan := getObject(ctx, req.Plan.Get, &resp.Diagnostics)
	config := getObject(ctx, req.Config.Get, &resp.Diagnostics)
	if plan == nil || config == nil {
		return
	}
	body, err := s.body(plan, nil, config, false)
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}
	var route, id string
	method := s.createMethod
	overrideMethod, overrideBody, err := s.override(plan, nil, config, false)
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}
	switch {
	case overrideMethod != "":
		method, body = overrideMethod, overrideBody
		id = s.singletonID(plan)
		route, err = s.itemPath(plan, id)
	case s.singleton:
		id = s.singletonID(plan)
		route, err = s.itemPath(plan, "")
		if method == "" {
			method = s.updateMethod
		}
	case method == http.MethodPut:
		id = strAttr(plan, s.idFromAttr)
		route, err = s.itemPath(plan, id)
	default:
		method = http.MethodPost
		route, err = s.collectionPath(plan)
	}
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}
	var in any = body
	if len(body) == 0 && s.singleton && s.createMethod == http.MethodPost {
		in = nil // a bodiless action route, e.g. generating a key pair
	}
	res, err := r.client.Call(ctx, method, route, nil, in)
	if err != nil {
		apiError(&resp.Diagnostics, "create "+s.typeName, err)
		return
	}
	obj := res
	if s.createWrap != "" {
		inner, ok := res[s.createWrap].(map[string]any)
		if !ok {
			resp.Diagnostics.AddError("Unexpected API response", "the create response has no "+s.createWrap+" object")
			return
		}
		obj = inner
	}
	if id == "" {
		if s.idFromAttr != "" {
			id = strAttr(plan, s.idFromAttr)
		} else {
			id, _ = obj[s.idKeyOr()].(string)
		}
	}
	if id == "" {
		resp.Diagnostics.AddError("Unexpected API response", "the create response has no "+s.idKeyOr())
		return
	}
	prior := map[string]attr.Value{}
	for k, v := range plan {
		prior[k] = v
	}
	for key, a := range s.secrets {
		if v, ok := res[key].(string); ok && v != "" {
			prior[a] = types.StringValue(v)
		} else {
			prior[a] = types.StringNull()
		}
	}
	r.setState(ctx, &resp.State, obj, id, prior, &resp.Diagnostics)
}

func (r *tableResource) fetch(ctx context.Context, vals map[string]attr.Value, id string) (client.Object, error) {
	s := r.spec
	if s.readFromList {
		route, err := s.collectionPath(vals)
		if err != nil {
			return nil, err
		}
		return r.client.FindObject(ctx, route, s.idKeyOr(), id)
	}
	route, err := s.itemPath(vals, id)
	if err != nil {
		return nil, err
	}
	return r.client.Call(ctx, http.MethodGet, route, nil, nil)
}

func (r *tableResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	state := getObject(ctx, req.State.Get, &resp.Diagnostics)
	if state == nil {
		return
	}
	id := strAttr(state, "id")
	obj, err := r.fetch(ctx, state, id)
	if client.IsNotFound(err) || (err == nil && r.spec.gone != nil && r.spec.gone(obj)) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "read "+r.spec.typeName, err)
		return
	}
	r.setState(ctx, &resp.State, obj, id, state, &resp.Diagnostics)
}

func (r *tableResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	s := r.spec
	plan := getObject(ctx, req.Plan.Get, &resp.Diagnostics)
	state := getObject(ctx, req.State.Get, &resp.Diagnostics)
	config := getObject(ctx, req.Config.Get, &resp.Diagnostics)
	if plan == nil || state == nil || config == nil {
		return
	}
	id := strAttr(state, "id")
	if adopting(ctx, req.Private.GetKey) {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, adoptKey, nil)...)
		if s.updateMethod == "" {
			// After an import the only planned change on a resource without
			// an update route is recording write-only inputs (any other change
			// replaces it): keep them in state without an API call.
			merged := make(map[string]attr.Value, len(state))
			for k, v := range state {
				merged[k] = v
				if pv, ok := plan[k]; ok && !pv.IsUnknown() {
					merged[k] = pv
				}
			}
			o, d := types.ObjectValue(s.attrTypes(), merged)
			resp.Diagnostics.Append(d...)
			if !resp.Diagnostics.HasError() {
				resp.Diagnostics.Append(resp.State.Set(ctx, o)...)
			}
			return
		}
	}
	if s.updateMethod == "" {
		resp.Diagnostics.AddError("Update not supported", s.typeName+" has no update route; every change replaces it.")
		return
	}
	body, err := s.body(plan, state, config, true)
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}
	method := s.updateMethod
	overrideMethod, overrideBody, err := s.override(plan, state, config, true)
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}
	if overrideMethod != "" {
		method, body = overrideMethod, overrideBody
	}
	var route string
	if method == http.MethodPost {
		route, err = s.collectionPath(plan)
		if err == nil && s.idFromAttr != "" {
			body[s.idKeyOr()] = id
		}
	} else {
		route, err = s.itemPath(state, id)
	}
	if err != nil {
		resp.Diagnostics.AddError("Invalid configuration", err.Error())
		return
	}
	obj, err := r.client.Call(ctx, method, route, nil, body)
	if err != nil {
		apiError(&resp.Diagnostics, "update "+s.typeName, err)
		return
	}
	prior := map[string]attr.Value{}
	for k, v := range plan {
		prior[k] = v
	}
	for _, a := range s.secrets {
		prior[a] = state[a]
	}
	r.setState(ctx, &resp.State, obj, id, prior, &resp.Diagnostics)
}

func (r *tableResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	s := r.spec
	state := getObject(ctx, req.State.Get, &resp.Diagnostics)
	if state == nil {
		return
	}
	id := strAttr(state, "id")
	route, err := s.itemPath(state, id)
	if err != nil {
		resp.Diagnostics.AddError("Invalid state", err.Error())
		return
	}
	switch s.deleteMode {
	case "forget":
		resp.Diagnostics.AddWarning("Removed from state only",
			s.typeName+" has no delete route; the object stays in OhAuthCat and Terraform no longer manages it.")
		return
	case "reset":
		_, err = r.client.Call(ctx, s.updateMethod, route, nil, s.resetBody)
	case "post":
		_, err = r.client.Call(ctx, http.MethodPost, route+s.deleteSuffix, nil, nil)
	default:
		_, err = r.client.Call(ctx, http.MethodDelete, route, nil, nil)
	}
	if err != nil && !client.IsNotFound(err) {
		apiError(&resp.Diagnostics, "delete "+s.typeName, err)
	}
}

// ImportState accepts the ID, "<parent>/<id>" for child objects, the parent
// ID for per-parent singletons, and the fixed ID for environment singletons.
func (r *tableResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	s := r.spec
	id := req.ID
	switch {
	case s.singleton && s.fixedID != "":
		if id != s.fixedID {
			resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Import %s with the ID %q.", s.typeName, s.fixedID))
			return
		}
	case s.singleton:
		if id == "" || strings.Contains(id, "/") {
			resp.Diagnostics.AddError("Invalid import ID", "Import "+s.typeName+" with the "+s.parentAttr+" value.")
			return
		}
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(s.parentAttr), id)...)
	case s.parentAttr != "":
		parent, child, ok := strings.Cut(id, "/")
		if !ok || parent == "" || child == "" || strings.Contains(child, "/") {
			resp.Diagnostics.AddError("Invalid import ID", "Import "+s.typeName+" with \"<"+s.parentAttr+">/<id>\".")
			return
		}
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(s.parentAttr), parent)...)
		id = child
	}
	if s.idFromAttr != "" {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(s.idFromAttr), id)...)
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	if s.hasWriteOnlyReplace() {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, adoptKey, []byte("true"))...)
	}
}

// hasWriteOnlyReplace reports whether the resource has an input that forces
// replacement and that the API never returns, which an import cannot read.
func (s *tableSpec) hasWriteOnlyReplace() bool {
	for _, f := range s.fields {
		if f.replace && f.writeOnly {
			return true
		}
	}
	return false
}
