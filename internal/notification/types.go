package notification

import (
	"context"
	"encoding/json"
	"time"
)

const (
	AdapterKindWebhook = "webhook"
	AdapterKindSMTP    = "smtp"

	SeverityInfo    = "info"
	SeverityWarning = "warning"
	SeverityError   = "error"
)

type Event struct {
	OccurredAt          time.Time              `json:"occurredAt"`
	AIDiagnosis         *AIDiagnosisContext    `json:"aiDiagnosis,omitempty"`
	Links               map[string]string      `json:"links"`
	Certificate         CertificateContext     `json:"certificate"`
	Build               BuildContext           `json:"build"`
	Hook                HookContext            `json:"hook"`
	Gateway             GatewayContext         `json:"gateway"`
	ServiceBinding      ServiceBindingContext  `json:"serviceBinding"`
	Project             EntityRef              `json:"project"`
	Application         EntityRef              `json:"application"`
	DeploymentTarget    EntityRef              `json:"deploymentTarget"`
	Actor               ActorContext           `json:"actor"`
	ID                  string                 `json:"id"`
	Type                string                 `json:"type"`
	Severity            string                 `json:"severity"`
	Locale              string                 `json:"locale"`
	ResourceOwnerUserID string                 `json:"resourceOwnerUserId"`
	CorrelationID       string                 `json:"correlationId"`
	TraceID             string                 `json:"traceId"`
	DedupKey            string                 `json:"-"`
	Message             string                 `json:"message"`
	Release             ReleaseContext         `json:"release"`
	EligibleRuleIDs     []string               `json:"eligibleRuleIds,omitempty"`
	Runtime             RuntimeIncidentContext `json:"runtime"`
}

type RuntimeIncidentContext struct {
	ExitCode         *int32     `json:"exitCode,omitempty"`
	FirstDetectedAt  *time.Time `json:"firstDetectedAt,omitempty"`
	ResolvedAt       *time.Time `json:"resolvedAt,omitempty"`
	IncidentID       string     `json:"incidentId,omitempty"`
	IncidentKind     string     `json:"incidentKind,omitempty"`
	PodName          string     `json:"podName,omitempty"`
	ContainerName    string     `json:"containerName,omitempty"`
	Reason           string     `json:"reason,omitempty"`
	Summary          string     `json:"summary,omitempty"`
	DiagnosticDetail string     `json:"diagnosticDetail,omitempty"`
	ReminderCount    int        `json:"reminderCount,omitempty"`
	DurationSeconds  int64      `json:"durationSeconds,omitempty"`
	RestartCount     int32      `json:"restartCount,omitempty"`
	ReadyReplicas    int32      `json:"readyReplicas,omitempty"`
	DesiredReplicas  int32      `json:"desiredReplicas,omitempty"`
	OOMKilled        bool       `json:"oomKilled,omitempty"`
	IsReminder       bool       `json:"isReminder,omitempty"`
}

type ServiceBindingContext struct {
	ID                       string `json:"id"`
	Status                   string `json:"status"`
	SourceDeploymentTargetID string `json:"sourceDeploymentTargetId"`
	TargetApplicationID      string `json:"targetApplicationId"`
	TargetDeploymentTargetID string `json:"targetDeploymentTargetId"`
}

type AIDiagnosisContext struct {
	RootCauseSummary      string   `json:"rootCauseSummary,omitempty"`
	Confidence            string   `json:"confidence,omitempty"`
	AutoHealSummary       string   `json:"autoHealSummary,omitempty"`
	ProposedActionSummary string   `json:"proposedActionSummary,omitempty"`
	Suggestions           []string `json:"suggestions,omitempty"`
	CircuitBreakerTripped bool     `json:"circuitBreakerTripped,omitempty"`
}

type EntityRef struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Identifier string `json:"identifier"`
}

type BuildContext struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Message string `json:"message"`
	Image   string `json:"image"`
	GitRef  string `json:"gitRef"`
	GitSHA  string `json:"gitSha"`
}

type ReleaseContext struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	ImageRef string `json:"imageRef"`
	Message  string `json:"message"`
	Revision int    `json:"revision"`
}

type HookContext struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Phase   string `json:"phase"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

type GatewayContext struct {
	ID      string `json:"id"`
	Domain  string `json:"domain"`
	Path    string `json:"path"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

type CertificateContext struct {
	RouteID    string     `json:"routeId"`
	Host       string     `json:"host"`
	Status     string     `json:"status"`
	Message    string     `json:"message"`
	NotAfter   *time.Time `json:"notAfter"`
	IssuerKind string     `json:"issuerKind"`
	IssuerName string     `json:"issuerName"`
}

type ActorContext struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type Template struct {
	Subject string
	Body    string
	JSON    string
}

type RenderedMessage struct {
	Headers  map[string]string
	Subject  string
	Body     string
	HTMLBody string
	Method   string
	URL      string
	JSON     []byte
}

type SendResult struct {
	ResponseSnippet string
	StatusCode      int
}

type Adapter interface {
	Kind() string
	Validate(ctx context.Context, config json.RawMessage, secretResolver SecretResolver) error
	Render(ctx context.Context, event Event, template Template, config json.RawMessage, secrets json.RawMessage, secretResolver SecretResolver, locale string) (RenderedMessage, error)
	Send(ctx context.Context, config json.RawMessage, secrets json.RawMessage, message RenderedMessage, secretResolver SecretResolver) (SendResult, error)
	Test(ctx context.Context, config json.RawMessage, secrets json.RawMessage, secretResolver SecretResolver) error
}

type SecretResolver interface {
	ResolveContext(ctx context.Context, ref string) string
}

type StaticSecretResolver map[string]string

func (r StaticSecretResolver) ResolveContext(_ context.Context, ref string) string {
	return r[ref]
}
