// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func idAttribute(desc string) schema.StringAttribute {
	return schema.StringAttribute{
		Description:   desc,
		Computed:      true,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

// computedString is a server-owned value that may change between applies.
func computedString(desc string) schema.StringAttribute {
	return schema.StringAttribute{Description: desc, Computed: true}
}

// computedStableString is a server-owned value fixed at creation.
func computedStableString(desc string) schema.StringAttribute {
	return schema.StringAttribute{
		Description:   desc,
		Computed:      true,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

// replaceString is a required value that cannot change in place.
func replaceString(desc string, v ...validator.String) schema.StringAttribute {
	return schema.StringAttribute{
		Description:   desc + " Changing it replaces the resource.",
		Required:      true,
		Validators:    v,
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
	}
}

// optReplaceString is an optional value that cannot change in place.
func optReplaceString(desc string, sensitive bool, v ...validator.String) schema.StringAttribute {
	return schema.StringAttribute{
		Description:   desc + " Changing it replaces the resource.",
		Optional:      true,
		Sensitive:     sensitive,
		Validators:    v,
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
	}
}

// writeOnlyReplaceString is a sensitive optional string the API accepts but
// never returns. A change replaces the resource, except right after an import
// (adoptKey in private state) when state cannot hold the value yet: the first
// apply then only records it.
func writeOnlyReplaceString(desc string, v ...validator.String) schema.StringAttribute {
	a := notReturnedReplaceString(desc, v...)
	a.Sensitive = true
	return a
}

// notReturnedReplaceString is writeOnlyReplaceString for a value that is not
// secret.
func notReturnedReplaceString(desc string, v ...validator.String) schema.StringAttribute {
	return schema.StringAttribute{
		Description: desc + " Changing it replaces the resource.",
		Optional:    true,
		Validators:  v,
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIf(
			func(ctx context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
				resp.RequiresReplace = !recordingAfterImport(ctx, req.StateValue, req.Private)
			}, adoptDescription, adoptDescription)},
	}
}

const adoptDescription = "Changing it replaces the resource, except when recording it after an import."

// recordingAfterImport reports whether a write-only input is only being
// recorded: state has no value for it yet and the resource was just imported.
func recordingAfterImport(ctx context.Context, stateValue attr.Value, private privateGetter) bool {
	return stateValue.IsNull() && private != nil && adopting(ctx, private.GetKey)
}

// privateGetter is the private state a plan modifier request carries.
type privateGetter interface {
	GetKey(context.Context, string) ([]byte, diag.Diagnostics)
}

func joinValues(v []string) string { return "`" + strings.Join(v, "`, `") + "`" }

// setOf restricts every member of a string set to a fixed list.
type setOf []string

var _ validator.Set = setOf(nil)

func (s setOf) Description(context.Context) string {
	return "members must be one of: " + strings.Join(s, ", ")
}

func (s setOf) MarkdownDescription(ctx context.Context) string { return s.Description(ctx) }

func (s setOf) ValidateSet(_ context.Context, req validator.SetRequest, resp *validator.SetResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	for _, e := range req.ConfigValue.Elements() {
		str, ok := e.(types.String)
		if !ok || str.IsUnknown() || str.IsNull() {
			continue
		}
		found := false
		for _, allowed := range s {
			if str.ValueString() == allowed {
				found = true
				break
			}
		}
		if !found {
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid set member",
				fmt.Sprintf("%q: %s", str.ValueString(), s.Description(context.Background())))
		}
	}
}

// setNotEmpty requires at least one member.
type setNotEmpty struct{}

var _ validator.Set = setNotEmpty{}

func (setNotEmpty) Description(context.Context) string { return "must contain at least one member" }

func (s setNotEmpty) MarkdownDescription(ctx context.Context) string { return s.Description(ctx) }

func (setNotEmpty) ValidateSet(_ context.Context, req validator.SetRequest, resp *validator.SetResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if len(req.ConfigValue.Elements()) == 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "Empty set", "At least one member is required.")
	}
}
