package config

import (
	"time"

	"github.com/LiteyukiStudio/devops/internal/aiagent"
	"github.com/LiteyukiStudio/devops/internal/redisconfig"
	"github.com/LiteyukiStudio/devops/internal/secret"
)

// TelemetryConfig is the validated process telemetry snapshot. Telemetry code
// receives this value and never reads deployment configuration itself.
type TelemetryConfig struct {
	Endpoint           string
	Headers            map[string]string
	ResourceAttributes map[string]string
	LogFormat          string
	LogColor           string
	LogLevel           string
	NoColor            bool
}

// Shared contains values consumed by both API and Worker. It is immutable
// after startup and is explicitly passed to downstream services.
type Shared struct {
	Mode                   string
	PublicBaseURL          string
	DatabaseURL            string
	RedisAddr              string
	VolumeTransferJobImage string
	Telemetry              TelemetryConfig
	SecretCodec            secret.Codec
	VolumeTransferMaxBytes int64
}

type InitialAdminConfig struct {
	Email            string
	Name             string
	Password         string
	Language         string
	FreeQuotaCredits string
}

type APIConfig struct {
	BrowserTraceHeaders  map[string]string
	InitialAdmin         InitialAdminConfig
	Addr                 string
	MetricsAddr          string
	MetricsPath          string
	AppVersion           string
	BrowserTraceEndpoint string
	TrustedProxyCIDRs    []string
	AllowedOrigins       []string
	Shared
	AIAgent                 aiagent.Config
	DatabaseMaxOpenConns    int
	DatabaseMaxIdleConns    int
	DatabaseConnMaxLifetime time.Duration
	DatabaseConnMaxIdleTime time.Duration
	MetricsEnabled          bool
	EnableHSTS              bool
}

type WorkerConfig struct {
	BuildExecutorImage       string
	CertManagerClusterIssuer string
	InternalAPIBaseURL       string
	Shared
	AIAgent                     aiagent.Config
	DatabaseMaxOpenConns        int
	DatabaseMaxIdleConns        int
	DatabaseConnMaxLifetime     time.Duration
	DatabaseConnMaxIdleTime     time.Duration
	BuildJobTimeoutSeconds      int64
	BuildJobTTLSeconds          int64
	DeployRolloutTimeoutSeconds int64
	BuildCacheEnabled           bool
}

func (c Shared) RedisOptions() redisconfig.Options {
	return redisconfig.MustParse(c.RedisAddr)
}

func (c Shared) VolumeTransferEnabled() bool {
	return c.VolumeTransferJobImage != ""
}
