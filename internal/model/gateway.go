package model

import (
	"encoding/json"
	"strings"
	"time"

	"gorm.io/gorm"
)

const (
	GatewayRouteAuthModeNone        = "none"
	GatewayRouteAuthModeBasic       = "basic"
	GatewayRouteAuthModeBearer      = "bearer"
	GatewayRouteAuthModePlatformSSO = "platform_sso"

	GatewayRouteAuthCredentialKindBasicUser   = "basic_user"
	GatewayRouteAuthCredentialKindBearerToken = "bearer_token"

	GatewayRouteSSOScopeProjectMembers = "project_members"
	GatewayRouteSSOScopeProjectAdmins  = "project_admins"
	GatewayRouteSSOScopePlatformUsers  = "platform_users"
)

type GatewayRouteAuthConfig struct {
	SSOScope          string   `json:"ssoScope,omitempty"`
	BypassPaths       []string `json:"bypassPaths,omitempty"`
	PassUserHeaders   bool     `json:"passUserHeaders,omitempty"`
	AllowPlatformPAT  bool     `json:"allowPlatformPAT,omitempty"`
	AllowBearerBypass bool     `json:"allowBearerBypass,omitempty"`
}

func DecodeGatewayRouteAuthConfig(raw string) GatewayRouteAuthConfig {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" {
		return GatewayRouteAuthConfig{}
	}
	var cfg GatewayRouteAuthConfig
	if err := json.Unmarshal([]byte(trimmed), &cfg); err != nil {
		return GatewayRouteAuthConfig{}
	}
	return cfg
}

func EncodeGatewayRouteAuthConfig(cfg GatewayRouteAuthConfig) string {
	if len(cfg.BypassPaths) == 0 &&
		strings.TrimSpace(cfg.SSOScope) == "" &&
		!cfg.PassUserHeaders &&
		!cfg.AllowPlatformPAT &&
		!cfg.AllowBearerBypass {
		return "{}"
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		return "{}"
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
