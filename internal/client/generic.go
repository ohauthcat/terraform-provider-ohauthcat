// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

// Object is one decoded JSON object from the API. The resources that are
// described by a field table in the provider use it instead of a struct.
type Object = map[string]any

// Call sends one request and decodes a JSON object answer. in is encoded as
// the JSON body when non-nil. A 204 or empty body returns an empty Object.
func (c *Client) Call(ctx context.Context, method, path string, query url.Values, in any) (Object, error) {
	out := Object{}
	if err := c.do(ctx, method, path, query, in, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// FindObject walks a list route and returns the object whose key equals
// value, or a NotFound APIError.
func (c *Client) FindObject(ctx context.Context, path, key, value string) (Object, error) {
	o, err := findInList(ctx, c, path, nil, func(o Object) bool {
		s, ok := o[key].(string)
		return ok && s == value
	})
	if err != nil {
		return nil, err
	}
	return *o, nil
}

// Expand fills the {placeholders} of a route template in order, escaping
// each value as one path segment. It fails when the counts differ or a
// value is empty, so a request never reaches the wrong route.
func Expand(template string, values ...string) (string, error) {
	var b strings.Builder
	rest := template
	for _, v := range values {
		open := strings.IndexByte(rest, '{')
		end := strings.IndexByte(rest, '}')
		if open < 0 || end < open {
			return "", fmt.Errorf("route %s has fewer parameters than values", template)
		}
		if v == "" {
			return "", fmt.Errorf("route %s: empty parameter %s", template, rest[open:end+1])
		}
		b.WriteString(rest[:open])
		b.WriteString(seg(v))
		rest = rest[end+1:]
	}
	if strings.ContainsAny(rest, "{}") {
		return "", fmt.Errorf("route %s has more parameters than values", template)
	}
	b.WriteString(rest)
	return b.String(), nil
}
