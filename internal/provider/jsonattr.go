// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// decodeStrict decodes JSON into out and refuses unknown fields and
// trailing data, so typos fail at plan time.
func decodeStrict(raw string, out any) error {
	dec := json.NewDecoder(bytes.NewReader([]byte(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return err
	}
	if dec.More() {
		return fmt.Errorf("unexpected data after the JSON value")
	}
	return nil
}

// canonicalJSON re-encodes v with sorted keys (the form jsonencode
// produces), so equal documents compare equal.
func canonicalJSON(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	var generic any
	if err := json.Unmarshal(b, &generic); err != nil {
		return "", err
	}
	b, err = json.Marshal(generic)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// keepEquivalentJSON returns the prior text when it decodes to the same
// document as apiJSON, so formatting differences never show as drift.
func keepEquivalentJSON[T any](prior types.String, apiJSON string) types.String {
	if prior.IsNull() || prior.IsUnknown() {
		return types.StringValue(apiJSON)
	}
	var v T
	if decodeStrict(prior.ValueString(), &v) != nil {
		return types.StringValue(apiJSON)
	}
	if c, err := canonicalJSON(v); err == nil && c == apiJSON {
		return prior
	}
	return types.StringValue(apiJSON)
}

// jsonOf validates that a string decodes strictly into T.
type jsonOf[T any] struct{ what string }

func (j jsonOf[T]) Description(context.Context) string {
	return "must be a JSON " + j.what + " (use jsonencode)"
}

func (j jsonOf[T]) MarkdownDescription(ctx context.Context) string { return j.Description(ctx) }

func (j jsonOf[T]) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var v T
	if err := decodeStrict(req.ConfigValue.ValueString(), &v); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid JSON", "Not a valid "+j.what+": "+err.Error())
	}
}
