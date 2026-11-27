// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"ohauthcat.com/terraform-provider-ohauthcat/internal/client"
)

// TestMain runs the unit and acceptance tests as usual. With -sweep it runs
// only the sweepers, which delete what interrupted acceptance runs left in
// the acceptance environment:
//
//	OHAUTHCAT_BASE_URL=… OHAUTHCAT_API_KEY=… \
//	  go test ./internal/provider -v -sweep=acceptance -timeout 10m
func TestMain(m *testing.M) {
	resource.TestMain(m)
}

func init() {
	resource.AddTestSweepers("ohauthcat_webhook_endpoint", &resource.Sweeper{Name: "ohauthcat_webhook_endpoint", F: sweepEnvironmentObjects(client.PathWebhooks, client.PathWebhook, func(o client.Object) bool {
		return strings.Contains(str(o["url"]), accPrefix)
	})})
	resource.AddTestSweepers("ohauthcat_portal_profile", &resource.Sweeper{Name: "ohauthcat_portal_profile", F: sweepEnvironmentObjects(client.PathPortalProfiles, client.PathPortalProfile, func(o client.Object) bool {
		return strings.HasPrefix(str(o["name"]), accPrefix)
	})})
	resource.AddTestSweepers("ohauthcat_role_assignment_rule", &resource.Sweeper{Name: "ohauthcat_role_assignment_rule", F: sweepEnvironmentObjects(client.PathRoleRules, client.PathRoleRule, func(o client.Object) bool {
		m, _ := o["match"].(map[string]any)
		return strings.HasPrefix(str(m["idp_group"]), accPrefix)
	})})
	resource.AddTestSweepers("ohauthcat_organization", &resource.Sweeper{Name: "ohauthcat_organization", F: sweepOrganizations})
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// sweepClient builds an API client for the sweepers, refusing any target
// accGuard refuses.
func sweepClient() (*client.Client, error) {
	base := os.Getenv(EnvBaseURL)
	if err := accTargetAllowed(base); err != nil {
		return nil, err
	}
	key := os.Getenv(EnvAPIKey)
	if key == "" {
		return nil, fmt.Errorf("%s must be set to sweep", EnvAPIKey)
	}
	return client.New(client.Config{BaseURL: base, APIKey: key, UserAgent: "terraform-provider-ohauthcat-sweeper"})
}

// listAll walks every page of a list route.
func listAll(ctx context.Context, c *client.Client, path string, base url.Values) ([]client.Object, error) {
	q := url.Values{}
	for k, v := range base {
		q[k] = v
	}
	q.Set("limit", "100")
	var out []client.Object
	for range 1000 {
		page, err := c.Call(ctx, http.MethodGet, path, q, nil)
		if err != nil {
			return nil, err
		}
		data, _ := page["data"].([]any)
		for _, d := range data {
			if o, ok := d.(map[string]any); ok {
				out = append(out, o)
			}
		}
		next := str(page["next_cursor"])
		if more, _ := page["has_more"].(bool); !more || next == "" {
			break
		}
		q.Set("after", next)
	}
	return out, nil
}

// deleteByID deletes one object; an object that is already gone counts as
// deleted.
func deleteByID(ctx context.Context, c *client.Client, template, id string) error {
	path, err := client.Expand(template, id)
	if err != nil {
		return err
	}
	if _, err := c.Call(ctx, http.MethodDelete, path, nil, nil); err != nil && !client.IsNotFound(err) {
		return fmt.Errorf("delete %s: %w", path, err)
	}
	return nil
}

func sweepEnvironmentObjects(list, one string, match func(client.Object) bool) func(string) error {
	return func(string) error {
		ctx := context.Background()
		c, err := sweepClient()
		if err != nil {
			return err
		}
		objs, err := listAll(ctx, c, list, nil)
		if err != nil {
			return err
		}
		for _, o := range objs {
			if match(o) {
				if err := deleteByID(ctx, c, one, str(o["id"])); err != nil {
					return err
				}
			}
		}
		return nil
	}
}

// sweepOrganizations deletes every tf-acc organization with the
// connections, directories and policies it owns, children first.
func sweepOrganizations(string) error {
	ctx := context.Background()
	c, err := sweepClient()
	if err != nil {
		return err
	}
	orgs, err := listAll(ctx, c, client.PathOrganizations, nil)
	if err != nil {
		return err
	}
	var policies []client.Object
	for _, org := range orgs {
		if !strings.HasPrefix(str(org["name"]), accPrefix) {
			continue
		}
		id := str(org["id"])
		if policies == nil {
			if policies, err = listAll(ctx, c, client.PathPolicies, nil); err != nil {
				return err
			}
		}
		for _, p := range policies {
			if str(p["organization_id"]) == id {
				if err := deleteByID(ctx, c, client.PathPolicy, str(p["id"])); err != nil {
					return err
				}
			}
		}
		for _, child := range []struct{ list, one string }{
			{client.PathConnections, client.PathConnection},
			{client.PathDirectories, client.PathDirectory},
		} {
			objs, err := listAll(ctx, c, child.list, url.Values{"organization": {id}})
			if err != nil {
				return err
			}
			for _, o := range objs {
				if err := deleteByID(ctx, c, child.one, str(o["id"])); err != nil {
					return err
				}
			}
		}
		if err := deleteByID(ctx, c, client.PathOrganization, id); err != nil {
			return err
		}
	}
	return nil
}
