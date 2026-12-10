package model

import (
	"encoding/json"
	"strings"
	"time"

	"gorm.io/gorm"
)

const (
	GatewayRouteAuthModeNone         = "none"
	GatewayRouteAuthModeBasic        = "basic"
	GatewayRouteAuthModeBearer       = "bearer"
	GatewayRouteAuthModePlatformSSO  = "platform_sso"
	GatewayRouteAuthModeExternalOIDC = "external_oidc"

	GatewayRouteAuthCredentialKindBasicUser   = "basic_user"
	GatewayRouteAuthCredentialKindBearerToken = "bearer_token"

	GatewayRouteSSOScopeProjectMembers = "project_members"
	GatewayRouteSSOScopeProjectAdmins  = "project_admins"
	GatewayRouteSSOScopePlatformUsers  = "platform_users"
)

type GatewayRouteExternalOIDCConfig struct {
	IssuerURL         string   `json:"issuerUrl,omitempty"`
	ClientID          string   `json:"clientId,omitempty"`
	ClientSecretRef   string   `json:"-"`
	ClientSecret      string   `json:"clientSecret,omitempty"`
	Scopes            []string `json:"scopes,omitempty"`
	GroupClaim        string   `json:"groupClaim,omitempty"`
	AllowedGroups     []string `json:"allowedGroups,omitempty"`
	ClearClientSecret bool     `json:"clearClientSecret,omitempty"`
	ClientSecretSet   bool     `json:"clientSecretSet,omitempty"`
}

type GatewayRouteAuthConfig struct {
	ExternalOIDC      *GatewayRouteExternalOIDCConfig `json:"externalOidc,omitempty"`
	SSOScope          string                          `json:"ssoScope,omitempty"`
	BypassPaths       []string                        `json:"bypassPaths,omitempty"`
	PassUserHeaders   bool                            `json:"passUserHeaders,omitempty"`
	AllowPlatformPAT  bool                            `json:"allowPlatformPAT,omitempty"`
	AllowBearerBypass bool                            `json:"allowBearerBypass,omitempty"`
	AllowAnonymous    bool                            `json:"allowAnonymous,omitempty"`
}

type persistedGatewayRouteExternalOIDCConfig struct {
	IssuerURL       string   `json:"issuerUrl,omitempty"`
	ClientID        string   `json:"clientId,omitempty"`
	ClientSecretRef string   `json:"clientSecretRef,omitempty"`
	Scopes          []string `json:"scopes,omitempty"`
	GroupClaim      string   `json:"groupClaim,omitempty"`
	AllowedGroups   []string `json:"allowedGroups,omitempty"`
}

type persistedGatewayRouteAuthConfig struct {
	ExternalOIDC      *persistedGatewayRouteExternalOIDCConfig `json:"externalOidc,omitempty"`
	SSOScope          string                                   `json:"ssoScope,omitempty"`
	BypassPaths       []string                                 `json:"bypassPaths,omitempty"`
	PassUserHeaders   bool                                     `json:"passUserHeaders,omitempty"`
	AllowPlatformPAT  bool                                     `json:"allowPlatformPAT,omitempty"`
	AllowBearerBypass bool                                     `json:"allowBearerBypass,omitempty"`
	AllowAnonymous    bool                                     `json:"allowAnonymous,omitempty"`
}

func DecodeGatewayRouteAuthConfig(raw string) GatewayRouteAuthConfig {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" {
		return GatewayRouteAuthConfig{}
	}
	var persisted persistedGatewayRouteAuthConfig
	if err := json.Unmarshal([]byte(trimmed), &persisted); err != nil {
		return GatewayRouteAuthConfig{}
	}
	cfg := GatewayRouteAuthConfig{
		SSOScope:          persisted.SSOScope,
		BypassPaths:       persisted.BypassPaths,
		PassUserHeaders:   persisted.PassUserHeaders,
		AllowPlatformPAT:  persisted.AllowPlatformPAT,
		AllowBearerBypass: persisted.AllowBearerBypass,
		AllowAnonymous:    persisted.AllowAnonymous,
	}
	if persisted.ExternalOIDC != nil {
		secretRef := strings.TrimSpace(persisted.ExternalOIDC.ClientSecretRef)
		cfg.ExternalOIDC = &GatewayRouteExternalOIDCConfig{
			IssuerURL:       strings.TrimSpace(persisted.ExternalOIDC.IssuerURL),
			ClientID:        strings.TrimSpace(persisted.ExternalOIDC.ClientID),
			ClientSecretRef: secretRef,
			ClientSecretSet: strings.HasPrefix(secretRef, "secret-id:"),
			Scopes:          persisted.ExternalOIDC.Scopes,
			GroupClaim:      strings.TrimSpace(persisted.ExternalOIDC.GroupClaim),
			AllowedGroups:   persisted.ExternalOIDC.AllowedGroups,
		}
	}
	return cfg
}

func EncodeGatewayRouteAuthConfig(cfg GatewayRouteAuthConfig) string {
	var externalOIDC *persistedGatewayRouteExternalOIDCConfig
	if cfg.ExternalOIDC != nil {
		issuerURL := strings.TrimSpace(cfg.ExternalOIDC.IssuerURL)
		clientID := strings.TrimSpace(cfg.ExternalOIDC.ClientID)
		secretRef := strings.TrimSpace(cfg.ExternalOIDC.ClientSecretRef)
		groupClaim := strings.TrimSpace(cfg.ExternalOIDC.GroupClaim)
		if issuerURL != "" || clientID != "" || secretRef != "" || len(cfg.ExternalOIDC.Scopes) > 0 || groupClaim != "" || len(cfg.ExternalOIDC.AllowedGroups) > 0 {
			externalOIDC = &persistedGatewayRouteExternalOIDCConfig{
				IssuerURL:       issuerURL,
				ClientID:        clientID,
				ClientSecretRef: secretRef,
				Scopes:          cfg.ExternalOIDC.Scopes,
				GroupClaim:      groupClaim,
				AllowedGroups:   cfg.ExternalOIDC.AllowedGroups,
			}
		}
	}
	if len(cfg.BypassPaths) == 0 &&
		strings.TrimSpace(cfg.SSOScope) == "" &&
		!cfg.PassUserHeaders &&
		!cfg.AllowPlatformPAT &&
		!cfg.AllowBearerBypass &&
		!cfg.AllowAnonymous &&
		externalOIDC == nil {
		return "{}"
	}
	persisted := persistedGatewayRouteAuthConfig{
		SSOScope:          strings.TrimSpace(cfg.SSOScope),
		BypassPaths:       cfg.BypassPaths,
		PassUserHeaders:   cfg.PassUserHeaders,
		AllowPlatformPAT:  cfg.AllowPlatformPAT,
		AllowBearerBypass: cfg.AllowBearerBypass,
		AllowAnonymous:    cfg.AllowAnonymous,
		ExternalOIDC:      externalOIDC,
	}
	data, err := json.Marshal(persisted)
	if err != nil {
		return "{}"
	}
	return string(data)
}

// SanitizeGatewayRouteAuthConfigForResponse 清除任何仅用于输入的敏感字段并同步只读状态位，防止密钥回显。
func SanitizeGatewayRouteAuthConfigForResponse(cfg GatewayRouteAuthConfig) GatewayRouteAuthConfig {
	if cfg.ExternalOIDC != nil {
		copyOIDC := *cfg.ExternalOIDC
		copyOIDC.ClientSecret = ""
		copyOIDC.ClearClientSecret = false
		copyOIDC.ClientSecretSet = strings.HasPrefix(strings.TrimSpace(copyOIDC.ClientSecretRef), "secret-id:")
		cfg.ExternalOIDC = &copyOIDC
	}
	return cfg
}

type GatewayRouteRateLimit struct {
	Period  string `json:"period,omitempty"`
	Average int64  `json:"average"`
	Burst   int64  `json:"burst,omitempty"`
}

func DecodeGatewayRouteRateLimit(raw string) *GatewayRouteRateLimit {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" {
		return nil
	}
	var cfg GatewayRouteRateLimit
	if err := json.Unmarshal([]byte(trimmed), &cfg); err != nil || cfg.Average <= 0 {
		return nil
	}
	cfg.Period = strings.TrimSpace(cfg.Period)
	if cfg.Period == "" {
		cfg.Period = "1s"
	}
	if cfg.Burst <= 0 {
		cfg.Burst = cfg.Average
	}
	return &cfg
}

func EncodeGatewayRouteRateLimit(cfg *GatewayRouteRateLimit) string {
	if cfg == nil || cfg.Average <= 0 {
		return ""
	}
	period := strings.TrimSpace(cfg.Period)
	if period == "" {
		period = "1s"
	}
	burst := cfg.Burst
	if burst <= 0 {
		burst = cfg.Average
	}
	data, err := json.Marshal(GatewayRouteRateLimit{
		Average: cfg.Average,
		Burst:   burst,
		Period:  period,
	})
	if err != nil {
		return ""
	}
	return string(data)
}

type GatewayRoute struct {
	CreatedAt              time.Time              `json:"createdAt"`
	UpdatedAt              time.Time              `json:"updatedAt"`
	CertificateNotAfter    *time.Time             `gorm:"-" json:"certificateNotAfter"`
	ObservedAt             *time.Time             `gorm:"-" json:"observedAt,omitempty"`
	DeleteStartedAt        *time.Time             `json:"deleteStartedAt"`
	DeleteFinishedAt       *time.Time             `json:"deleteFinishedAt"`
	RateLimit              *GatewayRouteRateLimit `gorm:"-" json:"rateLimit,omitempty"`
	DeletedAt              gorm.DeletedAt         `gorm:"index" json:"-"`
	ID                     string                 `gorm:"primaryKey" json:"id"`
	ProjectID              string                 `gorm:"index;not null" json:"projectId"`
	ApplicationID          string                 `gorm:"index;not null" json:"applicationId"`
	DeploymentTargetID     string                 `gorm:"index;not null;default:''" json:"deploymentTargetId"`
	Host                   string                 `gorm:"index;not null" json:"host"`
	DomainSuffix           string                 `gorm:"not null;default:''" json:"domainSuffix"`
	Path                   string                 `gorm:"not null;default:/" json:"path"`
	TLSMode                string                 `gorm:"not null;default:http-only" json:"tlsMode"`
	AuthMode               string                 `gorm:"not null;default:none" json:"authMode"`
	AuthConfigJSON         string                 `gorm:"column:auth_config_json;type:text;not null;default:'{}'" json:"-"`
	RateLimitJSON          string                 `gorm:"column:rate_limit_json;type:text;not null;default:''" json:"-"`
	ParentGatewayName      string                 `gorm:"not null;default:''" json:"parentGatewayName"`
	ParentGatewayNamespace string                 `gorm:"not null;default:''" json:"parentGatewayNamespace"`
	SectionName            string                 `gorm:"not null;default:''" json:"sectionName"`
	PathMatchType          string                 `gorm:"not null;default:PathPrefix" json:"pathMatchType"`
	RequestHeaders         string                 `gorm:"type:text;not null;default:''" json:"requestHeaders"`
	ResponseHeaders        string                 `gorm:"type:text;not null;default:''" json:"responseHeaders"`
	URLRewrite             string                 `gorm:"type:text;not null;default:''" json:"urlRewrite"`
	RequestRedirect        string                 `gorm:"type:text;not null;default:''" json:"requestRedirect"`
	HostnameAliases        string                 `gorm:"type:text;not null;default:''" json:"hostnameAliases"`
	CertificateStatus      string                 `gorm:"-" json:"certificateStatus"`
	CertificateMessage     string                 `gorm:"-" json:"certificateMessage"`
	CertificateIssuerKind  string                 `gorm:"-" json:"certificateIssuerKind"`
	CertificateIssuerName  string                 `gorm:"-" json:"certificateIssuerName"`
	CNAMEName              string                 `json:"cnameName"`
	CNAMETarget            string                 `json:"cnameTarget"`
	DNSStatus              string                 `gorm:"-" json:"dnsStatus"`
	Status                 string                 `gorm:"-" json:"status"`
	ObservationCode        string                 `gorm:"-" json:"observationCode,omitempty"`
	DeleteStatus           string                 `gorm:"index;not null;default:active" json:"deleteStatus"`
	DeleteMessage          string                 `gorm:"type:text;not null;default:''" json:"deleteMessage"`
	AccessURL              string                 `gorm:"-" json:"accessUrl"`
	RouteSummary           string                 `gorm:"-" json:"routeSummary"`
	CreatedBy              string                 `gorm:"index" json:"createdBy"`
	Conditions             []RouteCondition       `gorm:"-" json:"conditions"`
	AuthConfig             GatewayRouteAuthConfig `gorm:"-" json:"authConfig"`
	AuthCredentialCount    int64                  `gorm:"-" json:"authCredentialCount"`
	ServicePort            int                    `gorm:"not null;default:80" json:"servicePort"`
	BackendWeight          int                    `gorm:"not null;default:1" json:"backendWeight"`
	Enabled                bool                   `gorm:"not null;default:true" json:"enabled"`
	IsDefault              bool                   `gorm:"not null;default:false" json:"isDefault"`
}

type RouteCondition struct {
	Type               string `json:"type"`
	Status             string `json:"status"`
	Reason             string `json:"reason"`
	Message            string `json:"message"`
	ObservedGeneration int64  `json:"observedGeneration"`
}

type GatewayRouteAuthCredential struct {
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	ExpiresAt   *time.Time `json:"expiresAt"`
	LastUsedAt  *time.Time `json:"lastUsedAt"`
	RevokedAt   *time.Time `json:"revokedAt"`
	ID          string     `gorm:"primaryKey" json:"id"`
	RouteID     string     `gorm:"index;not null" json:"routeId"`
	ProjectID   string     `gorm:"index;not null" json:"projectId"`
	Kind        string     `gorm:"not null" json:"kind"`
	Name        string     `gorm:"not null" json:"name"`
	SecretHash  string     `gorm:"not null" json:"-"`
	TokenPrefix string     `gorm:"not null;default:''" json:"tokenPrefix"`
	PlainToken  string     `gorm:"-" json:"token,omitempty"`
	CreatedBy   string     `gorm:"not null;default:''" json:"createdBy"`
}

type GatewayAuthCode struct {
	ExpiresAt     time.Time  `gorm:"index;not null"`
	CreatedAt     time.Time  `gorm:"not null"`
	ConsumedAt    *time.Time `gorm:""`
	CodeHash      string     `gorm:"primaryKey"`
	RouteID       string     `gorm:"index;not null"`
	ProjectID     string     `gorm:"not null"`
	UserID        string     `gorm:"not null"`
	UserSessionID string     `gorm:"index;not null"`
	Host          string     `gorm:"not null"`
	RedirectURI   string     `gorm:"not null"`
	StateHash     string     `gorm:"not null;default:''"`
}

type GatewayAuthSession struct {
	ExpiresAt     time.Time  `gorm:"index;not null"`
	CreatedAt     time.Time  `gorm:"not null"`
	RevokedAt     *time.Time `gorm:""`
	ID            string     `gorm:"primaryKey"`
	TokenHash     string     `gorm:"uniqueIndex;not null"`
	RouteID       string     `gorm:"index;not null"`
	ProjectID     string     `gorm:"not null"`
	UserID        string     `gorm:"index;not null"`
	UserSessionID string     `gorm:"index;not null"`
	Host          string     `gorm:"not null"`
}
