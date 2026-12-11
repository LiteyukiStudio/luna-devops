package kubernetes

import (
	"context"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

func newGatewayAuthTestClient(t *testing.T, objects ...runtime.Object) (*Client, *fake.Clientset, *dynamicfake.FakeDynamicClient) {
	t.Helper()
	scheme := runtime.NewScheme()
	dynamicClient := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		gatewayClassGVR:      "GatewayClassList",
		gatewayGVR:           "GatewayList",
		httpRouteGVR:         "HTTPRouteList",
		traefikMiddlewareGVR: "MiddlewareList",
	}, objects...)
	kubeClient := fake.NewSimpleClientset()
	return NewClientForInterfaces(kubeClient, dynamicClient), kubeClient, dynamicClient
}

func TestResolveGatewayAuthAdapter(t *testing.T) {
	if adapter, ok := ResolveGatewayAuthAdapter("traefik"); !ok || adapter.Name() != "traefik" {
		t.Fatalf("ResolveGatewayAuthAdapter(traefik) = (%v, %v), want traefik", adapter, ok)
	}
	if adapter, ok := ResolveGatewayAuthAdapter(""); !ok || adapter.Name() != "traefik" {
		t.Fatalf("ResolveGatewayAuthAdapter(empty) = (%v, %v), want traefik default", adapter, ok)
	}
	if _, ok := ResolveGatewayAuthAdapter("envoy-gateway"); ok {
		t.Fatalf("ResolveGatewayAuthAdapter(envoy-gateway) unexpectedly succeeded")
	}
}

func TestApplyHTTPRouteWithTraefikBasicAuthAndCleanup(t *testing.T) {
	client, kubeClient, dynamicClient := newGatewayAuthTestClient(t)
	hash, err := bcrypt.GenerateFromPassword([]byte("super-secret-123"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt hash: %v", err)
	}

	spec := HTTPRouteSpec{
		Name:                   "luna-gwr-1",
		Namespace:              "ns-demo",
		ProjectID:              "prj_1",
		ApplicationID:          "app_1",
		DeploymentTargetID:     "dplt_1",
		RouteID:                "gwr_1",
		Host:                   "loki.example.com",
		Path:                   "/",
		PathMatchType:          "PathPrefix",
		ParentGatewayName:      "luna-gateway",
		ParentGatewayNamespace: "kube-system",
		ServiceName:            "loki",
		ServicePort:            3100,
		Auth: GatewayAuthSpec{
			GatewayClassName: "traefik",
			Mode:             GatewayAuthModeBasic,
			BasicAuthUsers:   []string{"ops:" + string(hash)},
		},
	}

	if err := client.ApplyHTTPRoute(context.Background(), spec); err != nil {
		t.Fatalf("ApplyHTTPRoute(basic) error = %v", err)
	}

	authName := gatewayAuthResourceName(spec.Name)
	secret, err := kubeClient.CoreV1().Secrets("ns-demo").Get(context.Background(), authName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected basic auth Secret: %v", err)
	}
	if secret.StringData["users"] != "ops:"+string(hash) {
		t.Fatalf("unexpected Secret users payload: %q", secret.StringData["users"])
	}
	if secret.Labels[GatewayRouteIDLabel] != "gwr_1" || secret.Labels[ManagedByLabel] != ManagedByValue {
		t.Fatalf("unexpected Secret labels: %#v", secret.Labels)
	}

	mw, err := dynamicClient.Resource(traefikMiddlewareGVR).Namespace("ns-demo").Get(context.Background(), authName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected Traefik Middleware: %v", err)
	}
	mwSecret, _, _ := unstructured.NestedString(mw.Object, "spec", "basicAuth", "secret")
	mwRemoveHeader, _, _ := unstructured.NestedBool(mw.Object, "spec", "basicAuth", "removeHeader")
	if mwSecret != authName || !mwRemoveHeader {
		t.Fatalf("unexpected Middleware spec: secret=%q removeHeader=%v", mwSecret, mwRemoveHeader)
	}

	route, err := dynamicClient.Resource(httpRouteGVR).Namespace("ns-demo").Get(context.Background(), spec.Name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected HTTPRoute: %v", err)
	}
	rules, _, _ := unstructured.NestedSlice(route.Object, "spec", "rules")
	filters, _, _ := unstructured.NestedSlice(rules[0].(map[string]any), "filters")
	if len(filters) != 1 {
		t.Fatalf("expected 1 ExtensionRef filter, got %#v", filters)
	}
	extRef := filters[0].(map[string]any)["extensionRef"].(map[string]any)
	if extRef["group"] != "traefik.io" || extRef["kind"] != "Middleware" || extRef["name"] != authName {
		t.Fatalf("unexpected ExtensionRef: %#v", extRef)
	}

	// Switch back to none -> HTTPRoute loses ExtensionRef and Middleware + Secret are cleaned up.
	spec.Auth.Mode = GatewayAuthModeNone
	spec.Auth.BasicAuthUsers = nil
	if err := client.ApplyHTTPRoute(context.Background(), spec); err != nil {
		t.Fatalf("ApplyHTTPRoute(none) error = %v", err)
	}
	if _, err := dynamicClient.Resource(traefikMiddlewareGVR).Namespace("ns-demo").Get(context.Background(), authName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("expected Middleware to be deleted, err = %v", err)
	}
	if _, err := kubeClient.CoreV1().Secrets("ns-demo").Get(context.Background(), authName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("expected Secret to be deleted, err = %v", err)
	}
}

func TestTraefikBasicAuthFailClosedWhenEmptyUsers(t *testing.T) {
	client, kubeClient, _ := newGatewayAuthTestClient(t)
	spec := HTTPRouteSpec{
		Name:                   "luna-gwr-empty",
		Namespace:              "ns-demo",
		RouteID:                "gwr_empty",
		Host:                   "tempo.example.com",
		ParentGatewayName:      "luna-gateway",
		ParentGatewayNamespace: "kube-system",
		ServiceName:            "tempo",
		ServicePort:            3200,
		Auth: GatewayAuthSpec{
			GatewayClassName: "traefik",
			Mode:             GatewayAuthModeBasic,
			BasicAuthUsers:   nil,
		},
	}

	if err := client.ApplyHTTPRoute(context.Background(), spec); err != nil {
		t.Fatalf("ApplyHTTPRoute(basic empty) error = %v", err)
	}
	secret, err := kubeClient.CoreV1().Secrets("ns-demo").Get(context.Background(), gatewayAuthResourceName(spec.Name), metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected fail-closed Secret: %v", err)
	}
	payload := secret.StringData["users"]
	if !strings.HasPrefix(payload, lockedBasicAuthUser+":$2") {
		t.Fatalf("expected locked bcrypt entry, got %q", payload)
	}
}

func TestTraefikAuthAdapterRejectsUnmanagedSecretOverwrite(t *testing.T) {
	client, kubeClient, _ := newGatewayAuthTestClient(t)
	authName := gatewayAuthResourceName("luna-gwr-conflict")
	if _, err := kubeClient.CoreV1().Secrets("ns-demo").Create(context.Background(), &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      authName,
			Namespace: "ns-demo",
			Labels:    map[string]string{"app": "user-owned"},
		},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("seed unmanaged secret: %v", err)
	}

	err := client.ApplyHTTPRoute(context.Background(), HTTPRouteSpec{
		Name:                   "luna-gwr-conflict",
		Namespace:              "ns-demo",
		RouteID:                "gwr_conflict",
		Host:                   "prom.example.com",
		ParentGatewayName:      "luna-gateway",
		ParentGatewayNamespace: "kube-system",
		ServiceName:            "prom",
		ServicePort:            9090,
		Auth: GatewayAuthSpec{
			GatewayClassName: "traefik",
			Mode:             GatewayAuthModeBasic,
		},
	})
	if err == nil || !strings.Contains(err.Error(), "not managed") {
		t.Fatalf("expected ownership protection error, got %v", err)
	}

	if err := verifyGatewayAuthOwnership("Secret", map[string]string{ManagedByLabel: ManagedByValue, GatewayRouteIDLabel: "gwr_1"}, ""); err == nil || !strings.Contains(err.Error(), "route id is required") {
		t.Fatalf("expected fail-closed error for empty routeID, got %v", err)
	}
}

func TestTraefikAuthAdapterForwardAuthBearerAndSSOAndSecretCleanup(t *testing.T) {
	client, kubeClient, dynamicClient := newGatewayAuthTestClient(t)
	ctx := context.Background()

	// 先下发 Basic Auth 以便验证切换为 ForwardAuth 时会清理遗留 Secret。
	baseSpec := HTTPRouteSpec{
		Name:                   "luna-gwr-fa",
		Namespace:              "ns-demo",
		ProjectID:              "prj_1",
		ApplicationID:          "app_1",
		DeploymentTargetID:     "tgt_1",
		RouteID:                "gwr_fa",
		Host:                   "admin.example.com",
		ParentGatewayName:      "luna-gateway",
		ParentGatewayNamespace: "kube-system",
		ServiceName:            "admin",
		ServicePort:            8080,
		Auth: GatewayAuthSpec{
			GatewayClassName: "traefik",
			Mode:             GatewayAuthModeBasic,
			BasicAuthUsers:   []string{"ops:$2a$10$abcdef0123456789012345"},
		},
	}
	if err := client.ApplyHTTPRoute(ctx, baseSpec); err != nil {
		t.Fatalf("ApplyHTTPRoute(basic) error = %v", err)
	}
	authName := gatewayAuthResourceName(baseSpec.Name)
	if _, err := kubeClient.CoreV1().Secrets("ns-demo").Get(ctx, authName, metav1.GetOptions{}); err != nil {
		t.Fatalf("expected initial basic auth Secret: %v", err)
	}

	// 1. 切换为 bearer ForwardAuth：生成 forwardAuth Middleware 并删除旧 Basic Auth Secret。
	bearerSpec := baseSpec
	bearerSpec.Auth = GatewayAuthSpec{
		GatewayClassName: "traefik",
		Mode:             GatewayAuthModeBearer,
		ForwardAuthURL:   "http://luna-devops-api.luna-devops.svc.cluster.local:8080/api/v1/gateway/forward-auth?routeId=gwr_fa",
	}
	if err := client.ApplyHTTPRoute(ctx, bearerSpec); err != nil {
		t.Fatalf("ApplyHTTPRoute(bearer) error = %v", err)
	}
	if _, err := kubeClient.CoreV1().Secrets("ns-demo").Get(ctx, authName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("expected basic auth Secret deleted on switch to bearer, err=%v", err)
	}
	mw, err := dynamicClient.Resource(traefikMiddlewareGVR).Namespace("ns-demo").Get(ctx, authName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected forwardAuth Middleware: %v", err)
	}
	fa, ok := mw.Object["spec"].(map[string]any)["forwardAuth"].(map[string]any)
	if !ok {
		t.Fatalf("expected spec.forwardAuth, got %#v", mw.Object["spec"])
	}
	if fa["address"] != bearerSpec.Auth.ForwardAuthURL {
		t.Fatalf("forwardAuth address = %v, want %q", fa["address"], bearerSpec.Auth.ForwardAuthURL)
	}
	if fa["trustForwardHeader"] != false {
		t.Fatalf("expected trustForwardHeader=false, got %v", fa["trustForwardHeader"])
	}
	reqHeaders, _ := fa["authRequestHeaders"].([]any)
	if len(reqHeaders) != 3 {
		t.Fatalf("expected 3 authRequestHeaders (no X-Forwarded-*), got %#v", reqHeaders)
	}
	if _, hasCookies := fa["addAuthCookiesToResponse"]; hasCookies {
		t.Fatalf("bearer mode should not set addAuthCookiesToResponse, got %v", fa["addAuthCookiesToResponse"])
	}
	respHeaders, _ := fa["authResponseHeaders"].([]any)
	if len(respHeaders) != 5 {
		t.Fatalf("expected 5 authResponseHeaders (Authorization + Cookie + X-Luna-User-*), got %#v", respHeaders)
	}

	// 2. 切换为 platform_sso（非根路径 /admin）：包含 addAuthCookiesToResponse 与独立 Exact /.luna-auth/callback 规则。
	ssoSpec := bearerSpec
	ssoSpec.Path = "/admin"
	ssoSpec.Auth.Mode = GatewayAuthModePlatformSSO
	ssoSpec.Auth.PassUserHeaders = true
	if err := client.ApplyHTTPRoute(ctx, ssoSpec); err != nil {
		t.Fatalf("ApplyHTTPRoute(platform_sso) error = %v", err)
	}
	mw, err = dynamicClient.Resource(traefikMiddlewareGVR).Namespace("ns-demo").Get(ctx, authName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected platform_sso Middleware: %v", err)
	}
	fa = mw.Object["spec"].(map[string]any)["forwardAuth"].(map[string]any)
	cookies, _ := fa["addAuthCookiesToResponse"].([]any)
	if len(cookies) != 2 || cookies[0] != gatewayHostSSOCookieName || cookies[1] != gatewaySSOCookieName {
		t.Fatalf("expected addAuthCookiesToResponse=[%s %s], got %#v", gatewayHostSSOCookieName, gatewaySSOCookieName, cookies)
	}
	routeObj, err := httpRouteObjectWithExtraFilters(ssoSpec, []gatewayv1.HTTPRouteFilter{{
		Type: gatewayv1.HTTPRouteFilterExtensionRef,
		ExtensionRef: &gatewayv1.LocalObjectReference{
			Group: traefikMiddlewareGroup,
			Kind:  traefikMiddlewareKind,
			Name:  gatewayv1.ObjectName(authName),
		},
	}})
	if err != nil {
		t.Fatalf("httpRouteObjectWithExtraFilters error = %v", err)
	}
	if len(routeObj.Spec.Rules) != 3 {
		t.Fatalf("expected 3 HTTPRoute rules for non-root platform_sso route, got %d", len(routeObj.Spec.Rules))
	}
	cbMatch := routeObj.Spec.Rules[1].Matches[0].Path
	if cbMatch == nil || cbMatch.Type == nil || *cbMatch.Type != gatewayv1.PathMatchExact || cbMatch.Value == nil || *cbMatch.Value != "/.luna-auth/callback" {
		t.Fatalf("expected Exact /.luna-auth/callback rule, got %#v", cbMatch)
	}
	logoutMatch := routeObj.Spec.Rules[2].Matches[0].Path
	if logoutMatch == nil || logoutMatch.Type == nil || *logoutMatch.Type != gatewayv1.PathMatchExact || logoutMatch.Value == nil || *logoutMatch.Value != "/.luna-auth/logout" {
		t.Fatalf("expected Exact /.luna-auth/logout rule, got %#v", logoutMatch)
	}

	// 2.5 RequestRedirect 非根路径路由也须生成合法的 callback/logout 规则（附带兜底 RequestRedirect 以满足 Gateway API CEL 校验）。
	redirectSpec := ssoSpec
	redirectSpec.RequestRedirect = `{"scheme":"https","statusCode":301}`
	redirectObj, err := httpRouteObjectWithExtraFilters(redirectSpec, []gatewayv1.HTTPRouteFilter{{
		Type: gatewayv1.HTTPRouteFilterExtensionRef,
		ExtensionRef: &gatewayv1.LocalObjectReference{
			Group: traefikMiddlewareGroup,
			Kind:  traefikMiddlewareKind,
			Name:  gatewayv1.ObjectName(authName),
		},
	}})
	if err != nil {
		t.Fatalf("httpRouteObjectWithExtraFilters(redirect) error = %v", err)
	}
	if len(redirectObj.Spec.Rules) != 3 ||
		len(redirectObj.Spec.Rules[1].Filters) != 2 || redirectObj.Spec.Rules[1].Filters[1].Type != gatewayv1.HTTPRouteFilterRequestRedirect ||
		len(redirectObj.Spec.Rules[2].Filters) != 2 || redirectObj.Spec.Rules[2].Filters[1].Type != gatewayv1.HTTPRouteFilterRequestRedirect {
		t.Fatalf("expected redirect built-in auth rules to include fallback RequestRedirect filter, got %#v", redirectObj.Spec.Rules)
	}

	// 3. 拒绝含凭据或非法 scheme 的 ForwardAuthURL。
	badSpec := ssoSpec
	badSpec.Auth.ForwardAuthURL = "https://user:pass@devops.example.com/api/v1/gateway/forward-auth?routeId=gwr_fa"
	if err := client.ApplyHTTPRoute(ctx, badSpec); err == nil || !strings.Contains(err.Error(), "embedded credentials") {
		t.Fatalf("expected error for embedded credentials in ForwardAuthURL, got %v", err)
	}

	// 4. 切换为 external_oidc（非根路径 /app）：包含 addAuthCookiesToResponse、authResponseHeaders 与 3 条内置 Exact 规则。
	oidcSpec := bearerSpec
	oidcSpec.Path = "/app"
	oidcSpec.Auth.Mode = GatewayAuthModeExternalOIDC
	oidcSpec.Auth.PassUserHeaders = true
	if err := client.ApplyHTTPRoute(ctx, oidcSpec); err != nil {
		t.Fatalf("ApplyHTTPRoute(external_oidc) error = %v", err)
	}
	mw, err = dynamicClient.Resource(traefikMiddlewareGVR).Namespace("ns-demo").Get(ctx, authName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected external_oidc Middleware: %v", err)
	}
	fa = mw.Object["spec"].(map[string]any)["forwardAuth"].(map[string]any)
	cookies, _ = fa["addAuthCookiesToResponse"].([]any)
	if len(cookies) != 2 || cookies[0] != gatewayHostSSOCookieName || cookies[1] != gatewaySSOCookieName {
		t.Fatalf("expected external_oidc addAuthCookiesToResponse=[%s %s], got %#v", gatewayHostSSOCookieName, gatewaySSOCookieName, cookies)
	}
	respHeaders, _ = fa["authResponseHeaders"].([]any)
	if len(respHeaders) != 5 {
		t.Fatalf("expected 5 authResponseHeaders for external_oidc, got %#v", respHeaders)
	}
	oidcRouteObj, err := httpRouteObjectWithExtraFilters(oidcSpec, []gatewayv1.HTTPRouteFilter{{
		Type: gatewayv1.HTTPRouteFilterExtensionRef,
		ExtensionRef: &gatewayv1.LocalObjectReference{
			Group: traefikMiddlewareGroup,
			Kind:  traefikMiddlewareKind,
			Name:  gatewayv1.ObjectName(authName),
		},
	}})
	if err != nil {
		t.Fatalf("httpRouteObjectWithExtraFilters(external_oidc) error = %v", err)
	}
	if len(oidcRouteObj.Spec.Rules) != 4 {
		t.Fatalf("expected 4 HTTPRoute rules for non-root external_oidc route, got %d", len(oidcRouteObj.Spec.Rules))
	}
	gotBuiltIn := make([]string, 0, 3)
	for _, r := range oidcRouteObj.Spec.Rules[1:] {
		m := r.Matches[0].Path
		if m == nil || m.Type == nil || *m.Type != gatewayv1.PathMatchExact || m.Value == nil {
			t.Fatalf("expected Exact built-in path match, got %#v", m)
		}
		gotBuiltIn = append(gotBuiltIn, *m.Value)
	}
	if gotBuiltIn[0] != "/.luna-auth/login" || gotBuiltIn[1] != "/.luna-auth/logout" || gotBuiltIn[2] != "/.luna-auth/oidc/callback" {
		t.Fatalf("unexpected external_oidc built-in paths: %#v", gotBuiltIn)
	}
}

func TestApplyHTTPRouteWithRegularExpressionPathAndTraefikRateLimit(t *testing.T) {
	ctx := context.Background()
	client, _, dynamicClient := newGatewayAuthTestClient(t)

	spec := HTTPRouteSpec{
		Name:                   "gwr-regex-rl",
		Namespace:              "ns-demo",
		ProjectID:              "prj_1",
		ApplicationID:          "app_1",
		DeploymentTargetID:     "tgt_1",
		RouteID:                "gwr_regex_rl",
		Host:                   "api.example.com",
		Path:                   "^/api/v[0-9]+/.*",
		PathMatchType:          "RegularExpression",
		ParentGatewayName:      "luna-gateway",
		ParentGatewayNamespace: "kube-system",
		ServiceName:            "svc-api",
		ServicePort:            8080,
		RateLimit: &GatewayRateLimitSpec{
			GatewayClassName: "traefik",
			Average:          100,
			Burst:            200,
			Period:           "1m",
		},
		Auth: GatewayAuthSpec{
			GatewayClassName: "traefik",
			Mode:             GatewayAuthModePlatformSSO,
			ForwardAuthURL:   "https://devops.example.com/api/v1/gateway/forward-auth?routeId=gwr_regex_rl",
		},
	}

	if err := client.ApplyHTTPRoute(ctx, spec); err != nil {
		t.Fatalf("ApplyHTTPRoute(regex + rateLimit) error = %v", err)
	}

	// 验证 Traefik RateLimit Middleware 创建正确
	rlName := gatewayRateLimitResourceName(spec.Name)
	mw, err := dynamicClient.Resource(traefikMiddlewareGVR).Namespace("ns-demo").Get(ctx, rlName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected rateLimit Middleware %s: %v", rlName, err)
	}
	rlSpec, _ := mw.Object["spec"].(map[string]any)["rateLimit"].(map[string]any)
	if rlSpec["average"] != int64(100) || rlSpec["burst"] != int64(200) || rlSpec["period"] != "1m" {
		t.Fatalf("unexpected rateLimit spec: %#v", rlSpec)
	}

	// 验证 HTTPRoute 保留 RegularExpression 路径且未误加前导 /，且同时生成 /.luna-auth/callback Exact 规则
	routeObj, err := httpRouteObjectWithExtraFilters(spec, []gatewayv1.HTTPRouteFilter{
		{
			Type: gatewayv1.HTTPRouteFilterExtensionRef,
			ExtensionRef: &gatewayv1.LocalObjectReference{
				Group: traefikMiddlewareGroup,
				Kind:  traefikMiddlewareKind,
				Name:  gatewayv1.ObjectName(rlName),
			},
		},
		{
			Type: gatewayv1.HTTPRouteFilterExtensionRef,
			ExtensionRef: &gatewayv1.LocalObjectReference{
				Group: traefikMiddlewareGroup,
				Kind:  traefikMiddlewareKind,
				Name:  gatewayv1.ObjectName(gatewayAuthResourceName(spec.Name)),
			},
		},
	})
	if err != nil {
		t.Fatalf("httpRouteObjectWithExtraFilters error = %v", err)
	}
	primaryPath := routeObj.Spec.Rules[0].Matches[0].Path
	if primaryPath == nil || primaryPath.Type == nil || *primaryPath.Type != gatewayv1.PathMatchRegularExpression {
		t.Fatalf("expected PathMatchRegularExpression, got %#v", primaryPath)
	}
	if primaryPath.Value == nil || *primaryPath.Value != "^/api/v[0-9]+/.*" {
		t.Fatalf("regex path must not be prefixed with /, got %#v", primaryPath.Value)
	}
	if len(routeObj.Spec.Rules) != 3 ||
		*routeObj.Spec.Rules[1].Matches[0].Path.Value != "/.luna-auth/callback" ||
		*routeObj.Spec.Rules[2].Matches[0].Path.Value != "/.luna-auth/logout" {
		t.Fatalf("expected built-in /.luna-auth/callback and /.luna-auth/logout rules for RegularExpression SSO route, got %d rules", len(routeObj.Spec.Rules))
	}

	// 关闭限流 -> 自动清理 RateLimit Middleware
	spec.RateLimit = nil
	if err := client.ApplyHTTPRoute(ctx, spec); err != nil {
		t.Fatalf("ApplyHTTPRoute(disable rateLimit) error = %v", err)
	}
	if _, err := dynamicClient.Resource(traefikMiddlewareGVR).Namespace("ns-demo").Get(ctx, rlName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("expected rateLimit Middleware to be deleted when disabled, got err=%v", err)
	}
}
