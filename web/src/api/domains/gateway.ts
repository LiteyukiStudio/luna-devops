import type { AccessToken, AccessTokenScopeCatalog, ExternalCertTriggerResult, GatewayDomainCheckResult, GatewayRoute, GatewayRouteAuthCredential, GatewayRouteAuthCredentialInput, GatewayRouteAuthCredentialKind, GatewayRouteSSOAuthorizeResponse, GatewayRouteSSOLogoutTargetResponse, PaginatedResponse, PaginationParams, PlatformExternalCertSettings, PlatformExternalCertSettingsPayload } from '../types'
import { paginationQuery, request } from '../core'
import { selectionItems, selectionPageParams } from '../selection-page'

type GatewayRoutePayload = Omit<GatewayRoute, 'id' | 'projectId' | 'createdBy' | 'createdAt' | 'authCredentialCount' | 'certificateStatus' | 'certificateMessage' | 'certificateNotAfter' | 'certificateIssuerKind' | 'certificateIssuerName' | 'cnameName' | 'cnameTarget' | 'accessUrl' | 'routeSummary' | 'conditions' | 'deleteStatus' | 'deleteMessage' | 'deleteStartedAt' | 'deleteFinishedAt'>
interface GatewayDomainCheckParams {
  deploymentTargetId?: string
  domainSuffix?: string
  host: string
  routeId?: string
}

export const gatewayApi = {
  listGatewayRoutes: (projectId: string, applicationId?: string) => {
    const search = new URLSearchParams(paginationQuery(selectionPageParams))
    if (applicationId)
      search.set('applicationId', applicationId)
    return request<PaginatedResponse<GatewayRoute>>(`/projects/${projectId}/gateway-routes?${search.toString()}`).then(selectionItems)
  },
  createGatewayRoute: (projectId: string, payload: GatewayRoutePayload) =>
    request<GatewayRoute>(`/projects/${projectId}/gateway-routes`, { method: 'POST', body: JSON.stringify(payload) }),
  updateGatewayRoute: (projectId: string, routeId: string, payload: GatewayRoutePayload) =>
    request<GatewayRoute>(`/projects/${projectId}/gateway-routes/${routeId}`, { method: 'PUT', body: JSON.stringify(payload) }),
  deleteGatewayRoute: (projectId: string, routeId: string) =>
    request<void>(`/projects/${projectId}/gateway-routes/${routeId}`, { method: 'DELETE' }),
  listGatewayRouteAuthCredentials: (projectId: string, routeId: string, kind?: GatewayRouteAuthCredentialKind) => {
    const query = kind ? `?kind=${encodeURIComponent(kind)}` : ''
    return request<GatewayRouteAuthCredential[]>(`/projects/${projectId}/gateway-routes/${routeId}/auth-credentials${query}`)
  },
  createGatewayRouteAuthCredential: (projectId: string, routeId: string, payload: GatewayRouteAuthCredentialInput) =>
    request<GatewayRouteAuthCredential>(`/projects/${projectId}/gateway-routes/${routeId}/auth-credentials`, { method: 'POST', body: JSON.stringify(payload) }),
  deleteGatewayRouteAuthCredential: (projectId: string, routeId: string, credentialId: string) =>
    request<void>(`/projects/${projectId}/gateway-routes/${routeId}/auth-credentials/${credentialId}`, { method: 'DELETE' }),
  authorizeGatewayRouteSSO: (payload: { routeId: string, redirect: string, state: string }) =>
    request<GatewayRouteSSOAuthorizeResponse>('/gateway/auth/authorize', { method: 'POST', body: JSON.stringify(payload) }),
  verifyGatewayRouteSSOLogoutTarget: (params: { routeId: string, redirect: string, exp: string, sig: string }, signal?: AbortSignal) =>
    request<GatewayRouteSSOLogoutTargetResponse>(`/gateway/auth/logged-out-target?${new URLSearchParams(params).toString()}`, { signal }),
  triggerGatewayRouteExternalCertificate: (projectId: string, routeId: string, payload: { force?: boolean } = {}) =>
    request<ExternalCertTriggerResult>(`/projects/${projectId}/gateway-routes/${routeId}/certificate/trigger`, { method: 'POST', body: JSON.stringify(payload) }),
  getPlatformExternalCertSettings: () =>
    request<PlatformExternalCertSettings>('/gateway/external-cert-settings'),
  updatePlatformExternalCertSettings: (payload: PlatformExternalCertSettingsPayload) =>
    request<PlatformExternalCertSettings>('/gateway/external-cert-settings', { method: 'PUT', body: JSON.stringify(payload) }),
  testPlatformExternalCertSettings: () =>
    request<{ ok: boolean }>('/gateway/external-cert-settings/test', { method: 'POST' }),
  checkGatewayDomain: (projectId: string, params: GatewayDomainCheckParams) =>
    request<GatewayDomainCheckResult>(`/projects/${projectId}/gateway-routes/check-domain?${new URLSearchParams({
      host: params.host,
      ...(params.routeId ? { routeId: params.routeId } : {}),
      ...(params.deploymentTargetId ? { deploymentTargetId: params.deploymentTargetId } : {}),
      ...(params.domainSuffix ? { domainSuffix: params.domainSuffix } : {}),
    }).toString()}`),

  listAccessTokens: (params: PaginationParams) =>
    request<PaginatedResponse<AccessToken>>(`/access-tokens?${paginationQuery(params)}`),
  listAccessTokenScopes: () =>
    request<AccessTokenScopeCatalog>('/access-tokens/scopes'),
  createAccessToken: (payload: { name: string, scope: string, expiresInDays: number }) =>
    request<{ token: AccessToken, accessToken: string }>('/access-tokens', { method: 'POST', body: JSON.stringify(payload) }),
  revokeAccessToken: (tokenId: string) =>
    request<AccessToken>(`/access-tokens/${tokenId}`, { method: 'DELETE' }),
}
