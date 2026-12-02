package security

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type publicRedirectContextKey struct{}

type originScopedTransport struct {
	primary http.RoundTripper
	public  http.RoundTripper
}

func (t originScopedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.public != nil && req.Context().Value(publicRedirectContextKey{}) == true {
		return t.public.RoundTrip(req)
	}
	return t.primary.RoundTrip(req)
}

func (t originScopedTransport) CloseIdleConnections() {
	type idleCloser interface{ CloseIdleConnections() }
	if closer, ok := t.primary.(idleCloser); ok {
		closer.CloseIdleConnections()
	}
	if closer, ok := t.public.(idleCloser); ok {
		closer.CloseIdleConnections()
	}
}

// NewOriginScopedHTTPClient returns an HTTP client bound to policy that blocks
// HTTPS-to-HTTP downgrades, strips Authorization headers on cross-origin
// redirects, and downgrades private-network access to public-only egress after
// crossing origins.
func NewOriginScopedHTTPClient(policy EgressPolicy, timeout time.Duration) *http.Client {
	client := NewHTTPClient(policy, timeout)
	if policy.AllowPrivateNetwork {
		publicPolicy := policy
		publicPolicy.AllowPrivateNetwork = false
		publicPolicy.ApplyIPFilterToNames = true
		publicClient := NewHTTPClient(publicPolicy, timeout)
		client.Transport = originScopedTransport{primary: client.Transport, public: publicClient.Transport}
	}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("stopped after 5 redirects")
		}
		if req.URL.User != nil {
			return ErrInvalidURL
		}
		initial := via[0].URL
		sawHTTPS := false
		crossedOrigin := !sameURLOrigin(initial, req.URL)
		for _, prev := range via {
			if strings.EqualFold(prev.URL.Scheme, "https") {
				sawHTTPS = true
			}
			if !sameURLOrigin(initial, prev.URL) {
				crossedOrigin = true
			}
		}
		if sawHTTPS && !strings.EqualFold(req.URL.Scheme, "https") {
			return errors.New("refusing https to http redirect")
		}
		if _, err := policy.ValidateURL(req.URL.String()); err != nil {
			return err
		}
		if crossedOrigin {
			req.Header.Del("Authorization")
			if policy.AllowPrivateNetwork {
				publicPolicy := policy
				publicPolicy.AllowPrivateNetwork = false
				publicPolicy.ApplyIPFilterToNames = true
				if err := publicPolicy.ValidateProxyTarget(req.Context(), req.URL); err != nil {
					return err
				}
				*req = *req.WithContext(context.WithValue(req.Context(), publicRedirectContextKey{}, true))
			}
		}
		return nil
	}
	return client
}

func sameURLOrigin(left, right *url.URL) bool {
	if left == nil || right == nil {
		return false
	}
	return strings.EqualFold(left.Scheme, right.Scheme) && strings.EqualFold(effectiveHostPort(left), effectiveHostPort(right))
}

func effectiveHostPort(u *url.URL) string {
	if u == nil {
		return ""
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	port := u.Port()
	if port == "" {
		switch strings.ToLower(u.Scheme) {
		case "https":
			port = "443"
		case "http":
			port = "80"
		}
	}
	if port == "" {
		return host
	}
	return host + ":" + port
}
