// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"ohauthcat.com/terraform-provider-ohauthcat/internal/client"
)

// Common field shapes.
func createdAt() tableField {
	return tableField{name: "created_at", kind: kString, mode: mComputed, stable: true, desc: "Creation time (RFC 3339)."}
}

// versionCreatedAt is the creation time of the current version of an object
// whose every change creates a new version, so it changes on each update.
func versionCreatedAt() tableField {
	return tableField{name: "created_at", kind: kString, mode: mComputed, desc: "Creation time of the current version (RFC 3339)."}
}

func updatedAt() tableField {
	return tableField{name: "updated_at", kind: kString, mode: mComputed, desc: "Last change (RFC 3339)."}
}

func orgScope(desc string) tableField {
	return tableField{name: "organization_id", api: "organization", kind: kString, mode: mOptional, replace: true, noClear: true,
		desc: desc}
}

var (
	riskReasons   = []string{"impossible_travel", "brute_force", "new_country", "unrecognized_device"}
	oauthGrants   = []string{"authorization_code", "refresh_token", "client_credentials", "urn:ietf:params:oauth:grant-type:device_code"}
	noticeKinds   = []string{"cert_expiry", "connection_error", "domain_record_missing", "scim_auth_failure"}
	idTokenAlgs   = []string{"ES256", "RS256"}
	jwtAlgorithms = []string{"RS256", "ES256", "EdDSA"}
)

var organizationProfileSpec = tableSpec{
	typeName: "organization_profile",
	desc: "An organization's public profile: slug, logo and primary colour, used by the setup portal and hosted pages. " +
		"One per organization; destroying it clears the three values. Import with the organization ID.",
	idDesc:       "The organization ID.",
	item:         client.PathOrganizationProfile,
	parentAttr:   "organization_id",
	singleton:    true,
	updateMethod: http.MethodPatch,
	deleteMode:   "reset",
	resetBody:    map[string]any{"slug": nil, "logo_url": nil, "primary_color": nil},
	fields: []tableField{
		{name: "organization_id", kind: kString, mode: mRequired, replace: true, pathParam: true, desc: "Organization ID (`org_…`)."},
		{name: "slug", kind: kString, mode: mOptional, desc: "URL slug, unique in the environment (`organization_slug_taken` when used)."},
		{name: "logo_url", kind: kString, mode: mOptional, desc: "A logo URL returned by the logo upload for this environment (Pro and above)."},
		{name: "primary_color", kind: kString, mode: mOptional, desc: "Primary colour, hex (Pro and above)."},
		{name: "effective_logo_url", kind: kString, mode: mComputed, desc: "`logo_url`, or the environment logo when unset."},
	},
}

var connectionShareSpec = tableSpec{
	typeName: "connection_share",
	desc: "Shares an SSO connection with another organization for the listed routing domains. There is no update " +
		"route, so every change replaces the share. Import with `<connection_id>/<share_id>`.",
	idDesc:       "Share ID.",
	collection:   client.PathConnectionShares,
	item:         client.PathConnectionShare,
	parentAttr:   "connection_id",
	readFromList: true,
	gone:         func(o client.Object) bool { s, _ := o["revoked_at"].(string); return s != "" },
	fields: []tableField{
		{name: "connection_id", kind: kString, mode: mRequired, replace: true, pathParam: true, desc: "The shared connection (`conn_…`)."},
		{name: "organization_id", api: "organization", out: "organization_id", kind: kString, mode: mRequired, replace: true,
			desc: "The organization that receives the connection."},
		{name: "routing_domains", kind: kStrSet, mode: mRequired, replace: true, desc: "Domains routed to the connection for that organization."},
		{name: "owner_consent", kind: kBool, mode: mRequired, replace: true, writeOnly: true,
			desc: "Confirms the owning organization agreed to the share; must be `true`."},
		{name: "owner_organization_id", kind: kString, mode: mComputed, stable: true, desc: "The organization that owns the connection."},
		createdAt(),
	},
}

// sourceCredentialKeys documents the credential keys of each pulled source.
const sourceCredentialKeys = "`rippling_hris`: `api_token`. " +
	"`workday`: `report_url` (an https RaaS JSON report on a workday.com or myworkday.com host), `username`, `password`. " +
	"`hibob`: `service_user_id`, `token`. `personio`: `client_id`, `client_secret`. `gusto`: `access_token`, `company_id`. " +
	"`sftp_csv`: `host`, optional `port` (default 22), `username`, `host_key_fingerprint` (SHA256, as `ssh-keygen -l` prints it), " +
	"`path` (absolute; the last segment may be a glob), and `private_key` unless `ohauthcat_directory_source_ssh_key` generated a key pair."

var directorySourceSpec = tableSpec{
	typeName: "directory_source",
	desc: "Credentials and poll interval of a pulled directory (`bamboohr`, `rippling_hris`, `google_admin_sdk`, `sftp_csv`, `workday`, " +
		"`hibob`, `personio` or `gusto`). The API checks the credentials, stores them sealed and starts polling. Set `credentials_wo` " +
		"(Terraform 1.11 or later; never stored in state, bump `credentials_wo_version` to send new values) or `credentials` (kept in state). " +
		"When only `sync_interval_minutes` changes, the provider sends `PATCH` and the stored credentials stay as they are. " +
		"Interval-only mode: leave both `credentials` and `credentials_wo` unset and set `sync_interval_minutes`; the provider then only " +
		"manages the interval of a source that is already connected (create and update send `PATCH`, never credentials). Use it for Gusto, " +
		"BambooHR and Google Workspace (`google_admin_sdk`), which connect by OAuth (an interactive browser consent Terraform cannot perform; " +
		"BambooHR and Google Workspace connect only this way, so their sources are interval-only): " +
		"create the `gusto`, `bamboohr` or `google_admin_sdk` directory with `ohauthcat_directory`, connect it from the setup portal or the dashboard, then declare this resource with only `directory_id` and " +
		"`sync_interval_minutes`. Setting credentials on an OAuth-connected source would replace the OAuth connection. " +
		"There is no delete route: destroying only removes it from state; delete the directory to stop syncing. Import with the directory ID.",
	idDesc:        "The directory ID.",
	item:          client.PathDirectorySource,
	parentAttr:    "directory_id",
	singleton:     true,
	updateMethod:  http.MethodPut,
	fullUpdate:    true,
	deleteMode:    "forget",
	atMostOne:     [][]string{{"credentials", "credentials_wo"}},
	writeOverride: directorySourceIntervalOnly,
	fields: []tableField{
		{name: "directory_id", kind: kString, mode: mRequired, replace: true, pathParam: true, desc: "Directory ID (`dir_…`)."},
		{name: "credentials", kind: kStrMap, mode: mOptional, sensitive: true, writeOnly: true, noClear: true,
			desc: "The source credentials, stored in state (treat state as secret). " + sourceCredentialKeys},
		{name: "credentials_wo", api: "credentials", kind: kStrMap, mode: mOptional, sensitive: true, ephemeral: true,
			desc: "The source credentials, sent on create and whenever `credentials_wo_version` changes. " + sourceCredentialKeys},
		{name: "credentials_wo_version", kind: kInt, mode: mOptional, local: true,
			desc: "Change it to send `credentials_wo` again (write-only values never show a diff)."},
		{name: "sync_interval_minutes", kind: kInt, mode: mOptComputed, intMin: 5, intMax: 1440,
			desc: "Minutes between successful polls (5 to 1440; default 5). Required when neither credentials attribute is set."},
		{name: "kind", kind: kString, mode: mComputed, desc: "Source kind."},
		{name: "next_sync_at", kind: kString, mode: mComputed, desc: "Next scheduled poll."},
		{name: "last_synced_at", kind: kString, mode: mComputed, desc: "Last successful poll."},
		{name: "last_error", kind: kString, mode: mComputed, desc: "Last poll error."},
		{name: "failures", kind: kInt, mode: mComputed, desc: "Consecutive failed polls."},
	},
}

// directorySourceIntervalOnly sends PATCH {sync_interval_minutes} when no
// credentials are configured (an OAuth-connected source) or when an update
// leaves the credentials unchanged, so stored credentials are never resent.
func directorySourceIntervalOnly(plan, state, config map[string]attr.Value, update bool) (string, map[string]any, error) {
	credentials := isSet(plan["credentials"]) || isSet(config["credentials_wo"])
	interval, ok := plan["sync_interval_minutes"].(types.Int64)
	hasInterval := ok && isSet(interval)
	patch := func() map[string]any { return map[string]any{"sync_interval_minutes": interval.ValueInt64()} }
	if !credentials {
		if !hasInterval {
			return "", nil, fmt.Errorf("set credentials, credentials_wo, or sync_interval_minutes alone to manage only the interval of a connected source")
		}
		return http.MethodPatch, patch(), nil
	}
	if !update || !hasInterval {
		return "", nil, nil
	}
	unchanged := plan["credentials"].Equal(state["credentials"]) && plan["credentials_wo_version"].Equal(state["credentials_wo_version"])
	if unchanged {
		return http.MethodPatch, patch(), nil
	}
	return "", nil, nil
}

var directorySourceSSHKeySpec = tableSpec{
	typeName: "directory_source_ssh_key",
	desc: "An Ed25519 key pair generated by OhAuthCat for an `sftp_csv` directory. Creating it generates the pair; the private key " +
		"is sealed and never returned. Install `public_key` for the SFTP user, then save the source without `private_key`. " +
		"Replace the resource (`terraform apply -replace=...`) to rotate the key; a source saved earlier keeps its key until its " +
		"credentials are saved again. Destroying it only removes it from state. Import with the directory ID.",
	idDesc:       "The directory ID.",
	item:         client.PathDirectorySourceSSHKey,
	parentAttr:   "directory_id",
	singleton:    true,
	createMethod: http.MethodPost,
	deleteMode:   "forget",
	fields: []tableField{
		{name: "directory_id", kind: kString, mode: mRequired, replace: true, pathParam: true, desc: "Directory ID (`dir_…`) of an `sftp_csv` directory."},
		{name: "public_key", kind: kString, mode: mComputed, stable: true, desc: "The OpenSSH authorized_keys line to install for the SFTP user."},
		{name: "fingerprint", kind: kString, mode: mComputed, stable: true, desc: "SHA256 fingerprint, as `ssh-keygen -l` prints it."},
		createdAt(),
	},
}

var environmentSettingsSpec = tableSpec{
	typeName: "environment_settings",
	desc: "Portal, embedding and notification settings of the API key's environment (one per environment). Destroying it only " +
		"removes it from state. Import with the ID `environment`.",
	idDesc:       "Always `environment`.",
	item:         client.PathEnvironment,
	singleton:    true,
	fixedID:      "environment",
	updateMethod: http.MethodPatch,
	deleteMode:   "forget",
	fields: []tableField{
		{name: "consent_screen_default", kind: kString, mode: mOptComputed, enum: []string{"on", "off"}, desc: "Default consent screen for organizations."},
		{name: "sign_in_failed_events", kind: kBool, mode: mOptComputed, desc: "Send `sign_in.failed` events."},
		{name: "compat_workos_enabled", kind: kBool, mode: mOptComputed, desc: "Serve the WorkOS-compatible routes."},
		{name: "portal_success_urls", kind: kStrMap, mode: mOptComputed, desc: "Where the setup portal sends the IT admin after each intent."},
		{name: "disabled_notices", kind: kStrSet, mode: mOptComputed, enum: noticeKinds, desc: "Notice emails that are turned off."},
		{name: "portal_logo_url", kind: kString, mode: mOptional, desc: "Logo shown in the setup portal."},
		{name: "support_email", kind: kString, mode: mOptional, desc: "Support address shown to IT admins."},
		{name: "portal_embed_origins", kind: kStrSet, mode: mOptComputed, desc: "The https origins (scheme and host, optional port; no path) allowed to show the setup portal in an iframe, at most 20. An empty set turns embedding off."},
	},
}

var permissionSpec = tableSpec{
	typeName: "authorization_permission",
	desc:     "An RBAC permission that roles can grant.",
	idDesc:   "Permission ID.", collection: client.PathPermissions, item: client.PathPermission, updateMethod: http.MethodPatch,
	fields: []tableField{
		{name: "slug", kind: kString, mode: mRequired, replace: true, desc: "Permission slug, e.g. `invoices:read`."},
		{name: "name", kind: kString, mode: mOptional, desc: "Display name."},
		{name: "description", kind: kString, mode: mOptional, desc: "Description."},
		createdAt(), updatedAt(),
	},
}

var roleSpec = tableSpec{
	typeName: "authorization_role",
	desc:     "An RBAC role, environment-wide or for one organization, with the permissions it grants.",
	idDesc:   "Role ID.", collection: client.PathRoles, item: client.PathRole, updateMethod: http.MethodPatch,
	fields: []tableField{
		{name: "slug", kind: kString, mode: mRequired, replace: true, desc: "Role slug, e.g. `admin`."},
		orgScope("Organization the role belongs to; unset for an environment-wide role."),
		{name: "name", kind: kString, mode: mOptional, desc: "Display name."},
		{name: "description", kind: kString, mode: mOptional, desc: "Description."},
		{name: "priority", kind: kInt, mode: mOptComputed, desc: "Priority, 0–10000; higher wins."},
		{name: "permissions", kind: kStrSet, mode: mOptional, desc: "Permission slugs the role grants (at most 500)."},
		createdAt(), updatedAt(),
	},
}

var m2mClientSpec = tableSpec{
	typeName: "m2m_client",
	desc: "A machine-to-machine client that gets access tokens with the client credentials grant. The secret is " +
		"returned only on create. Destroying it revokes the client.",
	idDesc: "M2M client ID.", collection: client.PathM2MClients, item: client.PathM2MClient, updateMethod: http.MethodPatch,
	createWrap: "client", secrets: map[string]string{"client_secret": "client_secret"},
	fields: []tableField{
		{name: "name", kind: kString, mode: mRequired, desc: "Display name."},
		orgScope("Organization the client acts for; unset for an environment client."),
		{name: "auth_method", kind: kString, mode: mOptComputed, replace: true, enum: []string{"client_secret", "private_key_jwt"}, desc: "How the client authenticates."},
		{name: "jwks", kind: kJSON, mode: mOptional, desc: "Public keys for `private_key_jwt`."},
		{name: "scopes", kind: kStrSet, mode: mOptional, desc: "Scopes the client may request."},
		{name: "audiences", kind: kStrSet, mode: mRequired, desc: "Audiences the client may request (at most 20)."},
		{name: "access_token_seconds", kind: kInt, mode: mOptComputed, desc: "Access token lifetime, 60–3600 seconds."},
		{name: "secret_hint", kind: kString, mode: mComputed, desc: "Last characters of the current secret."},
		createdAt(),
	},
}

var oauthScopeSpec = tableSpec{
	typeName: "oauth_scope",
	desc:     "An OAuth scope your authorization server offers. Import with the scope name.",
	idDesc:   "The scope name.", collection: client.PathOAuthScopes, item: client.PathOAuthScope,
	idKey: "name", idFromAttr: "name", createMethod: http.MethodPut, updateMethod: http.MethodPut, fullUpdate: true,
	readFromList: true,
	fields: []tableField{
		{name: "name", kind: kString, mode: mRequired, replace: true, pathParam: true, desc: "Scope name."},
		{name: "description", kind: kString, mode: mRequired, desc: "What the scope allows, shown on the consent screen."},
		createdAt(),
	},
}

var oauthResourceSpec = tableSpec{
	typeName: "oauth_resource",
	desc:     "An API or MCP server protected by OhAuthCat-issued access tokens.",
	idDesc:   "Resource ID.", collection: client.PathOAuthResources, item: client.PathOAuthResource,
	updateMethod: http.MethodPut, fullUpdate: true,
	fields: []tableField{
		{name: "identifier", kind: kString, mode: mRequired, replace: true, desc: "Resource identifier (the token audience)."},
		{name: "name", kind: kString, mode: mRequired, desc: "Display name."},
		{name: "kind", kind: kString, mode: mRequired, replace: true, enum: []string{"api", "mcp"}, desc: "Resource kind."},
		{name: "scopes", kind: kStrSet, mode: mOptComputed, desc: "Scopes the resource accepts."},
		{name: "dynamic_registration", kind: kBool, mode: mOptComputed, desc: "Allow dynamic client registration."},
		{name: "access_token_ttl_seconds", kind: kInt, mode: mOptComputed, desc: "Access token lifetime, 60–3600 seconds."},
		{name: "issuer", kind: kString, mode: mComputed, stable: true, desc: "Issuer of the resource's tokens."},
		createdAt(),
	},
}

var oauthClientSpec = tableSpec{
	typeName: "oauth_client",
	desc: "An OAuth application (first or third party) that signs users in through OhAuthCat. A confidential " +
		"client's secret is returned only on create.",
	idDesc: "OAuth client ID.", collection: client.PathOAuthClients, item: client.PathOAuthClient,
	updateMethod: http.MethodPut, fullUpdate: true,
	createWrap: "client", secrets: map[string]string{"client_secret": "client_secret"},
	fields: []tableField{
		{name: "name", kind: kString, mode: mRequired, desc: "Display name."},
		{name: "type", kind: kString, mode: mRequired, enum: []string{"confidential", "public"}, desc: "Client type."},
		{name: "redirect_uris", kind: kStrSet, mode: mOptional, desc: "Allowed redirect URIs (at most 20)."},
		{name: "post_logout_redirect_uris", kind: kStrSet, mode: mOptional, sendDefault: []any{},
			desc: "Where RP-initiated logout (`end_session_endpoint`) may send the browser afterwards, matched exactly (at most 20; the redirect URI rules apply). Removing it clears the list."},
		{name: "grant_types", kind: kStrSet, mode: mRequired, enum: oauthGrants, desc: "Allowed grant types."},
		{name: "scopes", kind: kStrSet, mode: mOptional, desc: "Scopes the client may request."},
		{name: "consent_text", kind: kString, mode: mOptional, desc: "Text shown on the consent screen."},
		{name: "logo_uri", kind: kString, mode: mOptional, desc: "Logo shown on the consent screen."},
		{name: "third_party", kind: kBool, mode: mOptComputed, desc: "A third-party app (always shows consent)."},
		{name: "id_token_signed_response_alg", kind: kString, mode: mOptComputed, enum: idTokenAlgs, desc: "Algorithm of the ID tokens; `ES256` by default."},
		{name: "registration", kind: kString, mode: mComputed, stable: true, desc: "`managed` or `dynamic`."},
		createdAt(),
	},
}

var signInHookSpec = tableSpec{
	typeName: "sign_in_hook",
	desc: "A webhook OhAuthCat calls during sign-in or after a directory event, which can change or refuse it. " +
		"The signing secret is returned only on create.",
	idDesc: "Hook ID.", collection: client.PathSignInHooks, item: client.PathSignInHook, updateMethod: http.MethodPatch,
	secrets: map[string]string{"secret": "secret"},
	fields: []tableField{
		{name: "point", kind: kString, mode: mRequired, replace: true, enum: []string{"pre_profile_issue", "post_directory_event", "post_sign_in"}, desc: "Where the hook runs."},
		{name: "name", kind: kString, mode: mOptional, desc: "A name for the hook, at most 64 characters."},
		{name: "position", kind: kInt, mode: mOptComputed, desc: "Place among the hooks of the same point, from 1; last when unset."},
		{name: "url", kind: kString, mode: mRequired, desc: "HTTPS endpoint."},
		{name: "fail_mode", kind: kString, mode: mOptComputed, enum: []string{"closed", "open"}, desc: "What happens when the hook fails."},
		{name: "timeout_ms", kind: kInt, mode: mOptComputed, desc: "Timeout, 100–5000 ms."},
		{name: "enabled", kind: kBool, mode: mOptComputed, desc: "Whether the hook runs."},
		createdAt(),
	},
}

var signInRiskPolicySpec = tableSpec{
	typeName: "sign_in_risk_policy",
	desc: "The environment's sign-in risk rule: what to do when a sign-in's risk score reaches `min_score`. " +
		"Destroying it removes the rule. Import with the ID `sign_in_risk_policy`.",
	idDesc: "Always `sign_in_risk_policy`.", item: client.PathSignInRiskPolicy, singleton: true, fixedID: "sign_in_risk_policy",
	updateMethod: http.MethodPut, fullUpdate: true,
	fields: []tableField{
		{name: "min_score", kind: kInt, mode: mRequired, desc: "Risk score, 1–100, at which the action applies."},
		{name: "action", kind: kString, mode: mRequired, enum: []string{"allow", "step_up", "deny"}, desc: "Action."},
		{name: "reasons", kind: kStrSet, mode: mOptional, enum: riskReasons, desc: "Only these risk reasons trigger the action; unset means any."},
		updatedAt(),
	},
}

var userManagementSettingsSpec = tableSpec{
	typeName: "user_management_settings",
	desc: "How the environment's end users sign in on the hosted pages (one per environment): methods, password " +
		"rules, MFA, account linking, sessions, sign-up name, native passkey apps and Android app links. Destroying it only removes it " +
		"from state. Import with the ID `user_management_settings`.",
	idDesc: "Always `user_management_settings`.", item: client.PathUserMgmtSettings, singleton: true, fixedID: "user_management_settings",
	updateMethod: http.MethodPut, fullUpdate: true, deleteMode: "forget", check: checkAndroidApps,
	fields: []tableField{
		{name: "methods", kind: kStrSet, mode: mRequired, enum: []string{"password", "magic_code", "passkey", "social", "sso"}, desc: "Sign-in methods offered (at least one)."},
		{name: "password_min_length", kind: kInt, mode: mRequired, desc: "Minimum password length, 8–64."},
		{name: "password_history", kind: kInt, mode: mRequired, desc: "Previous passwords that cannot be reused, 0–24."},
		{name: "password_require_character_types", kind: kBool, mode: mOptComputed, desc: "Passwords need an uppercase letter, a lowercase letter, a number and a symbol; on by default."},
		{name: "password_check_breached", kind: kBool, mode: mRequired, desc: "Refuse passwords found in known breaches."},
		{name: "bind_browser", kind: kBool, mode: mRequired, desc: "Email codes and reset links work only in the browser that asked for them."},
		{name: "mfa_policy", kind: kString, mode: mRequired, enum: []string{"off", "optional", "required"}, desc: "Multi-factor policy."},
		{name: "linking_rule", kind: kString, mode: mRequired, enum: []string{"verified_email", "never"}, desc: "Whether a social sign-in may join an existing user (only on a provider-verified email)."},
		{name: "session_absolute_seconds", kind: kInt, mode: mRequired, desc: "Absolute session lifetime in seconds, 300–7776000."},
		{name: "session_idle_seconds", kind: kInt, mode: mRequired, desc: "Idle session timeout in seconds, 300–7776000."},
		{name: "id_token_signed_response_alg", kind: kString, mode: mOptComputed, enum: idTokenAlgs, desc: "Algorithm of the ID tokens; `ES256` by default."},
		{name: "app_name", kind: kString, mode: mOptional, desc: "Application name shown on the hosted pages (at most 100 characters)."},
		{name: "require_name", kind: kBool, mode: mOptComputed, desc: "Sign-up asks for a first and last name; defaults to false."},
		{name: "native_app_origins", kind: kStrSet, mode: mOptional, sendDefault: []any{}, desc: "Native apps whose passkey ceremonies are accepted, as `android:apk-key-hash:<base64url SHA-256>` or `ios:<team id>.<bundle id>` (at most 20). Removing it clears the list."},
		{name: "android_apps", kind: kObjSet, mode: mOptional, sendDefault: []any{}, objAttrs: []string{"package_name", "apk_key_hash"}, objCheck: androidAppProblem,
			desc: "Android apps listed in the sign-in host's `/.well-known/assetlinks.json` (passkeys and saved sign-in credentials shared with the app), at most 20. " +
				"`package_name` is the application ID; `apk_key_hash` is the base64url (no padding) SHA-256 of the signing certificate and must also be in `native_app_origins` as `android:apk-key-hash:<hash>`. Removing it clears the list."},
	},
}

var orgUserManagementSettingsSpec = tableSpec{
	typeName: "organization_user_management_settings",
	desc: "An organization's end-user sign-in overrides: required MFA, required SSO and the allowed methods. " +
		"With `sso_required`, end users whose email is on one of the organization's verified domains must sign in with SSO; other " +
		"first factors (hosted and headless) answer `end_user_sso_required`. Destroying it removes the overrides. Import with the organization ID.",
	idDesc:       "The organization ID.",
	item:         client.PathOrgUserMgmtSettings,
	parentAttr:   "organization_id",
	singleton:    true,
	updateMethod: http.MethodPut,
	fullUpdate:   true,
	fields: []tableField{
		{name: "organization_id", kind: kString, mode: mRequired, replace: true, pathParam: true, desc: "Organization ID (`org_…`)."},
		{name: "mfa_required", kind: kBool, mode: mOptComputed, sendDefault: false, desc: "Require MFA for the organization's end users; defaults to false."},
		{name: "sso_required", kind: kBool, mode: mOptComputed, sendDefault: false,
			desc: "Require SSO for end users on the organization's verified domains (refused first factors answer `end_user_sso_required`); defaults to false."},
		{name: "methods", kind: kStrSet, mode: mOptional, enum: []string{"password", "magic_code", "passkey", "social", "sso"},
			desc: "Sign-in methods allowed for the organization's end users; unset uses the environment's methods."},
	},
}

var botProtectionSpec = tableSpec{
	typeName: "bot_protection",
	desc: "Bot protection for hosted sign-in (one per environment): CAPTCHA, device tracking and rules. Destroying it " +
		"only removes it from state. Import with the ID `bot_protection`.",
	idDesc: "Always `bot_protection`.", item: client.PathBotProtection, singleton: true, fixedID: "bot_protection",
	updateMethod: http.MethodPut, fullUpdate: true, deleteMode: "forget",
	updateExtra: func(plan, state map[string]attr.Value) map[string]any {
		if !isSet(plan["turnstile_secret"]) && isSet(state["turnstile_secret"]) {
			return map[string]any{"clear_turnstile_secret": true}
		}
		return nil
	},
	fields: []tableField{
		{name: "captcha_mode", kind: kString, mode: mRequired, enum: []string{"off", "adaptive", "always"}, desc: "When to show a CAPTCHA."},
		{name: "captcha_provider", kind: kString, mode: mRequired, enum: []string{"managed", "own"}, desc: "Use the managed Turnstile keys or your own."},
		{name: "turnstile_site_key", kind: kString, mode: mOptional, desc: "Your Turnstile site key (`own`)."},
		{name: "turnstile_secret", kind: kString, mode: mOptional, sensitive: true, writeOnly: true, desc: "Your Turnstile secret (`own`); removing it clears it."},
		{name: "device_tracking", kind: kBool, mode: mRequired, desc: "Remember devices."},
		{name: "new_device_email", kind: kBool, mode: mRequired, desc: "Email users on a sign-in from a new device."},
		{name: "rules", kind: kJSON, mode: mOptional, sendDefault: []any{}, desc: "Bot rules (at most 50)."},
		{name: "turnstile_secret_set", kind: kBool, mode: mComputed, desc: "Whether a Turnstile secret is stored."},
	},
}

var featureFlagSpec = tableSpec{
	typeName: "feature_flag",
	desc:     "A feature flag with targeting rules.",
	idDesc:   "Feature flag ID.", collection: client.PathFeatureFlags, item: client.PathFeatureFlag, updateMethod: http.MethodPatch,
	updateExtra: func(_, state map[string]attr.Value) map[string]any {
		if v, ok := state["revision"].(types.Int64); ok && isSet(v) {
			return map[string]any{"revision": v.ValueInt64()}
		}
		return nil
	},
	fields: []tableField{
		{name: "key", kind: kString, mode: mRequired, replace: true, desc: "Flag key used by the SDKs."},
		{name: "name", kind: kString, mode: mRequired, desc: "Display name."},
		{name: "description", kind: kString, mode: mOptional, noClear: true, desc: "Description."},
		{name: "kind", kind: kString, mode: mRequired, replace: true, enum: []string{"boolean", "multivariate"}, desc: "Flag kind."},
		{name: "enabled", kind: kBool, mode: mOptComputed, desc: "Whether targeting is on."},
		{name: "variants", kind: kJSON, mode: mOptComputed, desc: "Variants (at most 20)."},
		{name: "off_variant", kind: kString, mode: mOptComputed, desc: "Variant served when the flag is off."},
		{name: "rules", kind: kJSON, mode: mOptComputed, desc: "Targeting rules (at most 50)."},
		{name: "fallthrough", kind: kJSON, mode: mOptComputed, desc: "What to serve when no rule matches."},
		{name: "revision", kind: kInt, mode: mComputed, desc: "Revision, sent with every update to refuse lost updates."},
		createdAt(),
	},
}

var auditLogSchemaSpec = tableSpec{
	typeName: "audit_log_schema",
	desc: "The schema of one audit log action. Every change creates a new version; schemas cannot be deleted, so " +
		"destroying it only removes it from state. Import with the action name.",
	idDesc: "The action name.", collection: client.PathAuditLogSchemas, item: client.PathAuditLogSchema,
	idKey: "action", idFromAttr: "action", updateMethod: http.MethodPost, fullUpdate: true, deleteMode: "forget",
	check: checkAuditActor,
	fields: []tableField{
		{name: "action", kind: kString, mode: mRequired, replace: true, desc: "Action name, e.g. `user.signed_in`."},
		{name: "actor", kind: kJSON, mode: mOptional, desc: "Actor schema: an object whose only key is `metadata`, a JSON Schema for the actor's metadata."},
		{name: "targets", kind: kJSON, mode: mRequired, desc: "Target schemas (at most 50)."},
		{name: "metadata", kind: kJSON, mode: mOptional, desc: "JSON Schema for event metadata."},
		{name: "version", kind: kInt, mode: mComputed, desc: "Current schema version."},
		versionCreatedAt(),
	},
}

var trustedIssuerSpec = tableSpec{
	typeName: "trusted_token_issuer",
	desc: "An external token issuer whose JWTs OhAuthCat accepts (token exchange). There is no update route, so " +
		"every change replaces it.",
	idDesc: "Trusted issuer ID.", collection: client.PathTrustedIssuers, item: client.PathTrustedIssuer, readFromList: true,
	fields: []tableField{
		{name: "issuer", kind: kString, mode: mRequired, replace: true, desc: "Issuer (`iss`)."},
		{name: "jwks_url", kind: kString, mode: mRequired, replace: true, desc: "JWKS URL."},
		{name: "audiences", kind: kStrSet, mode: mRequired, replace: true, desc: "Accepted audiences (at most 10)."},
		{name: "algorithms", kind: kStrSet, mode: mRequired, replace: true, enum: jwtAlgorithms, desc: "Accepted algorithms."},
		{name: "skew_seconds", kind: kInt, mode: mOptComputed, replace: true, desc: "Clock skew allowed, 0–300 seconds."},
		{name: "claim_mapping", kind: kJSON, mode: mOptComputed, replace: true, desc: "Claim mapping."},
		{name: "organization_id", kind: kString, mode: mOptional, replace: true, desc: "Limit the issuer to one organization."},
		{name: "jit_by_domain", kind: kBool, mode: mOptComputed, replace: true, desc: "Create users just in time by email domain."},
		createdAt(),
	},
}

var encryptionKeySpec = tableSpec{
	typeName: "encryption_key",
	desc: "A customer-managed AWS KMS key (BYOK, Enterprise) for the environment or one organization. Creating it " +
		"registers a new active key version and re-seals the scope's secrets in the background. Key versions cannot " +
		"be deleted: destroying it only removes it from state (deprecate older versions from the dashboard).",
	idDesc: "Encryption key ID.", collection: client.PathEncryptionKeys, item: client.PathEncryptionKey, deleteMode: "forget",
	fields: []tableField{
		{name: "key_arn", kind: kString, mode: mRequired, replace: true, desc: "Full AWS KMS key ARN; see `GET /v1/encryption_keys/setup` for the key policy."},
		orgScope("Organization the key is for; unset for the environment key."),
		{name: "scope", kind: kString, mode: mComputed, stable: true, desc: "`environment` or `organization`."},
		{name: "version", kind: kInt, mode: mComputed, stable: true, desc: "Key version in its scope."},
		{name: "state", kind: kString, mode: mComputed, desc: "`active`, `enabled`, `deprecated` or `revoked`."},
		{name: "last_error", kind: kString, mode: mComputed, desc: "Last validation error."},
		createdAt(),
	},
}

var orgAPIKeySpec = tableSpec{
	typeName: "organization_api_key",
	desc: "A secret API key scoped to one organization. The secret is returned only on create and kept in state as " +
		"sensitive. There is no update route: any change, including rolling the key (`terraform apply -replace`), " +
		"creates a new key and revokes the old one. Destroying it revokes the key. Import with " +
		"`<organization_id>/<key_id>` (the secret is then empty).",
	idDesc: "API key ID.", collection: client.PathOrgAPIKeys, item: client.PathOrgAPIKey, parentAttr: "organization_id",
	createWrap: "api_key", secrets: map[string]string{"secret": "secret"},
	deleteMode: "post", deleteSuffix: "/revoke",
	gone: func(o client.Object) bool { s, _ := o["revoked_at"].(string); return s != "" },
	fields: []tableField{
		{name: "organization_id", kind: kString, mode: mRequired, replace: true, pathParam: true, desc: "Organization ID (`org_…`)."},
		{name: "name", kind: kString, mode: mRequired, replace: true, desc: "Display name."},
		{name: "scopes", kind: kStrSet, mode: mRequired, replace: true, desc: "Scopes the key grants."},
		{name: "ip_allow_list", kind: kStrSet, mode: mOptional, replace: true, desc: "IP addresses or CIDR ranges allowed to use the key."},
		{name: "expires_at", kind: kString, mode: mOptional, replace: true, desc: "Expiry time (RFC 3339)."},
		{name: "prefix", kind: kString, mode: mComputed, stable: true, desc: "Visible key prefix."},
		{name: "type", kind: kString, mode: mComputed, stable: true, desc: "Key type."},
		{name: "last_used_at", kind: kString, mode: mComputed, desc: "Last use (RFC 3339)."},
		createdAt(),
	},
}

var orgAllowedIntentsSpec = tableSpec{
	typeName: "organization_allowed_intents",
	desc: "The setup-portal intents one organization may use, managed on their own (do not also set " +
		"`allowed_intents` on `ohauthcat_organization`). One per organization; destroying it only removes it from " +
		"state. Import with the organization ID.",
	idDesc: "The organization ID.", item: client.PathOrgAllowedIntents, parentAttr: "organization_id", singleton: true,
	updateMethod: http.MethodPut, fullUpdate: true, deleteMode: "forget",
	fields: []tableField{
		{name: "organization_id", kind: kString, mode: mRequired, replace: true, pathParam: true, desc: "Organization ID (`org_…`)."},
		{name: "allowed_intents", kind: kStrSet, mode: mRequired, enum: intentValues, desc: "Allowed intents."},
	},
}

var ssfStreamSpec = tableSpec{
	typeName: "ssf_stream",
	desc:     "An OpenID Shared Signals (SSF) stream that sends CAEP and RISC events to your receiver, by push or poll.",
	idDesc:   "Stream ID.", collection: client.PathSSFStreams, item: client.PathSSFStream,
	updateMethod: http.MethodPatch,
	fields: []tableField{
		{name: "delivery_method", kind: kString, mode: mOptComputed, enum: []string{"push", "poll"}, desc: "Delivery method; defaults to `poll`."},
		{name: "endpoint_url", kind: kString, mode: mOptional, writeOnly: true, noClear: true, desc: "Push streams only: your https receiver."},
		{name: "authorization_header", kind: kString, mode: mOptional, sensitive: true, writeOnly: true, noClear: true,
			desc: "Push streams only: the `Authorization` header sent with each event; sealed at rest."},
		{name: "events_requested", kind: kStrSet, mode: mOptComputed, desc: "Event type URIs requested (at most 32)."},
		{name: "description", kind: kString, mode: mOptional, noClear: true, desc: "Description."},
		{name: "status", kind: kString, mode: mOptComputed, enum: []string{"enabled", "paused", "disabled"}, desc: "Stream status."},
		{name: "audience", kind: kString, mode: mComputed, stable: true, desc: "Audience of the stream's Security Event Tokens."},
		{name: "delivery_url", kind: kString, mode: mComputed, desc: "Push receiver, or the poll URL for poll streams."},
		{name: "has_authorization_header", kind: kBool, mode: mComputed, desc: "Whether an authorization header is stored."},
		{name: "events_delivered", kind: kStrSet, mode: mComputed, desc: "Event types actually delivered."},
		createdAt(),
	},
}

// tableResources lists the resources described by a field table.
func tableResources() []func() resource.Resource {
	specs := []tableSpec{
		organizationProfileSpec, orgUserManagementSettingsSpec, connectionShareSpec, directorySourceSpec, directorySourceSSHKeySpec, environmentSettingsSpec,
		permissionSpec, roleSpec, m2mClientSpec, oauthScopeSpec, oauthResourceSpec, oauthClientSpec,
		signInHookSpec, signInRiskPolicySpec, botProtectionSpec, userManagementSettingsSpec, featureFlagSpec, auditLogSchemaSpec,
		trustedIssuerSpec, encryptionKeySpec, orgAPIKeySpec, orgAllowedIntentsSpec, ssfStreamSpec,
	}
	out := make([]func() resource.Resource, 0, len(specs))
	for _, s := range specs {
		out = append(out, newTableResource(s))
	}
	return out
}

// checkAuditActor refuses actor keys other than metadata: the API drops them
// without an error, which would leave the stored actor different from the
// configuration.
func checkAuditActor(plan map[string]attr.Value) error {
	if err := checkAuditTargets(plan); err != nil {
		return err
	}
	if !isSet(plan["actor"]) {
		return nil
	}
	raw := strAttr(plan, "actor")
	var actor map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &actor); err != nil {
		return fmt.Errorf("actor must be a JSON object: %w", err)
	}
	for k := range actor {
		if k != "metadata" {
			return fmt.Errorf("actor supports only the metadata key, got %q; put the actor's JSON Schema under metadata", k)
		}
	}
	return nil
}

// checkAuditTargets refuses target keys other than type and metadata: the API
// drops them silently, which would leave the plan and the stored schema apart.
func checkAuditTargets(plan map[string]attr.Value) error {
	if !isSet(plan["targets"]) {
		return nil
	}
	var targets []map[string]json.RawMessage
	if err := json.Unmarshal([]byte(strAttr(plan, "targets")), &targets); err != nil {
		return fmt.Errorf("targets must be a JSON array of objects: %w", err)
	}
	for i, t := range targets {
		for k := range t {
			if k != "type" && k != "metadata" {
				return fmt.Errorf("targets[%d] supports only the type and metadata keys, got %q", i, k)
			}
		}
	}
	return nil
}
