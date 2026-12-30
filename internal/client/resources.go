// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"net/http"
	"net/url"
)

// Route paths used by the client. A test checks every one against the
// pinned spec.
const (
	PathOrganizations  = "/v1/organizations"
	PathOrganization   = "/v1/organizations/{org}"
	PathDomains        = "/v1/organizations/{org}/domains"
	PathDomain         = "/v1/organizations/{org}/domains/{domain}"
	PathConnections    = "/v1/connections"
	PathConnection     = "/v1/connections/{conn}"
	PathDirectories    = "/v1/directories"
	PathDirectory      = "/v1/directories/{dir}"
	PathWebhooks       = "/v1/webhook_endpoints"
	PathWebhook        = "/v1/webhook_endpoints/{endpoint}"
	PathPolicies       = "/v1/policies"
	PathPolicy         = "/v1/policies/{policy}"
	PathRoleRules      = "/v1/role_rules"
	PathRoleRule       = "/v1/role_rules/{role_rule}"
	PathPortalProfiles = "/v1/portal_profiles"
	PathPortalProfile  = "/v1/portal_profiles/{profile}"
	PathBranding       = "/v1/branding"
	// PathEnvironmentSigninHost is the active hosted sign-in host.
	PathEnvironmentSigninHost = "/v1/environment/signin_host"
	PathLogStreams            = "/v1/log_streams"
	PathLogStream             = "/v1/log_streams/{stream}"
	PathCustomDomains         = "/v1/custom_domains"
	PathCustomDomain          = "/v1/custom_domains/{custom_domain}"
	PathEnvironment           = "/v1/environment"

	PathOrganizationProfile   = "/v1/organizations/{org}/profile"
	PathOrgUserMgmtSettings   = "/v1/organizations/{org}/user_management_settings"
	PathConnectionShares      = "/v1/connections/{conn}/shares"
	PathConnectionShare       = "/v1/connections/{conn}/shares/{share}"
	PathDirectorySource       = "/v1/directories/{dir}/source"
	PathDirectorySourceSSHKey = "/v1/directories/{dir}/source/ssh_key"
	PathPermissions           = "/v1/authorization/permissions"
	PathPermission            = "/v1/authorization/permissions/{permission}"
	PathRoles                 = "/v1/authorization/roles"
	PathRole                  = "/v1/authorization/roles/{role}"
	PathM2MClients            = "/v1/m2m_clients"
	PathM2MClient             = "/v1/m2m_clients/{client}"
	PathOAuthScopes           = "/v1/oauth/scopes"
	PathOAuthScope            = "/v1/oauth/scopes/{scope}"
	PathOAuthResources        = "/v1/oauth/resources"
	PathOAuthResource         = "/v1/oauth/resources/{resource}"
	PathOAuthClients          = "/v1/oauth/clients"
	PathOAuthClient           = "/v1/oauth/clients/{client}"
	PathSignInHooks           = "/v1/sign_in_hooks"
	PathSignInHook            = "/v1/sign_in_hooks/{hook}"
	PathSignInRiskPolicy      = "/v1/sign_in_risk_policy"
	PathBotProtection         = "/v1/user_management/bot_protection"
	PathUserMgmtSettings      = "/v1/user_management/settings"
	PathFeatureFlags          = "/v1/feature_flags"
	PathFeatureFlag           = "/v1/feature_flags/{feature_flag}"
	PathAuditLogSchemas       = "/v1/audit_log_schemas"
	PathAuditLogSchema        = "/v1/audit_log_schemas/{action}"
	PathTrustedIssuers        = "/v1/trusted_issuers"
	PathTrustedIssuer         = "/v1/trusted_issuers/{issuer_id}"
	PathEncryptionKeys        = "/v1/encryption_keys"
	PathEncryptionKey         = "/v1/encryption_keys/{key}"
	PathOrgAPIKeys            = "/v1/organizations/{org}/api_keys"
	PathOrgAPIKey             = "/v1/organizations/{org}/api_keys/{key}"
	PathOrgAPIKeyRevoke       = "/v1/organizations/{org}/api_keys/{key}/revoke"
	PathOrgAllowedIntents     = "/v1/organizations/{org}/allowed_intents"
	PathSSFStreams            = "/v1/ssf_streams"
	PathSSFStream             = "/v1/ssf_streams/{stream}"
)

// ---- organizations ----

// Organization is the API's organization object.
type Organization struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	ExternalID     *string           `json:"external_id"`
	Status         string            `json:"status"`
	AllowedIntents []string          `json:"allowed_intents"`
	ConsentScreen  string            `json:"consent_screen"`
	Metadata       map[string]string `json:"metadata"`
	CreatedAt      string            `json:"created_at"`
}

// OrganizationCreate is the create body.
type OrganizationCreate struct {
	Name           string            `json:"name"`
	ExternalID     *string           `json:"external_id,omitempty"`
	AllowedIntents []string          `json:"allowed_intents,omitempty"`
	ConsentScreen  *string           `json:"consent_screen,omitempty"`
	Metadata       map[string]string `json:"metadata,omitempty"`
}

// OrganizationUpdate is the PATCH body.
type OrganizationUpdate struct {
	Name           *string            `json:"name,omitempty"`
	ExternalID     Nullable[string]   `json:"external_id,omitzero"`
	AllowedIntents *[]string          `json:"allowed_intents,omitempty"`
	ConsentScreen  *string            `json:"consent_screen,omitempty"`
	Metadata       *map[string]string `json:"metadata,omitempty"`
}

// CreateOrganization creates an organization.
func (c *Client) CreateOrganization(ctx context.Context, in OrganizationCreate) (*Organization, error) {
	var out Organization
	return &out, c.do(ctx, http.MethodPost, PathOrganizations, nil, in, &out)
}

// GetOrganization reads one organization.
func (c *Client) GetOrganization(ctx context.Context, id string) (*Organization, error) {
	var out Organization
	return &out, c.do(ctx, http.MethodGet, "/v1/organizations/"+seg(id), nil, nil, &out)
}

// FindOrganizationByExternalID returns the organization with that external ID.
func (c *Client) FindOrganizationByExternalID(ctx context.Context, externalID string) (*Organization, error) {
	return findInList(ctx, c, PathOrganizations, url.Values{"external_id": {externalID}}, func(o Organization) bool {
		return o.ExternalID != nil && *o.ExternalID == externalID
	})
}

// UpdateOrganization patches an organization.
func (c *Client) UpdateOrganization(ctx context.Context, id string, in OrganizationUpdate) (*Organization, error) {
	var out Organization
	return &out, c.do(ctx, http.MethodPatch, "/v1/organizations/"+seg(id), nil, in, &out)
}

// DeleteOrganization deletes an organization.
func (c *Client) DeleteOrganization(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/v1/organizations/"+seg(id), nil, nil, nil)
}

// ---- organization domains ----

// DomainVerificationRecord is the DNS record that proves ownership.
type DomainVerificationRecord struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Domain is an organization domain.
type Domain struct {
	ID                 string                    `json:"id"`
	OrganizationID     string                    `json:"organization_id"`
	Domain             string                    `json:"domain"`
	State              string                    `json:"state"`
	IncludeSubdomains  bool                      `json:"include_subdomains"`
	VerificationRecord *DomainVerificationRecord `json:"verification_record"`
	VerifiedAt         *string                   `json:"verified_at"`
	CreatedAt          string                    `json:"created_at"`
}

// DomainCreate is the create body.
type DomainCreate struct {
	Domain            string `json:"domain"`
	IncludeSubdomains *bool  `json:"include_subdomains,omitempty"`
}

func domainsPath(org string) string { return "/v1/organizations/" + seg(org) + "/domains" }

// CreateDomain adds a domain to an organization.
func (c *Client) CreateDomain(ctx context.Context, org string, in DomainCreate) (*Domain, error) {
	var out Domain
	return &out, c.do(ctx, http.MethodPost, domainsPath(org), nil, in, &out)
}

// GetDomain reads one domain. The API has no single-domain GET, so this
// walks the organization's domain list.
func (c *Client) GetDomain(ctx context.Context, org, id string) (*Domain, error) {
	return findInList(ctx, c, domainsPath(org), nil, func(d Domain) bool { return d.ID == id })
}

// UpdateDomain sets include_subdomains.
func (c *Client) UpdateDomain(ctx context.Context, org, id string, includeSubdomains bool) (*Domain, error) {
	var out Domain
	body := struct {
		IncludeSubdomains bool `json:"include_subdomains"`
	}{includeSubdomains}
	return &out, c.do(ctx, http.MethodPatch, domainsPath(org)+"/"+seg(id), nil, body, &out)
}

// DeleteDomain removes a domain.
func (c *Client) DeleteDomain(ctx context.Context, org, id string) error {
	return c.do(ctx, http.MethodDelete, domainsPath(org)+"/"+seg(id), nil, nil, nil)
}

// ---- connections ----

// SAMLManual is a SAML IdP configured by hand.
type SAMLManual struct {
	IDPEntityID    string `json:"idp_entity_id,omitempty"`
	SSOURL         string `json:"sso_url,omitempty"`
	CertificatePEM string `json:"certificate_pem,omitempty"`
}

// IDPInitiated is the IdP-initiated sign-in setting of a SAML connection.
type IDPInitiated struct {
	Enabled            bool   `json:"enabled"`
	ClientID           string `json:"client_id,omitempty"`
	DefaultRedirectURI string `json:"default_redirect_uri,omitempty"`
}

// Connection is an SSO connection. Write-only IdP values are never returned.
type Connection struct {
	ID                  string        `json:"id"`
	OrganizationID      string        `json:"organization_id"`
	Name                string        `json:"name"`
	Type                string        `json:"type"`
	State               string        `json:"state"`
	CatalogueIDP        string        `json:"catalogue_idp"`
	SPEntityID          string        `json:"sp_entity_id"`
	SPMetadataURL       string        `json:"sp_metadata_url"`
	ACSURLs             []string      `json:"acs_urls"`
	RoutingDomains      []string      `json:"routing_domains"`
	StandbyACSSelection string        `json:"standby_acs_selection"`
	IDPInitiated        *IDPInitiated `json:"idp_initiated"`
	IDPEntityID         *string       `json:"idp_entity_id"`
	OIDCIssuer          *string       `json:"oidc_issuer"`
	CreatedAt           string        `json:"created_at"`
}

// ConnectionCreate is the create body.
type ConnectionCreate struct {
	Organization     string        `json:"organization"`
	Name             string        `json:"name,omitempty"`
	Type             string        `json:"type"`
	SAMLMetadataURL  string        `json:"saml_metadata_url,omitempty"`
	SAMLMetadataXML  string        `json:"saml_metadata_xml,omitempty"`
	SAMLManual       *SAMLManual   `json:"saml_manual,omitempty"`
	OIDCDiscoveryURL string        `json:"oidc_discovery_url,omitempty"`
	OIDCClientID     string        `json:"oidc_client_id,omitempty"`
	OIDCClientSecret string        `json:"oidc_client_secret,omitempty"`
	RoutingDomains   []string      `json:"routing_domains,omitempty"`
	IDPInitiated     *IDPInitiated `json:"idp_initiated,omitempty"`
	CatalogueIDP     string        `json:"catalogue_idp,omitempty"`
}

// ConnectionUpdate is the PATCH body.
type ConnectionUpdate struct {
	Name                *string       `json:"name,omitempty"`
	SAMLMetadataURL     *string       `json:"saml_metadata_url,omitempty"`
	SAMLMetadataXML     *string       `json:"saml_metadata_xml,omitempty"`
	OIDCClientID        *string       `json:"oidc_client_id,omitempty"`
	OIDCClientSecret    *string       `json:"oidc_client_secret,omitempty"`
	SPEntityID          *string       `json:"sp_entity_id,omitempty"`
	StandbyACSSelection *string       `json:"standby_acs_selection,omitempty"`
	IDPInitiated        *IDPInitiated `json:"idp_initiated,omitempty"`
	RoutingDomains      *[]string     `json:"routing_domains,omitempty"`
}

// CreateConnection creates a connection.
func (c *Client) CreateConnection(ctx context.Context, in ConnectionCreate) (*Connection, error) {
	var out Connection
	return &out, c.do(ctx, http.MethodPost, PathConnections, nil, in, &out)
}

// GetConnection reads a connection.
func (c *Client) GetConnection(ctx context.Context, id string) (*Connection, error) {
	var out Connection
	return &out, c.do(ctx, http.MethodGet, "/v1/connections/"+seg(id), nil, nil, &out)
}

// UpdateConnection patches a connection.
func (c *Client) UpdateConnection(ctx context.Context, id string, in ConnectionUpdate) (*Connection, error) {
	var out Connection
	return &out, c.do(ctx, http.MethodPatch, "/v1/connections/"+seg(id), nil, in, &out)
}

// DeleteConnection deletes a connection; the API requires confirm=<id>.
func (c *Client) DeleteConnection(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/v1/connections/"+seg(id), url.Values{"confirm": {id}}, nil, nil)
}

// ---- directories ----

// Directory is a SCIM directory.
type Directory struct {
	ID             string `json:"id"`
	OrganizationID string `json:"organization_id"`
	Name           string `json:"name"`
	Provider       string `json:"provider"`
	State          string `json:"state"`
	// SCIMBaseURL is set for SCIM directories only; pulled and CSV
	// directories have none.
	SCIMBaseURL string `json:"scim_base_url,omitempty"`
	CreatedAt   string `json:"created_at"`
}

// DirectoryCreate is the create body.
type DirectoryCreate struct {
	Organization string `json:"organization"`
	Name         string `json:"name,omitempty"`
	Provider     string `json:"provider"`
}

// DirectoryCredentials is returned once on create. SCIMBaseURL and Token
// are present for SCIM directories only.
type DirectoryCredentials struct {
	Directory   Directory `json:"directory"`
	SCIMBaseURL string    `json:"scim_base_url,omitempty"`
	Token       string    `json:"token,omitempty"`
}

// CreateDirectory creates a directory and returns its one-time token.
func (c *Client) CreateDirectory(ctx context.Context, in DirectoryCreate) (*DirectoryCredentials, error) {
	var out DirectoryCredentials
	return &out, c.do(ctx, http.MethodPost, PathDirectories, nil, in, &out)
}

// GetDirectory reads a directory.
func (c *Client) GetDirectory(ctx context.Context, id string) (*Directory, error) {
	var out Directory
	return &out, c.do(ctx, http.MethodGet, "/v1/directories/"+seg(id), nil, nil, &out)
}

// UpdateDirectoryName renames a directory; "" clears the name.
func (c *Client) UpdateDirectoryName(ctx context.Context, id, name string) (*Directory, error) {
	var out Directory
	body := struct {
		Name string `json:"name"`
	}{name}
	return &out, c.do(ctx, http.MethodPatch, "/v1/directories/"+seg(id), nil, body, &out)
}

// DeleteDirectory deletes a directory.
func (c *Client) DeleteDirectory(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/v1/directories/"+seg(id), nil, nil, nil)
}

// ---- webhook endpoints ----

// WebhookEndpoint is a webhook destination.
type WebhookEndpoint struct {
	ID        string   `json:"id"`
	Format    string   `json:"format"`
	URL       string   `json:"url"`
	Events    []string `json:"events"`
	Version   string   `json:"version"`
	Enabled   bool     `json:"enabled"`
	CreatedAt string   `json:"created_at"`
}

// WebhookEndpointInput is the create and PATCH body.
type WebhookEndpointInput struct {
	Format  *string  `json:"format,omitempty"`
	URL     *string  `json:"url,omitempty"`
	Events  []string `json:"events,omitempty"`
	Version *string  `json:"version,omitempty"`
	Enabled *bool    `json:"enabled,omitempty"`
}

// WebhookSecret is returned once on create.
type WebhookSecret struct {
	Endpoint WebhookEndpoint `json:"endpoint"`
	Secret   string          `json:"secret"`
}

// CreateWebhookEndpoint creates an endpoint and returns its signing secret.
func (c *Client) CreateWebhookEndpoint(ctx context.Context, in WebhookEndpointInput) (*WebhookSecret, error) {
	var out WebhookSecret
	return &out, c.do(ctx, http.MethodPost, PathWebhooks, nil, in, &out)
}

// GetWebhookEndpoint reads an endpoint.
func (c *Client) GetWebhookEndpoint(ctx context.Context, id string) (*WebhookEndpoint, error) {
	var out WebhookEndpoint
	return &out, c.do(ctx, http.MethodGet, "/v1/webhook_endpoints/"+seg(id), nil, nil, &out)
}

// UpdateWebhookEndpoint patches an endpoint.
func (c *Client) UpdateWebhookEndpoint(ctx context.Context, id string, in WebhookEndpointInput) (*WebhookEndpoint, error) {
	var out WebhookEndpoint
	return &out, c.do(ctx, http.MethodPatch, "/v1/webhook_endpoints/"+seg(id), nil, in, &out)
}

// DeleteWebhookEndpoint deletes an endpoint.
func (c *Client) DeleteWebhookEndpoint(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/v1/webhook_endpoints/"+seg(id), nil, nil, nil)
}

// ---- sign-in policies ----

// PolicyExpression is a recursive sign-in expression.
type PolicyExpression struct {
	Kind      string             `json:"kind,omitempty"`
	Attribute string             `json:"attribute,omitempty"`
	Operator  string             `json:"operator,omitempty"`
	Values    []string           `json:"values,omitempty"`
	Children  []PolicyExpression `json:"children,omitempty"`
}

// PolicyRule is one allow or deny rule.
type PolicyRule struct {
	Action string           `json:"action"`
	Expr   PolicyExpression `json:"expr"`
}

// PolicyConfig is a policy's kind-specific configuration.
type PolicyConfig struct {
	Domains             []string     `json:"domains,omitempty"`
	MaxAgeSeconds       *int64       `json:"max_age_seconds,omitempty"`
	Allow               *bool        `json:"allow,omitempty"`
	VerifiedDomainEmail *bool        `json:"verified_domain_email,omitempty"`
	IDPGroups           []string     `json:"idp_groups,omitempty"`
	SCIMGroups          []string     `json:"scim_groups,omitempty"`
	Rules               []PolicyRule `json:"rules,omitempty"`
}

// Policy is a sign-in policy.
type Policy struct {
	ID           string       `json:"id"`
	Organization string       `json:"organization"`
	Kind         string       `json:"kind"`
	Config       PolicyConfig `json:"config"`
	Exclusions   []string     `json:"exclusions"`
	CreatedAt    string       `json:"created_at"`
}

// PolicyCreate is the create body.
type PolicyCreate struct {
	Organization string       `json:"organization,omitempty"`
	Kind         string       `json:"kind"`
	Config       PolicyConfig `json:"config"`
	Exclusions   []string     `json:"exclusions,omitempty"`
}

// PolicyUpdate is the PATCH body.
type PolicyUpdate struct {
	Config     *PolicyConfig `json:"config,omitempty"`
	Exclusions *[]string     `json:"exclusions,omitempty"`
}

// CreatePolicy creates a policy.
func (c *Client) CreatePolicy(ctx context.Context, in PolicyCreate) (*Policy, error) {
	var out Policy
	return &out, c.do(ctx, http.MethodPost, PathPolicies, nil, in, &out)
}

// GetPolicy reads a policy.
func (c *Client) GetPolicy(ctx context.Context, id string) (*Policy, error) {
	var out Policy
	return &out, c.do(ctx, http.MethodGet, "/v1/policies/"+seg(id), nil, nil, &out)
}

// UpdatePolicy patches a policy.
func (c *Client) UpdatePolicy(ctx context.Context, id string, in PolicyUpdate) (*Policy, error) {
	var out Policy
	return &out, c.do(ctx, http.MethodPatch, "/v1/policies/"+seg(id), nil, in, &out)
}

// DeletePolicy deletes a policy.
func (c *Client) DeletePolicy(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/v1/policies/"+seg(id), nil, nil, nil)
}

// ---- role assignment rules ----

// RoleRuleMatch selects the users a role rule applies to.
type RoleRuleMatch struct {
	IDPGroup   string `json:"idp_group,omitempty"`
	SCIMGroup  string `json:"scim_group,omitempty"`
	Domain     string `json:"domain,omitempty"`
	Connection string `json:"connection,omitempty"`
}

// RoleRule assigns a role to matching users.
type RoleRule struct {
	ID           string        `json:"id"`
	Organization string        `json:"organization"`
	Kind         string        `json:"kind"`
	Match        RoleRuleMatch `json:"match"`
	Role         string        `json:"role"`
	Priority     int64         `json:"priority"`
	Condition    *PolicyRule   `json:"condition"`
	CreatedAt    string        `json:"created_at"`
}

// RoleRuleCreate is the create body.
type RoleRuleCreate struct {
	Organization string        `json:"organization,omitempty"`
	Kind         string        `json:"kind"`
	Match        RoleRuleMatch `json:"match"`
	Role         string        `json:"role"`
	Priority     int64         `json:"priority"`
	Condition    *PolicyRule   `json:"condition,omitempty"`
}

// RoleRuleUpdate is the PATCH body.
type RoleRuleUpdate struct {
	Match          *RoleRuleMatch `json:"match,omitempty"`
	Role           *string        `json:"role,omitempty"`
	Priority       *int64         `json:"priority,omitempty"`
	ClearCondition *bool          `json:"clear_condition,omitempty"`
	Condition      *PolicyRule    `json:"condition,omitempty"`
}

// CreateRoleRule creates a role rule.
func (c *Client) CreateRoleRule(ctx context.Context, in RoleRuleCreate) (*RoleRule, error) {
	var out RoleRule
	return &out, c.do(ctx, http.MethodPost, PathRoleRules, nil, in, &out)
}

// GetRoleRule reads a role rule.
func (c *Client) GetRoleRule(ctx context.Context, id string) (*RoleRule, error) {
	var out RoleRule
	return &out, c.do(ctx, http.MethodGet, "/v1/role_rules/"+seg(id), nil, nil, &out)
}

// UpdateRoleRule patches a role rule.
func (c *Client) UpdateRoleRule(ctx context.Context, id string, in RoleRuleUpdate) (*RoleRule, error) {
	var out RoleRule
	return &out, c.do(ctx, http.MethodPatch, "/v1/role_rules/"+seg(id), nil, in, &out)
}

// DeleteRoleRule deletes a role rule.
func (c *Client) DeleteRoleRule(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/v1/role_rules/"+seg(id), nil, nil, nil)
}

// ---- portal profiles ----

// PortalProfileConfig is the create and replace body.
type PortalProfileConfig struct {
	Name               string   `json:"name"`
	AllowedIDPs        []string `json:"allowed_idps"`
	AllowedFeatures    []string `json:"allowed_features"`
	RequiredAttributes []string `json:"required_attributes"`
}

// PortalProfile is a setup-portal profile.
type PortalProfile struct {
	PortalProfileConfig
	ID        string `json:"id"`
	CreatedAt string `json:"created_at"`
}

// CreatePortalProfile creates a portal profile.
func (c *Client) CreatePortalProfile(ctx context.Context, in PortalProfileConfig) (*PortalProfile, error) {
	var out PortalProfile
	return &out, c.do(ctx, http.MethodPost, PathPortalProfiles, nil, in, &out)
}

// GetPortalProfile reads a portal profile.
func (c *Client) GetPortalProfile(ctx context.Context, id string) (*PortalProfile, error) {
	var out PortalProfile
	return &out, c.do(ctx, http.MethodGet, "/v1/portal_profiles/"+seg(id), nil, nil, &out)
}

// ReplacePortalProfile replaces a portal profile (PUT).
func (c *Client) ReplacePortalProfile(ctx context.Context, id string, in PortalProfileConfig) (*PortalProfile, error) {
	var out PortalProfile
	return &out, c.do(ctx, http.MethodPut, "/v1/portal_profiles/"+seg(id), nil, in, &out)
}

// DeletePortalProfile deletes a portal profile.
func (c *Client) DeletePortalProfile(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/v1/portal_profiles/"+seg(id), nil, nil, nil)
}

// ---- branding ----

// BrandingTheme holds theme colours.
type BrandingTheme struct {
	Primary    string `json:"primary,omitempty"`
	Background string `json:"background,omitempty"`
	Foreground string `json:"foreground,omitempty"`
	Accent     string `json:"accent,omitempty"`
}

// Branding is the environment's branding.
type Branding struct {
	AppName    *string        `json:"app_name"`
	FaviconURL *string        `json:"favicon_url"`
	FontURL    *string        `json:"font_url"`
	Surfaces   map[string]any `json:"surfaces"`
	Light      *BrandingTheme `json:"light"`
	Dark       *BrandingTheme `json:"dark"`
	LogoURL    *string        `json:"logo_url"`
	Font       *string        `json:"font"`
	Radius     *int64         `json:"radius"`
	PrivacyURL *string        `json:"privacy_url"`
	TermsURL   *string        `json:"terms_url"`
}

// BrandingUpdate is the PATCH body: absent keeps, null clears.
type BrandingUpdate struct {
	AppName    Nullable[string] `json:"app_name,omitzero"`
	FaviconURL Nullable[string] `json:"favicon_url,omitzero"`
	FontURL    Nullable[string] `json:"font_url,omitzero"`
	// Surfaces replaces the stored portal, consent and email sets when
	// non-nil; an empty map removes them.
	Surfaces   *map[string]any  `json:"surfaces,omitempty"`
	Light      *BrandingTheme   `json:"light,omitempty"`
	Dark       *BrandingTheme   `json:"dark,omitempty"`
	LogoURL    Nullable[string] `json:"logo_url,omitzero"`
	Font       Nullable[string] `json:"font,omitzero"`
	Radius     Nullable[int64]  `json:"radius,omitzero"`
	PrivacyURL Nullable[string] `json:"privacy_url,omitzero"`
	TermsURL   Nullable[string] `json:"terms_url,omitzero"`
}

// GetBranding reads the environment's branding.
func (c *Client) GetBranding(ctx context.Context) (*Branding, error) {
	var out Branding
	return &out, c.do(ctx, http.MethodGet, PathBranding, nil, nil, &out)
}

// UpdateBranding patches the environment's branding.
func (c *Client) UpdateBranding(ctx context.Context, in BrandingUpdate) (*Branding, error) {
	var out Branding
	return &out, c.do(ctx, http.MethodPatch, PathBranding, nil, in, &out)
}

// ---- active sign-in host ----

// EnvironmentSigninHost is the active hosted sign-in host and the passkey
// relying party ID new end-user passkeys bind to.
type EnvironmentSigninHost struct {
	Hostname          *string `json:"hostname"`
	DefaultHostname   string  `json:"default_hostname"`
	RPID              string  `json:"rp_id"`
	RPIDScope         string  `json:"rp_id_scope"`
	PasskeysNotUsable int64   `json:"passkeys_not_usable"`
}

// EnvironmentSigninHostUpdate changes the active sign-in host. Hostname nil
// selects the default host; Confirm must equal the new host.
type EnvironmentSigninHostUpdate struct {
	Hostname  *string `json:"hostname"`
	RPIDScope string  `json:"rp_id_scope,omitempty"`
	Confirm   string  `json:"confirm"`
}

// GetEnvironmentSigninHost reads the active sign-in host. With previewHost,
// passkeys_not_usable counts the passkeys that would stop working after
// switching to that host (and previewScope, when set).
func (c *Client) GetEnvironmentSigninHost(ctx context.Context, previewHost, previewScope string) (*EnvironmentSigninHost, error) {
	query := url.Values{}
	if previewHost != "" {
		query.Set("preview_hostname", previewHost)
	}
	if previewScope != "" {
		query.Set("preview_rp_id_scope", previewScope)
	}
	var out EnvironmentSigninHost
	return &out, c.do(ctx, http.MethodGet, PathEnvironmentSigninHost, query, nil, &out)
}

// SetEnvironmentSigninHost changes the active sign-in host.
func (c *Client) SetEnvironmentSigninHost(ctx context.Context, in EnvironmentSigninHostUpdate) (*EnvironmentSigninHost, error) {
	var out EnvironmentSigninHost
	return &out, c.do(ctx, http.MethodPut, PathEnvironmentSigninHost, nil, in, &out)
}

// ---- log streams ----

// LogStream is a sign-in log destination. Credentials are never returned.
type LogStream struct {
	ID             string `json:"id"`
	Type           string `json:"type"`
	Endpoint       string `json:"endpoint"`
	DeliveryFormat string `json:"delivery_format"`
	Region         string `json:"region"`
	Bucket         string `json:"bucket"`
	Prefix         string `json:"prefix"`
	Organization   string `json:"organization"`
	CreatedAt      string `json:"created_at"`
}

// LogStreamCreate is the create body.
type LogStreamCreate struct {
	Type            string `json:"type"`
	Endpoint        string `json:"endpoint,omitempty"`
	Token           string `json:"token,omitempty"`
	DeliveryFormat  string `json:"delivery_format,omitempty"`
	Region          string `json:"region,omitempty"`
	Bucket          string `json:"bucket,omitempty"`
	Prefix          string `json:"prefix,omitempty"`
	AccessKeyID     string `json:"access_key_id,omitempty"`
	SecretAccessKey string `json:"secret_access_key,omitempty"`
	SessionToken    string `json:"session_token,omitempty"`
}

// CreateLogStream creates a log stream.
func (c *Client) CreateLogStream(ctx context.Context, in LogStreamCreate) (*LogStream, error) {
	var out LogStream
	return &out, c.do(ctx, http.MethodPost, PathLogStreams, nil, in, &out)
}

// GetLogStream reads a log stream from the list (the API has no single GET).
func (c *Client) GetLogStream(ctx context.Context, id string) (*LogStream, error) {
	return findInList(ctx, c, PathLogStreams, nil, func(s LogStream) bool { return s.ID == id })
}

// DeleteLogStream deletes a log stream.
func (c *Client) DeleteLogStream(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/v1/log_streams/"+seg(id), nil, nil, nil)
}

// ---- custom domains ----

// DNSRecord is one DNS record.
type DNSRecord struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

// CustomDomain is a custom hostname for the portal, broker, SCIM or email.
type CustomDomain struct {
	ID         string      `json:"id"`
	Type       string      `json:"type"`
	Hostname   string      `json:"hostname"`
	State      string      `json:"state"`
	DNSRecords []DNSRecord `json:"dns_records"`
	CreatedAt  string      `json:"created_at"`
}

// CustomDomainCreate is the create body.
type CustomDomainCreate struct {
	Type        string      `json:"type"`
	Hostname    string      `json:"hostname"`
	SPFRecord   string      `json:"spf_record,omitempty"`
	DKIMRecords []DNSRecord `json:"dkim_records,omitempty"`
}

// CreateCustomDomain creates a custom domain.
func (c *Client) CreateCustomDomain(ctx context.Context, in CustomDomainCreate) (*CustomDomain, error) {
	var out CustomDomain
	return &out, c.do(ctx, http.MethodPost, PathCustomDomains, nil, in, &out)
}

// GetCustomDomain reads a custom domain.
func (c *Client) GetCustomDomain(ctx context.Context, id string) (*CustomDomain, error) {
	var out CustomDomain
	return &out, c.do(ctx, http.MethodGet, "/v1/custom_domains/"+seg(id), nil, nil, &out)
}

// DeleteCustomDomain deletes a custom domain.
func (c *Client) DeleteCustomDomain(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/v1/custom_domains/"+seg(id), nil, nil, nil)
}

// ---- environment ----

// Environment is the environment the API key belongs to.
type Environment struct {
	ID                   string `json:"id"`
	Project              string `json:"project"`
	Name                 string `json:"name"`
	Type                 string `json:"type"`
	ConsentScreenDefault string `json:"consent_screen_default"`
	VersionPin           string `json:"version_pin"`
	HomeRegion           string `json:"home_region"`
	SignInsDisabled      bool   `json:"sign_ins_disabled"`
}

// GetEnvironment reads the API key's environment.
func (c *Client) GetEnvironment(ctx context.Context) (*Environment, error) {
	var out Environment
	return &out, c.do(ctx, http.MethodGet, PathEnvironment, nil, nil, &out)
}
