package kubernetes

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"

	"golang.org/x/crypto/bcrypt"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

const (
	GatewayAuthModeNone         = "none"
	GatewayAuthModeBasic        = "basic"
	GatewayAuthModeBearer       = "bearer"
	GatewayAuthModePlatformSSO  = "platform_sso"
	GatewayAuthModeExternalOIDC = "external_oidc"

	traefikMiddlewareGroup   = "traefik.io"
	traefikMiddlewareKind    = "Middleware"
	lockedBasicAuthUser      = "__luna_locked__"
	gatewaySSOCookieName     = "__luna_gw_auth"
	gatewayHostSSOCookieName = "__Host-luna_gw_auth"
)

var traefikMiddlewareGVR = schema.GroupVersionResource{
	Group:    traefikMiddlewareGroup,
	Version:  "v1alpha1",
	Resource: "middlewares",
}

// GatewayAuthSpec 描述单个 HTTPRoute 的网关级鉴权配置（与具体网关控制器解耦）。
type GatewayAuthSpec struct {
	GatewayClassName   string
	Mode               string
	RouteID            string
	ProjectID          string
	ApplicationID      string
	DeploymentTargetID string
	ServiceName        string
	Namespace          string
	RouteName          string
	ForwardAuthURL     string
	BasicAuthUsers     []string
	PassUserHeaders    bool
}

// GatewayAuthAdapter 抽象不同 Gateway API 控制器（如 Traefik / Envoy Gateway）的鉴权资源下发逻辑。
type GatewayAuthAdapter interface {
	Name() string
	Supports(gatewayClassName string) bool
	Apply(ctx context.Context, client *Client, spec GatewayAuthSpec) ([]gatewayv1.HTTPRouteFilter, error)
	Cleanup(ctx context.Context, client *Client, namespace, routeName, routeID string) error
}

var gatewayAuthAdapters = []GatewayAuthAdapter{
	traefikAuthAdapter{},
}

// ResolveGatewayAuthAdapter 按集群 GatewayClassName 解析匹配的网关鉴权适配器。
func ResolveGatewayAuthAdapter(gatewayClassName string) (GatewayAuthAdapter, bool) {
	normalized := strings.ToLower(strings.TrimSpace(gatewayClassName))
	if normalized == "" {
		normalized = "traefik"
	}
	for _, adapter := range gatewayAuthAdapters {
		if adapter.Supports(normalized) {
			return adapter, true
		}
	}
	return nil, false
}

// NormalizeGatewayAuthMode 归一化路由鉴权模式，空值等价于 none。
func NormalizeGatewayAuthMode(mode string) string {
	trimmed := strings.ToLower(strings.TrimSpace(mode))
	if trimmed == "" {
		return GatewayAuthModeNone
	}
	return trimmed
}

// CleanupGatewayAuth 清理该访问入口对应的网关鉴权及限流中间件资源（供路由停用或删除时调用）。
func (c *Client) CleanupGatewayAuth(ctx context.Context, gatewayClassName, namespace, routeName, routeID string) error {
	if err := c.cleanupGatewayAuthOnly(ctx, gatewayClassName, namespace, routeName, routeID); err != nil {
		return err
	}
	return c.CleanupGatewayRateLimit(ctx, gatewayClassName, namespace, routeName, routeID)
}

func (c *Client) cleanupGatewayAuthOnly(ctx context.Context, gatewayClassName, namespace, routeName, routeID string) error {
	adapter, ok := ResolveGatewayAuthAdapter(gatewayClassName)
	if !ok {
		return nil
	}
	return adapter.Cleanup(ctx, c, namespace, routeName, routeID)
}

func (c *Client) applyGatewayRateLimitMiddleware(ctx context.Context, spec HTTPRouteSpec, gatewayClassName string) (gatewayv1.HTTPRouteFilter, error) {
	if _, ok := ResolveGatewayAuthAdapter(gatewayClassName); !ok {
		return gatewayv1.HTTPRouteFilter{}, fmt.Errorf("gateway rate limiting is not supported for GatewayClass %q", strings.TrimSpace(gatewayClassName))
	}
	if c.dynamic == nil {
		return gatewayv1.HTTPRouteFilter{}, fmt.Errorf("kubernetes dynamic client is not configured for gateway rate limit")
	}
	namespace := strings.TrimSpace(spec.Namespace)
	routeName := strings.TrimSpace(spec.Name)
	if namespace == "" || routeName == "" {
		return gatewayv1.HTTPRouteFilter{}, fmt.Errorf("gateway rate limit namespace and route name are required")
	}
	rl := spec.RateLimit
	burst := rl.Burst
	if burst <= 0 {
		burst = rl.Average
	}
	period := strings.TrimSpace(rl.Period)
	if period == "" {
		period = "1s"
	}
	mwName := gatewayRateLimitResourceName(routeName)
	labels := gatewayLabelsForSpec(spec.ProjectID, spec.ApplicationID, spec.DeploymentTargetID, spec.RouteID, spec.ServiceName)
	middlewareObj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "traefik.io/v1alpha1",
			"kind":       traefikMiddlewareKind,
			"metadata": map[string]any{
				"name":      mwName,
				"namespace": namespace,
				"labels":    stringMapToAnyMap(labels),
			},
			"spec": map[string]any{
				"rateLimit": map[string]any{
					"average": rl.Average,
					"burst":   burst,
					"period":  period,
				},
			},
		},
	}
	if err := c.applyTraefikMiddleware(ctx, namespace, mwName, spec.RouteID, middlewareObj); err != nil {
		return gatewayv1.HTTPRouteFilter{}, err
	}
	return gatewayv1.HTTPRouteFilter{
		Type: gatewayv1.HTTPRouteFilterExtensionRef,
		ExtensionRef: &gatewayv1.LocalObjectReference{
			Group: traefikMiddlewareGroup,
			Kind:  traefikMiddlewareKind,
			Name:  gatewayv1.ObjectName(mwName),
		},
	}, nil
}

// CleanupGatewayRateLimit 清理该访问入口对应的 Traefik RateLimit Middleware（供关闭限流、路由停用或删除时调用）。
func (c *Client) CleanupGatewayRateLimit(ctx context.Context, gatewayClassName, namespace, routeName, routeID string) error {
	if _, ok := ResolveGatewayAuthAdapter(gatewayClassName); !ok {
		return nil
	}
	namespace = strings.TrimSpace(namespace)
	routeName = strings.TrimSpace(routeName)
	if namespace == "" || routeName == "" || c.dynamic == nil {
		return nil
	}
	mwName := gatewayRateLimitResourceName(routeName)
	mwRes := c.dynamic.Resource(traefikMiddlewareGVR).Namespace(namespace)
	existing, err := mwRes.Get(ctx, mwName, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil
		}
		return fmt.Errorf("get traefik rate limit Middleware %s/%s: %w", namespace, mwName, err)
	}
	if existing == nil {
		return nil
	}
	if err := verifyGatewayAuthOwnership("Middleware", existing.GetLabels(), routeID); err != nil {
		return err
	}
	if err := mwRes.Delete(ctx, mwName, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("delete traefik rate limit Middleware %s/%s: %w", namespace, mwName, err)
	}
	return nil
}

type traefikAuthAdapter struct{}

func (traefikAuthAdapter) Name() string { return "traefik" }

func (traefikAuthAdapter) Supports(gatewayClassName string) bool {
	normalized := strings.ToLower(strings.TrimSpace(gatewayClassName))
	return normalized == "traefik"
}

func (traefikAuthAdapter) Apply(ctx context.Context, client *Client, spec GatewayAuthSpec) ([]gatewayv1.HTTPRouteFilter, error) {
	mode := NormalizeGatewayAuthMode(spec.Mode)
	if mode == GatewayAuthModeNone {
		return nil, nil
	}
	if mode != GatewayAuthModeBasic &&
		mode != GatewayAuthModeBearer &&
		mode != GatewayAuthModePlatformSSO &&
		mode != GatewayAuthModeExternalOIDC {
		return nil, fmt.Errorf("unsupported gateway auth mode %q for traefik adapter", mode)
	}
	if client.client == nil || client.dynamic == nil {
		return nil, fmt.Errorf("kubernetes client is not fully configured for gateway auth")
	}

	namespace := strings.TrimSpace(spec.Namespace)
	routeName := strings.TrimSpace(spec.RouteName)
	if namespace == "" || routeName == "" {
		return nil, fmt.Errorf("gateway auth namespace and route name are required")
	}
	authName := gatewayAuthResourceName(routeName)
	labels := gatewayLabelsForSpec(spec.ProjectID, spec.ApplicationID, spec.DeploymentTargetID, spec.RouteID, spec.ServiceName)

	var middlewareSpec map[string]any
	switch mode {
	case GatewayAuthModeBasic:
		usersPayload, err := buildBasicAuthUsersPayload(spec.BasicAuthUsers)
		if err != nil {
			return nil, err
		}
		if err := client.applyGatewayAuthSecret(ctx, namespace, authName, spec.RouteID, labels, usersPayload); err != nil {
			return nil, err
		}
		middlewareSpec = map[string]any{
			"basicAuth": map[string]any{
				"secret":       authName,
				"removeHeader": true,
			},
		}
	case GatewayAuthModeBearer, GatewayAuthModePlatformSSO, GatewayAuthModeExternalOIDC:
		forwardAuthURL, err := validateGatewayForwardAuthAddress(spec.ForwardAuthURL)
		if err != nil {
			return nil, err
		}
		forwardAuthSpec := map[string]any{
			"address":            forwardAuthURL,
			"trustForwardHeader": false,
			"authRequestHeaders": []any{
				"Authorization",
				"Cookie",
				"Accept",
			},
			// 始终声明 Authorization、Cookie 与 X-Luna-User-* 为 authResponseHeaders，利用 Traefik 先删除再按响应回写的语义：
			// 1) 防止外部请求在 bypassPaths、软鉴权匿名访问或未开启 passUserHeaders 时伪造 X-Luna-User-*；
			// 2) 消费路由 Bearer Token 或平台 PAT 时不回写 Authorization，防止凭据泄漏到上游业务容器；
			// 3) 仅回写剥离 __Host-luna_gw_* / __luna_gw_* 网关会话 Cookie 后的业务 Cookie，防止网关会话令牌泄漏到上游容器。
			"authResponseHeaders": []any{
				"Authorization",
				"Cookie",
				"X-Luna-User-Id",
				"X-Luna-User-Name",
				"X-Luna-User-Email",
			},
		}
		if mode == GatewayAuthModePlatformSSO || mode == GatewayAuthModeExternalOIDC {
			forwardAuthSpec["addAuthCookiesToResponse"] = []any{
				gatewayHostSSOCookieName,
				gatewaySSOCookieName,
			}
		}
		middlewareSpec = map[string]any{
			"forwardAuth": forwardAuthSpec,
		}
	}

	middlewareObj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "traefik.io/v1alpha1",
			"kind":       traefikMiddlewareKind,
			"metadata": map[string]any{
				"name":      authName,
				"namespace": namespace,
				"labels":    stringMapToAnyMap(labels),
			},
			"spec": middlewareSpec,
		},
	}
	if err := client.applyTraefikMiddleware(ctx, namespace, authName, spec.RouteID, middlewareObj); err != nil {
		return nil, err
	}
	// 从 Basic Auth 切换为 ForwardAuth 模式时，清理遗留的 Basic Auth htpasswd Secret。
	if mode != GatewayAuthModeBasic {
		if err := client.deleteGatewayAuthSecretIfOwned(ctx, namespace, authName, spec.RouteID); err != nil {
			return nil, err
		}
	}

	return []gatewayv1.HTTPRouteFilter{{
		Type: gatewayv1.HTTPRouteFilterExtensionRef,
		ExtensionRef: &gatewayv1.LocalObjectReference{
			Group: traefikMiddlewareGroup,
			Kind:  traefikMiddlewareKind,
			Name:  gatewayv1.ObjectName(authName),
		},
	}}, nil
}

func (traefikAuthAdapter) Cleanup(ctx context.Context, client *Client, namespace, routeName, routeID string) error {
	namespace = strings.TrimSpace(namespace)
	routeName = strings.TrimSpace(routeName)
	if namespace == "" || routeName == "" {
		return nil
	}
	authName := gatewayAuthResourceName(routeName)

	if client.dynamic != nil {
		mwRes := client.dynamic.Resource(traefikMiddlewareGVR).Namespace(namespace)
		existing, err := mwRes.Get(ctx, authName, metav1.GetOptions{})
		if err != nil {
			if !apierrors.IsNotFound(err) {
				return fmt.Errorf("get traefik Middleware %s/%s: %w", namespace, authName, err)
			}
		} else if existing != nil {
			if err := verifyGatewayAuthOwnership("Middleware", existing.GetLabels(), routeID); err != nil {
				return err
			}
			if err := mwRes.Delete(ctx, authName, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
				return fmt.Errorf("delete traefik Middleware %s/%s: %w", namespace, authName, err)
			}
		}
	}

	if client.client != nil {
		if err := client.deleteGatewayAuthSecretIfOwned(ctx, namespace, authName, routeID); err != nil {
			return err
		}
	}

	return nil
}

func (c *Client) deleteGatewayAuthSecretIfOwned(ctx context.Context, namespace, authName, routeID string) error {
	secrets := c.client.CoreV1().Secrets(namespace)
	existing, err := secrets.Get(ctx, authName, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil
		}
		return fmt.Errorf("get gateway auth Secret %s/%s: %w", namespace, authName, err)
	}
	if existing == nil {
		return nil
	}
	if err := verifyGatewayAuthOwnership("Secret", existing.Labels, routeID); err != nil {
		return err
	}
	if err := secrets.Delete(ctx, authName, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("delete gateway auth Secret %s/%s: %w", namespace, authName, err)
	}
	return nil
}

func validateGatewayForwardAuthAddress(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("gateway forward auth address is required")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("gateway forward auth address is invalid: %w", err)
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || strings.TrimSpace(parsed.Host) == "" {
		return "", fmt.Errorf("gateway forward auth address must be an http or https URL")
	}
	if parsed.User != nil {
		return "", fmt.Errorf("gateway forward auth address must not contain embedded credentials")
	}
	return trimmed, nil
}

func (c *Client) applyGatewayAuthSecret(ctx context.Context, namespace, name, routeID string, labels map[string]string, usersPayload string) error {
	secrets := c.client.CoreV1().Secrets(namespace)
	desired := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
			Labels:    labels,
		},
		Type: corev1.SecretTypeOpaque,
		StringData: map[string]string{
			"users": usersPayload,
		},
	}
	existing, err := secrets.Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = secrets.Create(ctx, desired, metav1.CreateOptions{})
		return err
	}
	if err != nil {
		return err
	}
	if err := verifyGatewayAuthOwnership("Secret", existing.Labels, routeID); err != nil {
		return err
	}
	desired.ResourceVersion = existing.ResourceVersion
	_, err = secrets.Update(ctx, desired, metav1.UpdateOptions{})
	return err
}

func (c *Client) applyTraefikMiddleware(ctx context.Context, namespace, name, routeID string, desired *unstructured.Unstructured) error {
	resource := c.dynamic.Resource(traefikMiddlewareGVR).Namespace(namespace)
	existing, err := resource.Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = resource.Create(ctx, desired, metav1.CreateOptions{})
		if apierrors.IsNotFound(err) {
			return fmt.Errorf("Traefik Middleware CRD (traefik.io/v1alpha1) is not installed in cluster")
		}
		return err
	}
	if err != nil {
		return err
	}
	if err := verifyGatewayAuthOwnership("Middleware", existing.GetLabels(), routeID); err != nil {
		return err
	}
	desired.SetResourceVersion(existing.GetResourceVersion())
	_, err = resource.Update(ctx, desired, metav1.UpdateOptions{})
	return err
}

func verifyGatewayAuthOwnership(kind string, existingLabels map[string]string, routeID string) error {
	if strings.TrimSpace(existingLabels[ManagedByLabel]) != ManagedByValue {
		return fmt.Errorf("existing %s is not managed by %s", kind, ManagedByValue)
	}
	trimmedRouteID := strings.TrimSpace(routeID)
	if trimmedRouteID == "" {
		return fmt.Errorf("gateway route id is required to verify %s ownership", kind)
	}
	if strings.TrimSpace(existingLabels[GatewayRouteIDLabel]) != trimmedRouteID {
		return fmt.Errorf("existing %s belongs to a different gateway route", kind)
	}
	return nil
}

func buildBasicAuthUsersPayload(users []string) (string, error) {
	cleaned := make([]string, 0, len(users))
	for _, entry := range users {
		trimmed := strings.TrimSpace(entry)
		if trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}
	if len(cleaned) == 0 {
		// Fail-closed：当路由已开启 Basic Auth 但尚未配置任何有效账号时，写入一个不可匹配的随机 bcrypt 凭据，
		// 保证 Traefik Middleware 正常加载并拒绝全部访问（401），而非回退为放行或报错 500。
		secret := make([]byte, 24)
		if _, err := rand.Read(secret); err != nil {
			return "", fmt.Errorf("generate locked basic auth secret: %w", err)
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(hex.EncodeToString(secret)), bcrypt.MinCost)
		if err != nil {
			return "", fmt.Errorf("hash locked basic auth secret: %w", err)
		}
		return lockedBasicAuthUser + ":" + string(hash), nil
	}
	return strings.Join(cleaned, "\n"), nil
}

func gatewayAuthResourceName(routeName string) string {
	return gatewaySubResourceName(routeName, "-auth")
}

func gatewayRateLimitResourceName(routeName string) string {
	return gatewaySubResourceName(routeName, "-ratelimit")
}

func gatewaySubResourceName(routeName, suffix string) string {
	trimmed := strings.TrimSpace(routeName)
	if len(trimmed)+len(suffix) <= 63 {
		return trimmed + suffix
	}
	sum := sha256.Sum256([]byte(trimmed))
	hashSuffix := "-" + hex.EncodeToString(sum[:4]) + suffix
	prefix := strings.TrimRight(trimmed[:63-len(hashSuffix)], "-")
	return prefix + hashSuffix
}

func stringMapToAnyMap(values map[string]string) map[string]any {
	result := make(map[string]any, len(values))
	for key, value := range values {
		result[key] = value
	}
	return result
}
