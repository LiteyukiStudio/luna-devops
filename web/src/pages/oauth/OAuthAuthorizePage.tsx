import { useMutation, useQuery } from '@tanstack/react-query'
import { AlertTriangle, ChevronDown, ChevronUp, KeyRound, ShieldCheck, ShieldX } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useLocation, useNavigate } from 'react-router-dom'
import { toast } from 'sonner'
import { api } from '@/api'
import { useSession } from '@/app/session-context'
import { accessTokenScopeGroupLabel, accessTokenScopeLabel, splitAccessTokenScopes } from '@/components/common/access-token-scope'
import { ErrorState } from '@/components/common/error-state'
import { Surface } from '@/components/common/surface'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { OAuthConsentShell } from './oauth-consent'

const SENSITIVE_OAUTH_SCOPES = new Set([
  'secret:view_value',
  'deployment:exec',
  'token:manage',
  'auth:manage',
  'config:write',
  'user:manage',
])

const FALLBACK_SCOPE_GROUP_BY_PREFIX: Record<string, string> = {
  config: 'system',
  auth: 'system',
  token: 'system',
}

function isSensitiveOAuthScope(scope: string) {
  return SENSITIVE_OAUTH_SCOPES.has(scope) || scope.endsWith(':delete')
}

function fallbackScopeGroup(scope: string) {
  const prefix = scope.split(':')[0] ?? ''
  return FALLBACK_SCOPE_GROUP_BY_PREFIX[prefix] ?? (prefix || 'other')
}

export function OAuthAuthorizePage() {
  const { i18n, t } = useTranslation()
  const location = useLocation()
  const navigate = useNavigate()
  const session = useSession()
  const [detailsExpanded, setDetailsExpanded] = useState(false)
  const rawQuery = location.search.slice(1)
  const params = new URLSearchParams(location.search)
  const redirectUri = params.get('redirect_uri') ?? ''
  const callbackOrigin = useMemo(() => {
    if (!redirectUri)
      return ''
    try {
      return new URL(redirectUri).origin
    }
    catch {
      return redirectUri
    }
  }, [redirectUri])
  const request = useQuery({
    queryKey: ['oauth-authorization-request', rawQuery],
    queryFn: () => api.getOAuthAuthorizationRequest(rawQuery),
    enabled: Boolean(session.user),
    retry: false,
  })
  const scopeCatalogQuery = useQuery({
    queryKey: ['oauth-scopes-catalog'],
    queryFn: () => api.listOAuthScopes(),
    enabled: Boolean(session.user),
    staleTime: 5 * 60 * 1000,
    retry: false,
  })
  const requestedScopes = useMemo(
    () => splitAccessTokenScopes(request.data?.scope ?? ''),
    [request.data?.scope],
  )
  const groupedScopes = useMemo(() => {
    const groupByScope = new Map<string, string>()
    const groupTotals = new Map<string, number>()
    for (const item of scopeCatalogQuery.data?.items ?? []) {
      groupByScope.set(item.value, item.group)
      groupTotals.set(item.group, (groupTotals.get(item.group) ?? 0) + 1)
    }
    const groups = new Map<string, string[]>()
    for (const scope of requestedScopes) {
      const group = groupByScope.get(scope) ?? fallbackScopeGroup(scope)
      const list = groups.get(group)
      if (list)
        list.push(scope)
      else
        groups.set(group, [scope])
    }
    return Array.from(groups.entries()).map(([group, scopes]) => ({
      group,
      scopes,
      totalInGroup: groupTotals.get(group),
    }))
  }, [requestedScopes, scopeCatalogQuery.data?.items])
  const sensitiveScopes = useMemo(
    () => requestedScopes.filter(isSensitiveOAuthScope),
    [requestedScopes],
  )
  const decision = useMutation({
    mutationFn: (approved: boolean) => api.decideOAuthAuthorization({
      approved,
      clientId: params.get('client_id') ?? '',
      redirectUri,
      scope: request.data?.scope || params.get('scope') || '',
      state: params.get('state') ?? '',
      codeChallenge: params.get('code_challenge') ?? '',
      codeChallengeMethod: params.get('code_challenge_method') ?? '',
    }),
    onSuccess: result => window.location.assign(result.redirectUrl),
    onError: error => toast.error(error.message),
  })

  useEffect(() => {
    if (session.initialized && !session.user) {
      const returnTo = `${location.pathname}${location.search}`
      navigate(`/login?redirect=${encodeURIComponent(returnTo)}`, { replace: true })
    }
  }, [location.pathname, location.search, navigate, session.initialized, session.user])

  if (!session.initialized || !session.user || request.isPending || scopeCatalogQuery.isPending) {
    return (
      <OAuthConsentShell title={t('oauthApps.authorizeTitle')}>
        <div aria-label={t('common.loading')} className="grid gap-4" role="status">
          <div className="flex items-start gap-3">
            <Skeleton className="size-12 shrink-0 rounded-control" />
            <div className="grid flex-1 gap-2">
              <Skeleton className="h-5 w-40" />
              <Skeleton className="h-4 w-64 max-w-full" />
            </div>
          </div>
          <Skeleton className="h-24 w-full rounded-container" />
          <div className="flex justify-end gap-2">
            <Skeleton className="h-9 w-24 rounded-control" />
            <Skeleton className="h-9 w-28 rounded-control" />
          </div>
        </div>
      </OAuthConsentShell>
    )
  }

  return (
    <OAuthConsentShell title={t('oauthApps.authorizeTitle')}>
      {request.isError
        ? (
            <ErrorState
              description={request.error.message}
              retrying={request.isFetching}
              title={t('oauthApps.authorizationInvalid')}
              onRetry={() => void request.refetch()}
            />
          )
        : request.data && (
          <>
            <div className="flex items-start gap-3">
              {request.data.application.logoUrl
                ? <img alt={request.data.application.name} className="size-12 rounded-control border border-border object-contain" src={request.data.application.logoUrl} />
                : <div className="grid size-12 place-items-center rounded-control bg-primary-subtle text-primary-text"><KeyRound className="size-5" /></div>}
              <div className="min-w-0 space-y-1">
                <div className="flex flex-wrap items-center gap-2">
                  <h2 className="font-semibold">{request.data.application.name}</h2>
                  {request.data.application.registrationSource === 'dynamic' && (
                    <Badge variant="outline">{t('oauthApps.dynamicClientBadge')}</Badge>
                  )}
                </div>
                <p className="text-sm text-muted-foreground">{request.data.application.description || t('oauthApps.noDescription')}</p>
                {callbackOrigin && (
                  <p className="text-xs font-mono text-muted-foreground break-all">
                    {t('oauthApps.callbackTarget', { origin: callbackOrigin })}
                  </p>
                )}
              </div>
            </div>
            {request.data.application.registrationSource === 'dynamic' && (
              <div className="flex items-start gap-2 rounded-control border border-border bg-muted/40 p-3 text-xs text-muted-foreground">
                <AlertTriangle className="mt-0.5 size-4 shrink-0 text-warning" />
                <span>{t('oauthApps.dynamicClientNotice')}</span>
              </div>
            )}
            <Surface className="grid gap-3 p-4" variant="inset">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <p className="text-sm font-medium">{t('oauthApps.requestsAccess')}</p>
                {requestedScopes.length > 6 && (
                  <Badge variant="outline">
                    {t('oauthApps.scopeSummaryCount', { scopes: requestedScopes.length, groups: groupedScopes.length })}
                  </Badge>
                )}
              </div>
              {requestedScopes.length <= 6
                ? (
                    <div className="flex flex-wrap gap-2">
                      {requestedScopes.map(scope => <Badge key={scope} variant="secondary">{accessTokenScopeLabel(t, scope)}</Badge>)}
                    </div>
                  )
                : (
                    <div className="grid gap-3">
                      <div className="flex flex-wrap gap-2">
                        {groupedScopes.map(item => (
                          <Badge key={item.group} variant="secondary">
                            {accessTokenScopeGroupLabel(t, item.group)}
                            {' · '}
                            {item.totalInGroup !== undefined && item.scopes.length === item.totalInGroup
                              ? `${item.scopes.length}/${item.totalInGroup}`
                              : item.scopes.length}
                          </Badge>
                        ))}
                      </div>
                      <div>
                        <Button
                          aria-controls="oauth-scope-details"
                          aria-expanded={detailsExpanded}
                          size="sm"
                          type="button"
                          variant="ghost"
                          onClick={() => setDetailsExpanded(prev => !prev)}
                        >
                          {detailsExpanded ? <ChevronUp size={14} /> : <ChevronDown size={14} />}
                          {detailsExpanded ? t('oauthApps.hideScopeDetails') : t('oauthApps.showScopeDetails')}
                        </Button>
                      </div>
                      {detailsExpanded && (
                        <div className="grid max-h-60 gap-3 overflow-y-auto rounded-control border border-border bg-card p-3" id="oauth-scope-details">
                          {groupedScopes.map(item => (
                            <div key={item.group} className="grid gap-1.5">
                              <p className="text-xs font-semibold text-muted-foreground">
                                {accessTokenScopeGroupLabel(t, item.group)}
                              </p>
                              <div className="flex flex-wrap gap-1.5">
                                {item.scopes.map(scope => (
                                  <Badge
                                    key={scope}
                                    title={scope}
                                    variant={isSensitiveOAuthScope(scope) ? 'outline' : 'secondary'}
                                  >
                                    {accessTokenScopeLabel(t, scope)}
                                  </Badge>
                                ))}
                              </div>
                            </div>
                          ))}
                        </div>
                      )}
                    </div>
                  )}
              {sensitiveScopes.length > 0 && (
                <div className="flex items-start gap-2 rounded-control border border-border bg-muted/40 p-2.5 text-xs text-muted-foreground">
                  <AlertTriangle className="mt-0.5 size-4 shrink-0 text-warning" />
                  <span>
                    {t('oauthApps.sensitiveScopesNotice', {
                      scopes: new Intl.ListFormat(i18n.language, { style: 'short', type: 'conjunction' }).format(
                        sensitiveScopes.map(scope => accessTokenScopeLabel(t, scope)),
                      ),
                    })}
                  </span>
                </div>
              )}
              <p className="text-sm text-muted-foreground">
                {request.data.accessTokenLifetimeDays === 0
                  ? t('oauthApps.authorizationNeverExpires')
                  : t('oauthApps.authorizationExpires', { count: request.data.accessTokenLifetimeDays })}
              </p>
              {request.data.previouslyAuthorized && <p className="text-sm text-muted-foreground">{t('oauthApps.previouslyAuthorized')}</p>}
            </Surface>
            <p className="text-sm text-muted-foreground">{t('oauthApps.revokeAnytime')}</p>
            <div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
              <Button disabled={decision.isPending} variant="secondary" onClick={() => decision.mutate(false)}>
                <ShieldX size={16} />
                {t('oauthApps.deny')}
              </Button>
              <Button disabled={decision.isPending} onClick={() => decision.mutate(true)}>
                <ShieldCheck size={16} />
                {t('oauthApps.authorize')}
              </Button>
            </div>
          </>
        )}
    </OAuthConsentShell>
  )
}
