import { useMutation } from '@tanstack/react-query'
import { ArrowLeft, Loader2, ShieldCheck, ShieldX } from 'lucide-react'
import { useEffect, useMemo, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { api } from '@/api'
import { useSession } from '@/app/session-context'
import { ErrorState } from '@/components/common/error-state'
import { Surface } from '@/components/common/surface'
import { Button } from '@/components/ui/button'
import { OAuthConsentShell } from '../oauth/oauth-consent'

function parseHttpUrl(raw: string): URL | null {
  if (!raw)
    return null
  try {
    const parsed = new URL(raw)
    if ((parsed.protocol !== 'http:' && parsed.protocol !== 'https:') || !parsed.host)
      return null
    return parsed
  }
  catch {
    return null
  }
}

export function GatewayAuthAuthorizePage() {
  const { t } = useTranslation()
  const location = useLocation()
  const navigate = useNavigate()
  const session = useSession()
  const params = useMemo(() => new URLSearchParams(location.search), [location.search])
  const routeId = (params.get('routeId') ?? '').trim()
  const redirect = (params.get('redirect') ?? '').trim()
  const state = (params.get('state') ?? '').trim()
  const parsedRedirect = useMemo(() => parseHttpUrl(redirect), [redirect])
  const targetHost = parsedRedirect?.host ?? ''
  const requestValid = Boolean(routeId && parsedRedirect && state)
  const triggeredKeyRef = useRef('')

  const authorize = useMutation({
    mutationFn: async () => {
      const result = await api.authorizeGatewayRouteSSO({ redirect, routeId, state })
      const parsedCallback = parseHttpUrl((result.callbackUrl ?? '').trim())
      if (!parsedCallback)
        throw new Error(t('gatewayRoutesPage.ssoAuthorizeInvalidParams'))
      return {
        ...result,
        callbackUrl: parsedCallback.toString(),
      }
    },
    onSuccess: (result) => {
      window.location.assign(result.callbackUrl)
    },
  })

  useEffect(() => {
    if (!requestValid)
      return
    if (session.initialized && !session.user) {
      const returnTo = `${location.pathname}${location.search}`
      navigate(`/login?redirect=${encodeURIComponent(returnTo)}`, { replace: true })
    }
  }, [location.pathname, location.search, navigate, requestValid, session.initialized, session.user])

  useEffect(() => {
    if (!requestValid || !session.initialized || !session.user)
      return
    const key = `${session.user.id}:${routeId}:${redirect}:${state}`
    if (triggeredKeyRef.current === key)
      return
    triggeredKeyRef.current = key
    authorize.mutate()
  }, [authorize, redirect, requestValid, routeId, session.initialized, session.user, state])

  if (!requestValid) {
    return (
      <OAuthConsentShell title={t('gatewayRoutesPage.ssoAuthorizeTitle')}>
        <ErrorState
          description={t('gatewayRoutesPage.ssoAuthorizeInvalidParams')}
          title={t('gatewayRoutesPage.ssoAuthorizeErrorTitle')}
        />
        <div className="flex justify-end">
          <Button asChild variant="outline">
            <Link to="/dashboard">
              <ArrowLeft className="size-4" />
              {t('gatewayRoutesPage.ssoAuthorizeBackDashboard')}
            </Link>
          </Button>
        </div>
      </OAuthConsentShell>
    )
  }

  if (authorize.isError) {
    return (
      <OAuthConsentShell title={t('gatewayRoutesPage.ssoAuthorizeTitle')}>
        <Surface className="grid gap-3 p-4" variant="inset">
          <div className="flex items-start gap-3">
            <div className="grid size-10 shrink-0 place-items-center rounded-control bg-danger-subtle text-danger">
              <ShieldX className="size-5" />
            </div>
            <div className="min-w-0 space-y-1">
              <h2 className="text-sm font-semibold text-foreground">{t('gatewayRoutesPage.ssoAuthorizeDeniedTitle')}</h2>
              <p className="text-sm text-muted-foreground">{authorize.error.message}</p>
              {targetHost && (
                <p className="font-mono text-xs text-muted-foreground break-all">
                  {t('gatewayRoutesPage.ssoAuthorizeTargetHost', { host: targetHost })}
                </p>
              )}
            </div>
          </div>
        </Surface>
        <div className="flex flex-wrap justify-end gap-2">
          <Button asChild variant="outline">
            <Link to="/dashboard">
              <ArrowLeft className="size-4" />
              {t('gatewayRoutesPage.ssoAuthorizeBackDashboard')}
            </Link>
          </Button>
          <Button disabled={authorize.isPending} type="button" onClick={() => authorize.mutate()}>
            {t('common.retry')}
          </Button>
        </div>
      </OAuthConsentShell>
    )
  }

  return (
    <OAuthConsentShell title={t('gatewayRoutesPage.ssoAuthorizeTitle')}>
      <div
        aria-label={authorize.isSuccess
          ? t('gatewayRoutesPage.ssoAuthorizeRedirecting')
          : t('gatewayRoutesPage.ssoAuthorizePending')}
        className="flex items-center gap-3 py-4"
        role="status"
      >
        <div className="grid size-10 shrink-0 place-items-center rounded-control bg-primary-subtle text-primary-text">
          {authorize.isSuccess
            ? <ShieldCheck className="size-5" />
            : <Loader2 className="size-5 animate-spin" />}
        </div>
        <div className="min-w-0 space-y-1">
          <p className="text-sm font-medium text-foreground">
            {authorize.isSuccess
              ? t('gatewayRoutesPage.ssoAuthorizeRedirecting')
              : t('gatewayRoutesPage.ssoAuthorizePending')}
          </p>
          {targetHost && (
            <p className="font-mono text-xs text-muted-foreground break-all">
              {t('gatewayRoutesPage.ssoAuthorizeTargetHost', { host: targetHost })}
            </p>
          )}
        </div>
      </div>
    </OAuthConsentShell>
  )
}
