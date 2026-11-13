// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// objStrings returns the string attributes of one set member, and false
// when any of them is null or unknown.
func objStrings(e attr.Value, names []string) (map[string]string, bool) {
	obj, ok := e.(types.Object)
	if !ok || obj.IsNull() || obj.IsUnknown() {
		return nil, false
	}
	vals := obj.Attributes()
	out := make(map[string]string, len(names))
	for _, name := range names {
		s, ok := vals[name].(types.String)
		if !ok || s.IsNull() || s.IsUnknown() {
			return nil, false
		}
		out[name] = s.ValueString()
	}
	return out, true
}

// objElems converts the known members of an object set into JSON objects.
func objElems(elems []attr.Value, names []string) []map[string]string {
	out := make([]map[string]string, 0, len(elems))
	for _, e := range elems {
		if m, ok := objStrings(e, names); ok {
			out = append(out, m)
		}
	}
	return out
}

// objSetFromAPI converts a JSON array of objects into a kObjSet value.
func (f tableField) objSetFromAPI(raw any, unconfigured bool) (attr.Value, error) {
	arr, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("%s: expected a list of objects", f.name)
	}
	if unconfigured && len(arr) == 0 {
		return f.null(), nil
	}
	elemType := f.objType()
	elems := make([]attr.Value, 0, len(arr))
	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s: expected a list of objects", f.name)
		}
		vals := make(map[string]attr.Value, len(f.objAttrs))
		for _, name := range f.objAttrs {
			s, ok := m[name].(string)
			if !ok {
				return nil, fmt.Errorf("%s.%s: expected a string", f.name, name)
			}
			vals[name] = types.StringValue(s)
		}
		obj, diags := types.ObjectValue(elemType.AttrTypes, vals)
		if diags.HasError() {
			return nil, fmt.Errorf("%s: invalid object", f.name)
		}
		elems = append(elems, obj)
	}
	set, diags := types.SetValue(elemType, elems)
	if diags.HasError() {
		return nil, fmt.Errorf("%s: invalid set", f.name)
	}
	return set, nil
}

// objSetCheck runs a per-member check on a kObjSet attribute.
type objSetCheck struct {
	attrs []string
	check func(map[string]string) string
}

var _ validator.Set = objSetCheck{}

func (objSetCheck) Description(context.Context) string { return "every member must be valid" }

func (c objSetCheck) MarkdownDescription(ctx context.Context) string { return c.Description(ctx) }

func (c objSetCheck) ValidateSet(_ context.Context, req validator.SetRequest, resp *validator.SetResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	for _, e := range req.ConfigValue.Elements() {
		m, ok := objStrings(e, c.attrs)
		if !ok {
			continue
		}
		if problem := c.check(m); problem != "" {
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid set member", problem)
		}
	}
}
