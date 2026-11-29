package model

import (
	"time"

	"gorm.io/gorm"
)

type GatewayRoute struct {
	CreatedAt              time.Time        `json:"createdAt"`
	UpdatedAt              time.Time        `json:"updatedAt"`
	CertificateNotAfter    *time.Time       `gorm:"-" json:"certificateNotAfter"`
	ObservedAt             *time.Time       `gorm:"-" json:"observedAt,omitempty"`
	DeleteStartedAt        *time.Time       `json:"deleteStartedAt"`
	DeleteFinishedAt       *time.Time       `json:"deleteFinishedAt"`
	DeletedAt              gorm.DeletedAt   `gorm:"index" json:"-"`
	ID                     string           `gorm:"primaryKey" json:"id"`
	ProjectID              string           `gorm:"index;not null" json:"projectId"`
	ApplicationID          string           `gorm:"index;not null" json:"applicationId"`
	DeploymentTargetID     string           `gorm:"index;not null;default:''" json:"deploymentTargetId"`
	Host                   string           `gorm:"index;not null" json:"host"`
	DomainSuffix           string           `gorm:"not null;default:''" json:"domainSuffix"`
	Path                   string           `gorm:"not null;default:/" json:"path"`
	TLSMode                string           `gorm:"not null;default:http-only" json:"tlsMode"`
	ParentGatewayName      string           `gorm:"not null;default:''" json:"parentGatewayName"`
	ParentGatewayNamespace string           `gorm:"not null;default:''" json:"parentGatewayNamespace"`
	SectionName            string           `gorm:"not null;default:''" json:"sectionName"`
	PathMatchType          string           `gorm:"not null;default:PathPrefix" json:"pathMatchType"`
	RequestHeaders         string           `gorm:"type:text;not null;default:''" json:"requestHeaders"`
	ResponseHeaders        string           `gorm:"type:text;not null;default:''" json:"responseHeaders"`
	URLRewrite             string           `gorm:"type:text;not null;default:''" json:"urlRewrite"`
	RequestRedirect        string           `gorm:"type:text;not null;default:''" json:"requestRedirect"`
	HostnameAliases        string           `gorm:"type:text;not null;default:''" json:"hostnameAliases"`
	CertificateStatus      string           `gorm:"-" json:"certificateStatus"`
	CertificateMessage     string           `gorm:"-" json:"certificateMessage"`
	CertificateIssuerKind  string           `gorm:"-" json:"certificateIssuerKind"`
	CertificateIssuerName  string           `gorm:"-" json:"certificateIssuerName"`
	CNAMEName              string           `json:"cnameName"`
	CNAMETarget            string           `json:"cnameTarget"`
	DNSStatus              string           `gorm:"-" json:"dnsStatus"`
	Status                 string           `gorm:"-" json:"status"`
	ObservationCode        string           `gorm:"-" json:"observationCode,omitempty"`
	DeleteStatus           string           `gorm:"index;not null;default:active" json:"deleteStatus"`
	DeleteMessage          string           `gorm:"type:text;not null;default:''" json:"deleteMessage"`
	AccessURL              string           `gorm:"-" json:"accessUrl"`
	RouteSummary           string           `gorm:"-" json:"routeSummary"`
	CreatedBy              string           `gorm:"index" json:"createdBy"`
	Conditions             []RouteCondition `gorm:"-" json:"conditions"`
	ServicePort            int              `gorm:"not null;default:80" json:"servicePort"`
	BackendWeight          int              `gorm:"not null;default:1" json:"backendWeight"`
	Enabled                bool             `gorm:"not null;default:true" json:"enabled"`
	IsDefault              bool             `gorm:"not null;default:false" json:"isDefault"`
}

type RouteCondition struct {
	Type               string `json:"type"`
	Status             string `json:"status"`
	Reason             string `json:"reason"`
	Message            string `json:"message"`
	ObservedGeneration int64  `json:"observedGeneration"`
}
