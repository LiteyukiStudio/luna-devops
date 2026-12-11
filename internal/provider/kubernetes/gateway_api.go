package kubernetes

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

var (
	gatewayGVR      = schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "gateways"}
	gatewayClassGVR = schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "gatewayclasses"}
	httpRouteGVR    = schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "httproutes"}
)

type GatewaySpec struct {
	Name               string
	Namespace          string
	GatewayClassName   string
	ExternalTLSMode    string
	HTTPListenerName   string
	HTTPSListenerName  string
	TLSSecretName      string
	TLSSecretNamespace string
	ProjectID          string
	TLSSecretRefs      []GatewayTLSSecretRef
	HTTPListenerPort   int32
	HTTPSListenerPort  int32
}

type GatewayTLSSecretRef struct {
	Name      string
	Namespace string
}

type GatewayRateLimitSpec struct {
	GatewayClassName string
	Period           string
	Average          int64
	Burst            int64
}

type HTTPRouteSpec struct {
	RequestHeaders         map[string]string
	ResponseHeaders        map[string]string
	RateLimit              *GatewayRateLimitSpec
	Name                   string
	Namespace              string
	ProjectID              string
	ApplicationID          string
	DeploymentTargetID     string
	RouteID                string
	Host                   string
	Path                   string
	PathMatchType          string
	ParentGatewayName      string
	ParentGatewayNamespace string
	SectionName            string
	ServiceName            string
	URLRewrite             string
	RequestRedirect        string
	Auth                   GatewayAuthSpec
	ServicePort            int32
	BackendWeight          int32
}

type HTTPRouteStatusSnapshot struct {
	Summary    string
	Conditions []RouteConditionSnapshot
}

type RouteConditionSnapshot struct {
	Type               string
	Status             string
	Reason             string
	Message            string
	ObservedGeneration int64
}

func (c *Client) DetectGatewayAPISupport(ctx context.Context) error {
	if c.dynamic == nil {
		return fmt.Errorf("Gateway API dynamic client is not configured")
	}
	if _, err := c.dynamic.Resource(gatewayClassGVR).List(ctx, metav1.ListOptions{Limit: 1}); err != nil {
		if apierrors.IsNotFound(err) {
			return fmt.Errorf("Gateway API CRDs are not installed: install gateway.networking.k8s.io/v1 GatewayClass, Gateway and HTTPRoute before enabling access routes")
		}
		return err
	}
	return nil
}

func (c *Client) EnsureGateway(ctx context.Context, spec GatewaySpec) error {
	if err := validateGatewayAPISpec(spec); err != nil {
		return err
	}
	if err := c.DetectGatewayAPISupport(ctx); err != nil {
		return err
	}
	gateway := gatewayObject(spec)
	return c.applyGatewayObject(ctx, gateway)
}

func (c *Client) ApplyHTTPRoute(ctx context.Context, spec HTTPRouteSpec) error {
	if err := validateHTTPRouteSpec(spec); err != nil {
		return err
	}
	if err := c.DetectGatewayAPISupport(ctx); err != nil {
		return err
	}
	authSpec := spec.Auth
	authMode := NormalizeGatewayAuthMode(authSpec.Mode)
	var leadingFilters []gatewayv1.HTTPRouteFilter
	rateLimitClass := strings.TrimSpace(authSpec.GatewayClassName)
	if spec.RateLimit != nil && strings.TrimSpace(spec.RateLimit.GatewayClassName) != "" {
		rateLimitClass = strings.TrimSpace(spec.RateLimit.GatewayClassName)
	}
	if spec.RateLimit != nil && spec.RateLimit.Average > 0 {
		rlFilter, err := c.applyGatewayRateLimitMiddleware(ctx, spec, rateLimitClass)
		if err != nil {
			return err
		}
		leadingFilters = append(leadingFilters, rlFilter)
	}
	if authMode != GatewayAuthModeNone {
		adapter, ok := ResolveGatewayAuthAdapter(authSpec.GatewayClassName)
		if !ok {
			return fmt.Errorf("gateway auth is not supported for GatewayClass %q", strings.TrimSpace(authSpec.GatewayClassName))
		}
		if strings.TrimSpace(authSpec.Namespace) == "" {
			authSpec.Namespace = spec.Namespace
		}
		if strings.TrimSpace(authSpec.RouteName) == "" {
			authSpec.RouteName = spec.Name
		}
		if strings.TrimSpace(authSpec.RouteID) == "" {
			authSpec.RouteID = spec.RouteID
		}
		if strings.TrimSpace(authSpec.ProjectID) == "" {
			authSpec.ProjectID = spec.ProjectID
		}
		if strings.TrimSpace(authSpec.ApplicationID) == "" {
			authSpec.ApplicationID = spec.ApplicationID
		}
		if strings.TrimSpace(authSpec.DeploymentTargetID) == "" {
			authSpec.DeploymentTargetID = spec.DeploymentTargetID
		}
		if strings.TrimSpace(authSpec.ServiceName) == "" {
			authSpec.ServiceName = spec.ServiceName
		}
		authFilters, err := adapter.Apply(ctx, c, authSpec)
		if err != nil {
			return err
		}
		leadingFilters = append(leadingFilters, authFilters...)
	}
	route, err := httpRouteObjectWithExtraFilters(spec, leadingFilters)
	if err != nil {
		return err
	}
	if err := c.applyHTTPRouteObject(ctx, route); err != nil {
		return err
	}
	if authMode == GatewayAuthModeNone {
		if err := c.cleanupGatewayAuthOnly(ctx, authSpec.GatewayClassName, spec.Namespace, spec.Name, spec.RouteID); err != nil {
			return err
		}
	}
	if spec.RateLimit == nil || spec.RateLimit.Average <= 0 {
		if err := c.CleanupGatewayRateLimit(ctx, rateLimitClass, spec.Namespace, spec.Name, spec.RouteID); err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) DeleteHTTPRoute(ctx context.Context, namespace, name string) error {
	if c.dynamic == nil {
		return fmt.Errorf("Gateway API dynamic client is not configured")
	}
	namespace = strings.TrimSpace(namespace)
	name = strings.TrimSpace(name)
	if namespace == "" || name == "" {
		return fmt.Errorf("HTTPRoute namespace and name are required")
	}
	err := c.dynamic.Resource(httpRouteGVR).Namespace(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}

func (c *Client) GetHTTPRouteStatus(ctx context.Context, namespace, name string) (HTTPRouteStatusSnapshot, error) {
	if c.dynamic == nil {
		return HTTPRouteStatusSnapshot{}, fmt.Errorf("Gateway API dynamic client is not configured")
	}
	item, err := c.dynamic.Resource(httpRouteGVR).Namespace(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return HTTPRouteStatusSnapshot{}, err
	}
	conditions := routeConditionsFromUnstructured(item)
	return HTTPRouteStatusSnapshot{Summary: httpRouteSummary(conditions), Conditions: conditions}, nil
}

func gatewayObject(spec GatewaySpec) *gatewayv1.Gateway {
	from := gatewayv1.NamespacesFromAll
	httpListenerName := gatewayv1.SectionName(firstNonEmpty(spec.HTTPListenerName, "web"))
	httpListenerPort := spec.HTTPListenerPort
	if httpListenerPort <= 0 {
		httpListenerPort = 8080
	}
	httpsListenerName := gatewayv1.SectionName(firstNonEmpty(spec.HTTPSListenerName, "websecure"))
	httpsListenerPort := spec.HTTPSListenerPort
	if httpsListenerPort <= 0 {
		httpsListenerPort = 8443
	}
	listeners := []gatewayv1.Listener{{
		Name:     httpListenerName,
		Port:     gatewayv1.PortNumber(httpListenerPort),
		Protocol: gatewayv1.HTTPProtocolType,
		AllowedRoutes: &gatewayv1.AllowedRoutes{
			Namespaces: &gatewayv1.RouteNamespaces{From: &from},
		},
	}}
	if string(httpsListenerName) != string(httpListenerName) || httpsListenerPort != httpListenerPort {
		listener := gatewayv1.Listener{
			Name:     httpsListenerName,
			Port:     gatewayv1.PortNumber(httpsListenerPort),
			Protocol: gatewayv1.HTTPSProtocolType,
			AllowedRoutes: &gatewayv1.AllowedRoutes{
				Namespaces: &gatewayv1.RouteNamespaces{From: &from},
			},
		}
		if refs := gatewayTLSSecretRefs(spec); strings.TrimSpace(spec.ExternalTLSMode) == "gateway" && len(refs) > 0 {
			mode := gatewayv1.TLSModeTerminate
			listener.TLS = &gatewayv1.ListenerTLSConfig{
				Mode:            &mode,
				CertificateRefs: refs,
			}
		}
		listeners = append(listeners, listener)
	}
	return &gatewayv1.Gateway{
		TypeMeta: metav1.TypeMeta{APIVersion: gatewayv1.GroupVersion.String(), Kind: "Gateway"},
		ObjectMeta: metav1.ObjectMeta{
			Name:      spec.Name,
			Namespace: spec.Namespace,
			Labels:    gatewayLabelsForSpec(spec.ProjectID, "", "", "", ""),
		},
		Spec: gatewayv1.GatewaySpec{
			GatewayClassName: gatewayv1.ObjectName(spec.GatewayClassName),
			Listeners:        listeners,
		},
	}
}

func gatewayTLSSecretRefs(spec GatewaySpec) []gatewayv1.SecretObjectReference {
	seen := map[string]bool{}
	refs := make([]gatewayv1.SecretObjectReference, 0, len(spec.TLSSecretRefs)+1)
	appendRef := func(name string, namespace string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		namespace = strings.TrimSpace(namespace)
		key := namespace + "/" + name
		if seen[key] {
			return
		}
		seen[key] = true
		ref := gatewayv1.SecretObjectReference{Name: gatewayv1.ObjectName(name)}
		if namespace != "" && namespace != spec.Namespace {
			value := gatewayv1.Namespace(namespace)
			ref.Namespace = &value
		}
		refs = append(refs, ref)
	}
	appendRef(spec.TLSSecretName, spec.TLSSecretNamespace)
	for _, ref := range spec.TLSSecretRefs {
		appendRef(ref.Name, ref.Namespace)
	}
	return refs
}

func httpRouteObject(spec HTTPRouteSpec) (*gatewayv1.HTTPRoute, error) {
	return httpRouteObjectWithExtraFilters(spec, nil)
}

func httpRouteObjectWithExtraFilters(spec HTTPRouteSpec, leadingFilters []gatewayv1.HTTPRouteFilter) (*gatewayv1.HTTPRoute, error) {
	pathType := gatewayv1.PathMatchPathPrefix
	switch strings.TrimSpace(spec.PathMatchType) {
	case "Exact":
		pathType = gatewayv1.PathMatchExact
	case "RegularExpression":
		pathType = gatewayv1.PathMatchRegularExpression
	}
	var path string
	if pathType == gatewayv1.PathMatchRegularExpression {
		path = strings.TrimSpace(spec.Path)
		if path == "" {
			path = "^/.*"
		}
	} else {
		path = normalizedGatewayPath(spec.Path)
	}
	parentNamespace := gatewayv1.Namespace(spec.ParentGatewayNamespace)
	parent := gatewayv1.ParentReference{
		Name:      gatewayv1.ObjectName(spec.ParentGatewayName),
		Namespace: &parentNamespace,
	}
	if sectionName := strings.TrimSpace(spec.SectionName); sectionName != "" {
		value := gatewayv1.SectionName(sectionName)
		parent.SectionName = &value
	}
	filters, err := httpRouteFilters(spec)
	if err != nil {
		return nil, err
	}
	if len(leadingFilters) > 0 {
		combined := make([]gatewayv1.HTTPRouteFilter, 0, len(leadingFilters)+len(filters))
		combined = append(combined, leadingFilters...)
		combined = append(combined, filters...)
		filters = combined
	}
	rule := gatewayv1.HTTPRouteRule{
		Matches: []gatewayv1.HTTPRouteMatch{{
			Path: &gatewayv1.HTTPPathMatch{Type: &pathType, Value: &path},
		}},
		Filters: filters,
	}
	if strings.TrimSpace(spec.RequestRedirect) == "" {
		weight := int32(1)
		if spec.BackendWeight > 0 {
			weight = spec.BackendWeight
		}
		rule.BackendRefs = []gatewayv1.HTTPBackendRef{{
			BackendRef: gatewayv1.BackendRef{
				BackendObjectReference: gatewayv1.BackendObjectReference{
					Name: gatewayv1.ObjectName(spec.ServiceName),
					Port: ptr(gatewayv1.PortNumber(spec.ServicePort)),
				},
				Weight: &weight,
			},
		}}
	}
	rules := []gatewayv1.HTTPRouteRule{rule}
	var builtInAuthPaths []string
	switch NormalizeGatewayAuthMode(spec.Auth.Mode) {
	case GatewayAuthModePlatformSSO:
		builtInAuthPaths = []string{"/.luna-auth/callback", "/.luna-auth/logout"}
	case GatewayAuthModeExternalOIDC:
		builtInAuthPaths = []string{"/.luna-auth/login", "/.luna-auth/logout", "/.luna-auth/oidc/callback"}
	}
	if len(builtInAuthPaths) > 0 &&
		len(leadingFilters) > 0 &&
		(path != "/" || pathType == gatewayv1.PathMatchExact || pathType == gatewayv1.PathMatchRegularExpression) {
		exactType := gatewayv1.PathMatchExact
		callbackFilters := append([]gatewayv1.HTTPRouteFilter(nil), leadingFilters...)
		callbackBackends := append([]gatewayv1.HTTPBackendRef(nil), rule.BackendRefs...)
		if len(callbackBackends) == 0 {
			// RequestRedirect 路由无 BackendRefs；追加兜底 RequestRedirect 以满足 Gateway API CEL 校验并确保 Traefik 先执行 ForwardAuth。
			callbackFilters = append(callbackFilters, gatewayv1.HTTPRouteFilter{
				Type: gatewayv1.HTTPRouteFilterRequestRedirect,
				RequestRedirect: &gatewayv1.HTTPRequestRedirectFilter{
					Path: &gatewayv1.HTTPPathModifier{
						Type:            gatewayv1.FullPathHTTPPathModifier,
						ReplaceFullPath: ptr("/"),
					},
					StatusCode: ptr(302),
				},
			})
		}
		for _, authPath := range builtInAuthPaths {
			if path == authPath {
				continue
			}
			authPathCopy := authPath
			rules = append(rules, gatewayv1.HTTPRouteRule{
				Matches: []gatewayv1.HTTPRouteMatch{{
					Path: &gatewayv1.HTTPPathMatch{Type: &exactType, Value: &authPathCopy},
				}},
				Filters:     append([]gatewayv1.HTTPRouteFilter(nil), callbackFilters...),
				BackendRefs: append([]gatewayv1.HTTPBackendRef(nil), callbackBackends...),
			})
		}
	}
	return &gatewayv1.HTTPRoute{
		TypeMeta: metav1.TypeMeta{APIVersion: gatewayv1.GroupVersion.String(), Kind: "HTTPRoute"},
		ObjectMeta: metav1.ObjectMeta{
			Name:      spec.Name,
			Namespace: spec.Namespace,
			Labels:    gatewayLabelsForSpec(spec.ProjectID, spec.ApplicationID, spec.DeploymentTargetID, spec.RouteID, spec.ServiceName),
		},
		Spec: gatewayv1.HTTPRouteSpec{
			CommonRouteSpec: gatewayv1.CommonRouteSpec{ParentRefs: []gatewayv1.ParentReference{parent}},
			Hostnames:       []gatewayv1.Hostname{gatewayv1.Hostname(spec.Host)},
			Rules:           rules,
		},
	}, nil
}

func normalizedGatewayPath(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "/"
	}
	if !strings.HasPrefix(value, "/") {
		return "/" + value
	}
	return value
}

func httpRouteFilters(spec HTTPRouteSpec) ([]gatewayv1.HTTPRouteFilter, error) {
	filters := []gatewayv1.HTTPRouteFilter{}
	if len(spec.RequestHeaders) > 0 {
		filters = append(filters, gatewayv1.HTTPRouteFilter{
			Type:                  gatewayv1.HTTPRouteFilterRequestHeaderModifier,
			RequestHeaderModifier: &gatewayv1.HTTPHeaderFilter{Set: httpHeaders(spec.RequestHeaders)},
		})
	}
	if len(spec.ResponseHeaders) > 0 {
		filters = append(filters, gatewayv1.HTTPRouteFilter{
			Type:                   gatewayv1.HTTPRouteFilterResponseHeaderModifier,
			ResponseHeaderModifier: &gatewayv1.HTTPHeaderFilter{Set: httpHeaders(spec.ResponseHeaders)},
		})
	}
	if strings.TrimSpace(spec.URLRewrite) != "" && strings.TrimSpace(spec.RequestRedirect) != "" {
		return nil, fmt.Errorf("URLRewrite and RequestRedirect cannot be used together")
	}
	if strings.TrimSpace(spec.URLRewrite) != "" {
		rewrite, err := parseURLRewriteFilter(spec.URLRewrite)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(spec.PathMatchType) != "" && strings.TrimSpace(spec.PathMatchType) != "PathPrefix" &&
			rewrite.Path != nil && rewrite.Path.Type == gatewayv1.PrefixMatchHTTPPathModifier {
			return nil, fmt.Errorf("URLRewrite replacePrefixMatch is only allowed with PathPrefix pathMatchType")
		}
		filters = append(filters, gatewayv1.HTTPRouteFilter{Type: gatewayv1.HTTPRouteFilterURLRewrite, URLRewrite: rewrite})
	}
	if strings.TrimSpace(spec.RequestRedirect) != "" {
		redirect, err := parseRequestRedirectFilter(spec.RequestRedirect)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(spec.PathMatchType) != "" && strings.TrimSpace(spec.PathMatchType) != "PathPrefix" &&
			redirect.Path != nil && redirect.Path.Type == gatewayv1.PrefixMatchHTTPPathModifier {
			return nil, fmt.Errorf("RequestRedirect replacePrefixMatch is only allowed with PathPrefix pathMatchType")
		}
		filters = append(filters, gatewayv1.HTTPRouteFilter{Type: gatewayv1.HTTPRouteFilterRequestRedirect, RequestRedirect: redirect})
	}
	return filters, nil
}

func parseURLRewriteFilter(value string) (*gatewayv1.HTTPURLRewriteFilter, error) {
	raw := map[string]any{}
	if err := json.Unmarshal([]byte(value), &raw); err != nil {
		return nil, err
	}
	filter := &gatewayv1.HTTPURLRewriteFilter{}
	if hostname := stringValue(raw, "hostname", "host"); hostname != "" {
		value := gatewayv1.PreciseHostname(hostname)
		filter.Hostname = &value
	}
	if replacement := stringValue(raw, "replacePrefixMatch"); replacement != "" {
		filter.Path = &gatewayv1.HTTPPathModifier{Type: gatewayv1.PrefixMatchHTTPPathModifier, ReplacePrefixMatch: &replacement}
	}
	if replacement := stringValue(raw, "replaceFullPath"); replacement != "" {
		filter.Path = &gatewayv1.HTTPPathModifier{Type: gatewayv1.FullPathHTTPPathModifier, ReplaceFullPath: &replacement}
	}
	return filter, nil
}

func parseRequestRedirectFilter(value string) (*gatewayv1.HTTPRequestRedirectFilter, error) {
	raw := map[string]any{}
	if err := json.Unmarshal([]byte(value), &raw); err != nil {
		return nil, err
	}
	filter := &gatewayv1.HTTPRequestRedirectFilter{}
	if scheme := stringValue(raw, "scheme"); scheme != "" {
		filter.Scheme = &scheme
	}
	if hostname := stringValue(raw, "hostname", "host"); hostname != "" {
		value := gatewayv1.PreciseHostname(hostname)
		filter.Hostname = &value
	}
	if statusCode := intValue(raw, "statusCode"); statusCode > 0 {
		filter.StatusCode = &statusCode
	}
	if replacement := stringValue(raw, "replacePrefixMatch"); replacement != "" {
		filter.Path = &gatewayv1.HTTPPathModifier{Type: gatewayv1.PrefixMatchHTTPPathModifier, ReplacePrefixMatch: &replacement}
	}
	if replacement := stringValue(raw, "replaceFullPath"); replacement != "" {
		filter.Path = &gatewayv1.HTTPPathModifier{Type: gatewayv1.FullPathHTTPPathModifier, ReplaceFullPath: &replacement}
	}
	return filter, nil
}

func (c *Client) applyGatewayObject(ctx context.Context, item *gatewayv1.Gateway) error {
	unstructuredItem, err := toUnstructured(item)
	if err != nil {
		return err
	}
	resource := c.dynamic.Resource(gatewayGVR).Namespace(item.Namespace)
	existing, err := resource.Get(ctx, item.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = resource.Create(ctx, unstructuredItem, metav1.CreateOptions{})
		return err
	}
	if err != nil {
		return err
	}
	mergeGatewayListenerCertificateRefs(unstructuredItem, existing)
	unstructuredItem.SetResourceVersion(existing.GetResourceVersion())
	_, err = resource.Update(ctx, unstructuredItem, metav1.UpdateOptions{})
	return err
}

func mergeGatewayListenerCertificateRefs(next *unstructured.Unstructured, existing *unstructured.Unstructured) {
	nextListeners, _, _ := unstructured.NestedSlice(next.Object, "spec", "listeners")
	existingListeners, _, _ := unstructured.NestedSlice(existing.Object, "spec", "listeners")
	if len(nextListeners) == 0 || len(existingListeners) == 0 {
		return
	}
	existingRefs := map[string][]any{}
	for _, item := range existingListeners {
		listener, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name := strings.TrimSpace(fmt.Sprint(listener["name"]))
		refs, _, _ := unstructured.NestedSlice(listener, "tls", "certificateRefs")
		if name != "" && len(refs) > 0 {
			existingRefs[name] = refs
		}
	}
	changed := false
	for index, item := range nextListeners {
		listener, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name := strings.TrimSpace(fmt.Sprint(listener["name"]))
		refs := mergeCertificateRefSlices(nestedSlice(listener, "tls", "certificateRefs"), existingRefs[name])
		if len(refs) == 0 {
			continue
		}
		tls, _ := listener["tls"].(map[string]any)
		if tls == nil {
			tls = map[string]any{"mode": string(gatewayv1.TLSModeTerminate)}
			listener["tls"] = tls
		}
		tls["certificateRefs"] = refs
		nextListeners[index] = listener
		changed = true
	}
	if changed {
		_ = unstructured.SetNestedSlice(next.Object, nextListeners, "spec", "listeners")
	}
}

// removeGatewayCertificateRef 从共享 Gateway 的所有 listener 移除指向指定 Secret 的证书引用；
// listener 不再有证书时去掉 tls 块，与 gatewayObject 在无证书时的形态一致。
func (c *Client) removeGatewayCertificateRef(ctx context.Context, gatewayNamespace, gatewayName, secretNamespace, secretName string) (bool, error) {
	gatewayNamespace = strings.TrimSpace(gatewayNamespace)
	gatewayName = strings.TrimSpace(gatewayName)
	if gatewayNamespace == "" || gatewayName == "" {
		return false, nil
	}
	resource := c.dynamic.Resource(gatewayGVR).Namespace(gatewayNamespace)
	gateway, err := resource.Get(ctx, gatewayName, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	listeners, _, _ := unstructured.NestedSlice(gateway.Object, "spec", "listeners")
	changed := false
	for index, item := range listeners {
		listener, ok := item.(map[string]any)
		if !ok {
			continue
		}
		refs := nestedSlice(listener, "tls", "certificateRefs")
		kept := make([]any, 0, len(refs))
		for _, rawRef := range refs {
			ref, ok := rawRef.(map[string]any)
			if ok && gatewayCertificateRefMatches(ref, gatewayNamespace, secretNamespace, secretName) {
				continue
			}
			kept = append(kept, rawRef)
		}
		if len(kept) == len(refs) {
			continue
		}
		changed = true
		if len(kept) == 0 {
			delete(listener, "tls")
		} else if tls, ok := listener["tls"].(map[string]any); ok {
			tls["certificateRefs"] = kept
		}
		listeners[index] = listener
	}
	if !changed {
		return false, nil
	}
	if err := unstructured.SetNestedSlice(gateway.Object, listeners, "spec", "listeners"); err != nil {
		return false, err
	}
	if _, err := resource.Update(ctx, gateway, metav1.UpdateOptions{}); err != nil {
		return false, err
	}
	return true, nil
}

func gatewayCertificateRefMatches(ref map[string]any, gatewayNamespace, secretNamespace, secretName string) bool {
	if strings.TrimSpace(fmt.Sprint(ref["name"])) != secretName {
		return false
	}
	if kind, ok := ref["kind"].(string); ok && kind != "" && kind != "Secret" {
		return false
	}
	namespace := gatewayNamespace
	if value, ok := ref["namespace"].(string); ok && strings.TrimSpace(value) != "" {
		namespace = strings.TrimSpace(value)
	}
	return namespace == strings.TrimSpace(secretNamespace)
}

func nestedSlice(values map[string]any, fields ...string) []any {
	items, _, _ := unstructured.NestedSlice(values, fields...)
	return items
}

func mergeCertificateRefSlices(primary []any, secondary []any) []any {
	seen := map[string]bool{}
	merged := make([]any, 0, len(primary)+len(secondary))
	appendRefs := func(items []any) {
		for _, item := range items {
			ref, ok := item.(map[string]any)
			if !ok {
				continue
			}
			name := strings.TrimSpace(fmt.Sprint(ref["name"]))
			if name == "" {
				continue
			}
			namespace := strings.TrimSpace(fmt.Sprint(ref["namespace"]))
			key := namespace + "/" + name
			if seen[key] {
				continue
			}
			seen[key] = true
			merged = append(merged, ref)
		}
	}
	appendRefs(primary)
	appendRefs(secondary)
	return merged
}

func (c *Client) applyHTTPRouteObject(ctx context.Context, item *gatewayv1.HTTPRoute) error {
	unstructuredItem, err := toUnstructured(item)
	if err != nil {
		return err
	}
	resource := c.dynamic.Resource(httpRouteGVR).Namespace(item.Namespace)
	existing, err := resource.Get(ctx, item.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = resource.Create(ctx, unstructuredItem, metav1.CreateOptions{})
		return err
	}
	if err != nil {
		return err
	}
	unstructuredItem.SetResourceVersion(existing.GetResourceVersion())
	_, err = resource.Update(ctx, unstructuredItem, metav1.UpdateOptions{})
	return err
}

func toUnstructured(item any) (*unstructured.Unstructured, error) {
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(item)
	if err != nil {
		return nil, err
	}
	return &unstructured.Unstructured{Object: raw}, nil
}

func gatewayLabelsForSpec(projectID, applicationID, deploymentTargetID, routeID, serviceName string) map[string]string {
	labels := baseManagedLabels(serviceName)
	setLabel(labels, ProjectIDLabel, projectID)
	setLabel(labels, ApplicationIDLabel, applicationID)
	setLabel(labels, DeploymentTargetIDLabel, deploymentTargetID)
	setLabel(labels, GatewayRouteIDLabel, routeID)
	return labels
}

func httpHeaders(values map[string]string) []gatewayv1.HTTPHeader {
	headers := make([]gatewayv1.HTTPHeader, 0, len(values))
	for key, value := range values {
		headers = append(headers, gatewayv1.HTTPHeader{Name: gatewayv1.HTTPHeaderName(key), Value: value})
	}
	return headers
}

func routeConditionsFromUnstructured(item *unstructured.Unstructured) []RouteConditionSnapshot {
	parents, _, _ := unstructured.NestedSlice(item.Object, "status", "parents")
	conditions := []RouteConditionSnapshot{}
	for _, rawParent := range parents {
		parent, ok := rawParent.(map[string]any)
		if !ok {
			continue
		}
		rawConditions, _, _ := unstructured.NestedSlice(parent, "conditions")
		for _, rawCondition := range rawConditions {
			condition, ok := rawCondition.(map[string]any)
			if !ok {
				continue
			}
			conditions = append(conditions, RouteConditionSnapshot{
				Type:               fmt.Sprint(condition["type"]),
				Status:             fmt.Sprint(condition["status"]),
				Reason:             fmt.Sprint(condition["reason"]),
				Message:            fmt.Sprint(condition["message"]),
				ObservedGeneration: int64Value(condition["observedGeneration"]),
			})
		}
	}
	return conditions
}

func httpRouteSummary(conditions []RouteConditionSnapshot) string {
	summary := "pending"
	for _, condition := range conditions {
		if condition.Type == "Accepted" && condition.Status == "True" {
			summary = "accepted"
		}
		if (condition.Type == "ResolvedRefs" || condition.Type == "Programmed" || condition.Type == "Accepted") && condition.Status == "False" {
			summary = "failed"
		}
	}
	return summary
}

func validateGatewayAPISpec(spec GatewaySpec) error {
	if strings.TrimSpace(spec.Name) == "" || strings.TrimSpace(spec.Namespace) == "" {
		return fmt.Errorf("Gateway name and namespace are required")
	}
	if strings.TrimSpace(spec.GatewayClassName) == "" {
		return fmt.Errorf("GatewayClass name is required")
	}
	if spec.HTTPListenerPort < 0 || spec.HTTPListenerPort > 65535 || spec.HTTPSListenerPort < 0 || spec.HTTPSListenerPort > 65535 {
		return fmt.Errorf("Gateway listener ports must be between 1 and 65535")
	}
	return nil
}

func validateHTTPRouteSpec(spec HTTPRouteSpec) error {
	if strings.TrimSpace(spec.Name) == "" || strings.TrimSpace(spec.Namespace) == "" {
		return fmt.Errorf("HTTPRoute name and namespace are required")
	}
	if strings.TrimSpace(spec.ParentGatewayName) == "" || strings.TrimSpace(spec.ParentGatewayNamespace) == "" {
		return fmt.Errorf("HTTPRoute parent Gateway is required")
	}
	if strings.TrimSpace(spec.Host) == "" {
		return fmt.Errorf("HTTPRoute host is required")
	}
	if strings.TrimSpace(spec.ServiceName) == "" && strings.TrimSpace(spec.RequestRedirect) == "" {
		return fmt.Errorf("HTTPRoute backend service is required")
	}
	if strings.TrimSpace(spec.RequestRedirect) == "" && (spec.ServicePort <= 0 || spec.ServicePort > 65535) {
		return fmt.Errorf("service port must be between 1 and 65535")
	}
	return nil
}

func stringValue(values map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := values[key]; ok {
			return strings.TrimSpace(fmt.Sprint(value))
		}
	}
	return ""
}

func intValue(values map[string]any, key string) int {
	switch value := values[key].(type) {
	case int:
		return value
	case int64:
		return int(value)
	case float64:
		return int(value)
	default:
		return 0
	}
}

func int64Value(value any) int64 {
	switch item := value.(type) {
	case int64:
		return item
	case int:
		return int64(item)
	case float64:
		return int64(item)
	default:
		return 0
	}
}

func ptr[T any](value T) *T {
	return &value
}
