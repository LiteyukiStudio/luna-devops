package identityapi

import (
	"time"

	"github.com/LiteyukiStudio/devops/internal/model"
)

type oauthApplicationInput struct {
	Name                    string   `json:"name" binding:"required"`
	Description             string   `json:"description"`
	HomepageURL             string   `json:"homepageUrl"`
	LogoURL                 string   `json:"logoUrl"`
	AllowedScopes           string   `json:"allowedScopes" binding:"required"`
	RedirectURIs            []string `json:"redirectUris" binding:"required"`
	AccessTokenLifetimeDays int      `json:"accessTokenLifetimeDays"`
}

type oauthTokenInput struct {
	GrantType    string `form:"grant_type" binding:"required"`
	ClientID     string `form:"client_id"`
	ClientSecret string `form:"client_secret"`
	Code         string `form:"code" binding:"required_if=GrantType authorization_code"`
	CodeVerifier string `form:"code_verifier" binding:"required_if=GrantType authorization_code"`
	RedirectURI  string `form:"redirect_uri" binding:"required_if=GrantType authorization_code"`
	RefreshToken string `form:"refresh_token" binding:"required_if=GrantType refresh_token"`
	Scope        string `form:"scope"`
}

type oauthTokenRevocationInput struct {
	Token         string `form:"token" binding:"required"`
	TokenTypeHint string `form:"token_type_hint" binding:"omitempty,oneof=access_token refresh_token"`
	ClientID      string `form:"client_id"`
	ClientSecret  string `form:"client_secret"`
}

type oauthApplicationResponse struct {
	CreatedAt               time.Time  `json:"createdAt"`
	UpdatedAt               time.Time  `json:"updatedAt"`
	OwnerUserID             *string    `json:"ownerUserId,omitempty"`
	RevokedAt               *time.Time `json:"revokedAt"`
	ID                      string     `json:"id"`
	Name                    string     `json:"name"`
	Description             string     `json:"description"`
	HomepageURL             string     `json:"homepageUrl"`
	LogoURL                 string     `json:"logoUrl"`
	ClientID                string     `json:"clientId"`
	RegistrationSource      string     `json:"registrationSource"`
	AllowedScopes           string     `json:"allowedScopes"`
	RedirectURIs            []string   `json:"redirectUris"`
	AccessTokenLifetimeDays int        `json:"accessTokenLifetimeDays"`
}

type oauthApplicationSecretResponse struct {
	ClientSecret string                   `json:"clientSecret"`
	Application  oauthApplicationResponse `json:"application"`
}

type oauthGrantScopeInput struct {
	Scope string `json:"scope" binding:"required"`
}

type oauthGrantResponse struct {
	CreatedAt   time.Time                `json:"createdAt"`
	UpdatedAt   time.Time                `json:"updatedAt"`
	ID          string                   `json:"id"`
	Scope       string                   `json:"scope"`
	Application oauthApplicationResponse `json:"application"`
}

type oauthAuthorizationRequest struct {
	Scope                   string                   `json:"scope"`
	Application             oauthApplicationResponse `json:"application"`
	AccessTokenLifetimeDays int                      `json:"accessTokenLifetimeDays"`
	PreviouslyAuthorized    bool                     `json:"previouslyAuthorized"`
}

type oauthAuthorizationDecisionInput struct {
	ClientID            string `json:"clientId" binding:"required"`
	RedirectURI         string `json:"redirectUri" binding:"required"`
	Scope               string `json:"scope" binding:"required"`
	State               string `json:"state"`
	CodeChallenge       string `json:"codeChallenge" binding:"required"`
	CodeChallengeMethod string `json:"codeChallengeMethod" binding:"required"`
	Approved            bool   `json:"approved"`
}

type oauthAuthorizationDecisionResponse struct {
	RedirectURL string `json:"redirectUrl"`
}

type oauthDynamicClientRegistrationInput struct {
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
	ClientName              string   `json:"client_name"`
	ClientURI               string   `json:"client_uri"`
	LogoURI                 string   `json:"logo_uri"`
	Scope                   string   `json:"scope"`
	SoftwareID              string   `json:"software_id"`
	SoftwareVersion         string   `json:"software_version"`
	RedirectURIs            []string `json:"redirect_uris" binding:"required"`
	GrantTypes              []string `json:"grant_types"`
	ResponseTypes           []string `json:"response_types"`
}

type oauthDynamicClientRegistrationResponse struct {
	ClientSecretExpiresAt   *int64   `json:"client_secret_expires_at,omitempty"`
	ClientID                string   `json:"client_id"`
	ClientSecret            string   `json:"client_secret,omitempty"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
	ClientName              string   `json:"client_name"`
	ClientURI               string   `json:"client_uri,omitempty"`
	LogoURI                 string   `json:"logo_uri,omitempty"`
	Scope                   string   `json:"scope"`
	SoftwareID              string   `json:"software_id,omitempty"`
	SoftwareVersion         string   `json:"software_version,omitempty"`
	RedirectURIs            []string `json:"redirect_uris"`
	GrantTypes              []string `json:"grant_types"`
	ResponseTypes           []string `json:"response_types"`
	ClientIDIssuedAt        int64    `json:"client_id_issued_at"`
}

type oauthAuthorizationServerMetadataResponse struct {
	Issuer                            string   `json:"issuer"`
	AuthorizationEndpoint             string   `json:"authorization_endpoint"`
	TokenEndpoint                     string   `json:"token_endpoint"`
	RevocationEndpoint                string   `json:"revocation_endpoint"`
	RegistrationEndpoint              string   `json:"registration_endpoint"`
	ScopesSupported                   []string `json:"scopes_supported,omitempty"`
	ResponseTypesSupported            []string `json:"response_types_supported"`
	GrantTypesSupported               []string `json:"grant_types_supported"`
	TokenEndpointAuthMethodsSupported []string `json:"token_endpoint_auth_methods_supported"`
	CodeChallengeMethodsSupported     []string `json:"code_challenge_methods_supported"`
}

type oauthProtectedResourceMetadataResponse struct {
	Resource               string   `json:"resource"`
	ResourceDocumentation  string   `json:"resource_documentation,omitempty"`
	AuthorizationServers   []string `json:"authorization_servers"`
	BearerMethodsSupported []string `json:"bearer_methods_supported"`
	ScopesSupported        []string `json:"scopes_supported,omitempty"`
}

type oauthTokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    *int64 `json:"expires_in,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
	Scope        string `json:"scope,omitempty"`
}

type oauthProtocolErrorResponse struct {
	Code        string `json:"error"`
	Description string `json:"error_description"`
	RequestID   string `json:"requestId"`
}

func oauthApplicationToResponse(application model.OAuthApplication) oauthApplicationResponse {
	redirectURIs := decodeStringList(application.RedirectURIs)
	if redirectURIs == nil {
		redirectURIs = []string{}
	}
	registrationSource := application.RegistrationSource
	if registrationSource == "" {
		registrationSource = model.OAuthRegistrationSourceManual
	}
	return oauthApplicationResponse{
		ID:                      application.ID,
		OwnerUserID:             application.OwnerUserID,
		Name:                    application.Name,
		Description:             application.Description,
		HomepageURL:             application.HomepageURL,
		LogoURL:                 application.LogoURL,
		ClientID:                application.ClientID,
		RegistrationSource:      registrationSource,
		RedirectURIs:            redirectURIs,
		AllowedScopes:           application.AllowedScopes,
		AccessTokenLifetimeDays: application.AccessTokenLifetimeDays,
		RevokedAt:               application.RevokedAt,
		CreatedAt:               application.CreatedAt,
		UpdatedAt:               application.UpdatedAt,
	}
}
