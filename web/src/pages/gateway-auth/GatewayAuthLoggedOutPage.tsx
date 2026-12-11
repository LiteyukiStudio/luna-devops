import { useQuery } from '@tanstack/react-query'
import { ArrowLeft, Loader2, LogIn, LogOut } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useLocation } from 'react-router-dom'
import { toast } from 'sonner'
import { api } from '@/api'
import { useDocumentTitle } from '@/app/document-title'
import { useSession } from '@/app/session-context'
import { Surface } from '@/components/common/surface'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { OAuthConsentShell } from '../oauth/oauth-consent'

function parseSafeHttpUrl(raw: string): URL | null {
  if (!raw)
    return null
  try {
    const parsed = new URL(raw)
    if ((parsed.protocol !== 'http:' && parsed.protocol !== 'https:') || !parsed.host || parsed.username || parsed.password)
      return null
    return parsed
  }
  catch {
    return null
  }
}

export function GatewayAuthLoggedOutPage() {
  const { t } = useTranslation()
  const location = useLocation()
  const session = useSession()
  const params = useMemo(() => new URLSearchParams(location.search), [location.search])
  const routeId = (params.get('routeId') ?? '').trim()
  const redirect = (params.get('redirect') ?? '').trim()
  const exp = (params.get('exp') ?? '').trim()
  const sig = (params.get('sig') ?? '').trim()
  const candidateRedirect = useMemo(() => parseSafeHttpUrl(redirect), [redirect])
  const hasSignedTargetParams = Boolean(routeId && candidateRedirect && exp && sig)
  const loginReturnTo = `${location.pathname}${location.search}`

  const targetVerification = useQuery({
    enabled: hasSignedTargetParams,
    queryFn: ({ signal }) => api.verifyGatewayRouteSSOLogoutTarget({ exp, redirect, routeId, sig }, signal),
    queryKey: ['gateway-auth-logged-out-target', routeId, redirect, exp, sig],
    retry: false,
    staleTime: 0,
  })

  const verifiedRedirect = useMemo(() => {
    if (!targetVerification.data?.valid)
      return null
    return parseSafeHttpUrl((targetVerification.data.redirectUrl ?? '').trim())
  }, [targetVerification.data])
  const targetHost = verifiedRedirect?.host ?? ''

  useDocumentTitle(t('gatewayRoutesPage.ssoLoggedOutTitle'))

  async function handleSwitchAccount() {
    if (session.isLoggingOut)
      return
    try {
      await session.logout({
        redirectTo: `/login?redirect=${encodeURIComponent(loginReturnTo)}`,
        replace: true,
      })
    }
    catch (error) {
      toast.error(error instanceof Error && error.message
        ? error.message
        : t('gatewayRoutesPage.ssoLoggedOutSwitchFailed'))
    }
  }

  return (
    <OAuthConsentShell title={t('gatewayRoutesPage.ssoLoggedOutTitle')}>
      <Surface className="grid gap-3 p-4" variant="inset">
        <div className="flex items-start gap-3">
          <div className="grid size-10 shrink-0 place-items-center rounded-control bg-primary-subtle text-primary-text">
            <LogOut className="size-5" />
          </div>
          <div className="min-w-0 space-y-1">
            <h2 className="text-sm font-semibold text-foreground">
              {t('gatewayRoutesPage.ssoLoggedOutHeading')}
            </h2>
            {!session.initialized
              ? (
                  <Skeleton
                    aria-label={t('common.loading')}
                    className="h-4 w-64 max-w-full"
                    role="status"
                  />
                )
              : (
                  <p className="text-sm text-muted-foreground">
                    {session.user
                      ? t('gatewayRoutesPage.ssoLoggedOutPlatformActive', {
                          account: session.user.email || session.user.name,
                        })
                      : t('gatewayRoutesPage.ssoLoggedOutPlatformSignedOut')}
                  </p>
                )}
            {targetHost && (
              <p className="font-mono text-xs text-muted-foreground break-all">
                {t('gatewayRoutesPage.ssoAuthorizeTargetHost', { host: targetHost })}
              </p>
            )}
          </div>
        </div>
      </Surface>

      <div className="flex flex-wrap items-center justify-end gap-2">
        <Button asChild variant="ghost">
          <Link to="/dashboard">
            <ArrowLeft className="size-4" />
            {t('gatewayRoutesPage.ssoAuthorizeBackDashboard')}
          </Link>
        </Button>

        {session.user
          ? (
              <Button
                disabled={session.isLoggingOut}
                type="button"
                variant="outline"
                onClick={() => void handleSwitchAccount()}
              >
                {session.isLoggingOut
                  ? <Loader2 className="size-4 animate-spin" />
                  : <LogOut className="size-4" />}
                {t('gatewayRoutesPage.ssoLoggedOutSwitchAccount')}
              </Button>
            )
          : session.initialized
            ? (
                <Button asChild variant="outline">
                  <Link to={`/login?redirect=${encodeURIComponent(loginReturnTo)}`}>
                    <LogIn className="size-4" />
                    {t('gatewayRoutesPage.ssoLoggedOutSignInOtherAccount')}
                  </Link>
                </Button>
              )
            : null}

        {verifiedRedirect && (
          <Button asChild>
            <a href={verifiedRedirect.toString()} rel="noopener noreferrer">
              <LogIn className="size-4" />
              {t('gatewayRoutesPage.ssoLoggedOutReenterApp')}
            </a>
          </Button>
        )}
      </div>
    </OAuthConsentShell>
  )
}
