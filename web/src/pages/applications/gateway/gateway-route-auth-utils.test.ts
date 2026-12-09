import { describe, expect, it } from 'vitest'
import {
  buildGatewayExternalOidcCallbackUrl,
  DEFAULT_GATEWAY_OIDC_SCOPES,
  parseGatewayOidcScopesText,
  validateGatewayOidcIssuerUrl,
  validateGatewayOidcScopesText,
} from './gateway-route-auth-utils'

describe('gateway external OIDC auth utils', () => {
  it('parses and normalizes OIDC scopes with openid always included', () => {
    expect(parseGatewayOidcScopesText('')).toEqual(DEFAULT_GATEWAY_OIDC_SCOPES)
    expect(parseGatewayOidcScopesText('profile email')).toEqual(['openid', 'profile', 'email'])
    expect(parseGatewayOidcScopesText('openid, email, profile, email')).toEqual(['openid', 'email', 'profile'])
  })

  it('validates OIDC scopes limits and characters', () => {
    expect(validateGatewayOidcScopesText('')).toBe(true)
    expect(validateGatewayOidcScopesText('openid profile email')).toBe(true)
    expect(validateGatewayOidcScopesText('bad"scope')).toBe(false)
    expect(validateGatewayOidcScopesText(Array.from({ length: 17 }, (_, i) => `s${i}`).join(' '))).toBe(false)
  })

  it('validates OIDC issuer URLs strictly', () => {
    expect(validateGatewayOidcIssuerUrl('https://idp.example.com/realms/main')).toBe(true)
    expect(validateGatewayOidcIssuerUrl('http://idp.example.com')).toBe(true)
    expect(validateGatewayOidcIssuerUrl('ftp://idp.example.com')).toBe(false)
    expect(validateGatewayOidcIssuerUrl('https://user:pass@idp.example.com')).toBe(false)
    expect(validateGatewayOidcIssuerUrl('https://idp.example.com?foo=bar')).toBe(false)
    expect(validateGatewayOidcIssuerUrl('https://idp.example.com#frag')).toBe(false)
    expect(validateGatewayOidcIssuerUrl('')).toBe(false)
  })

  it('builds OIDC callback URL from host, suffix, placeholder, tlsMode, and cluster scheme', () => {
    expect(buildGatewayExternalOidcCallbackUrl('app.example.com', 'apps.dev', 'fallback.apps.dev', 'http-challenge'))
      .toBe('https://app.example.com/.luna-auth/oidc/callback')
    expect(buildGatewayExternalOidcCallbackUrl('my-app', 'apps.dev', 'fallback.apps.dev', 'http-only', 'http'))
      .toBe('http://my-app.apps.dev/.luna-auth/oidc/callback')
    expect(buildGatewayExternalOidcCallbackUrl('my-app', 'apps.dev', 'fallback.apps.dev', 'http-only', 'https'))
      .toBe('https://my-app.apps.dev/.luna-auth/oidc/callback')
    expect(buildGatewayExternalOidcCallbackUrl('', 'apps.dev', 'fallback.apps.dev', 'external'))
      .toBe('https://fallback.apps.dev/.luna-auth/oidc/callback')
    expect(buildGatewayExternalOidcCallbackUrl('', '', '', 'http-challenge'))
      .toBe('https://<host>/.luna-auth/oidc/callback')
    expect(buildGatewayExternalOidcCallbackUrl('app.example.com', '', '', 'http-challenge', 'https', 8443))
      .toBe('https://app.example.com:8443/.luna-auth/oidc/callback')
    expect(buildGatewayExternalOidcCallbackUrl('app.example.com', '', '', 'http-challenge', 'https', 443))
      .toBe('https://app.example.com/.luna-auth/oidc/callback')
    expect(buildGatewayExternalOidcCallbackUrl('app.example.com', '', '', 'http-only', 'http', 8080))
      .toBe('http://app.example.com:8080/.luna-auth/oidc/callback')
    expect(buildGatewayExternalOidcCallbackUrl('app.example.com', '', '', 'http-only', 'http', 80))
      .toBe('http://app.example.com/.luna-auth/oidc/callback')
    // Default http:80 cluster with TLS route must normalize to HTTPS 443 (never :80)
    expect(buildGatewayExternalOidcCallbackUrl('app.example.com', '', '', 'http-challenge', 'http', 80))
      .toBe('https://app.example.com/.luna-auth/oidc/callback')
    expect(buildGatewayExternalOidcCallbackUrl('app.example.com', '', '', 'external', 'http', 80))
      .toBe('https://app.example.com/.luna-auth/oidc/callback')
    // Host already containing a port must not append a duplicate port
    expect(buildGatewayExternalOidcCallbackUrl('app.example.com:8443', '', '', 'http-challenge', 'https', 8443))
      .toBe('https://app.example.com:8443/.luna-auth/oidc/callback')
  })
})
