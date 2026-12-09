import type { PublicKeyCredentialRequestOptionsJSON } from '@simplewebauthn/browser'
import { zodResolver } from '@hookform/resolvers/zod'
import { startAuthentication } from '@simplewebauthn/browser'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import i18next from 'i18next'
import { KeyRound, Loader2, LogIn, TriangleAlert } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { toast } from 'sonner'
import { z } from 'zod'
import { api, ApiError, oidcStartUrl } from '@/api'
import { useDocumentTitle } from '@/app/document-title'
import { usePublicConfig } from '@/app/public-config-context'
import { useSession } from '@/app/session-context'
import { ErrorState } from '@/components/common/error-state'
import { FormField as Field } from '@/components/common/form-field'
import { PageMotion } from '@/components/common/motion'
import { TurnstileWidget } from '@/components/common/turnstile-widget'
import { UserAvatar } from '@/components/common/user-avatar'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { isPasskeyOriginSupported, isPasskeyUserCancelledError, resolvePasskeyErrorMessage } from '@/lib/passkey'

const schema = z.object({
  email: z.string().email({ error: () => i18next.t('common.validEmailRequired') }),
  password: z.string().min(1, { error: () => i18next.t('loginPage.passwordRequired') }),
})

type LoginForm = z.infer<typeof schema>

export function LoginPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [searchParams] = useSearchParams()
  const session = useSession()
  const configs = usePublicConfig()
  const supportsPasskey = isPasskeyOriginSupported()
  const [isPasskeyLoggingIn, setIsPasskeyLoggingIn] = useState(false)
  const captchaSiteKey = (configs['security.captcha.turnstile.siteKey'] ?? '').trim()
  const captchaEnabled = configs['security.captcha.turnstile.enabled'] === 'true' && captchaSiteKey !== ''
  const [captchaToken, setCaptchaToken] = useState('')
  const [captchaResetKey, setCaptchaResetKey] = useState(0)
  const redirectTo = safeRedirect(searchParams.get('redirect'))
  const authErrorCode = searchParams.get('auth_error')
  const authError = useMemo(() => authErrorCode ? authErrorMessage(authErrorCode, t) : null, [authErrorCode, t])
  const providers = useQuery({ queryKey: ['auth-providers'], queryFn: () => api.listAuthProviders(false) })
  const registration = useQuery({ queryKey: ['auth-registration-status'], queryFn: api.getAuthRegistrationStatus })
  const form = useForm<LoginForm>({
    resolver: zodResolver(schema),
    mode: 'onChange',
    defaultValues: {
      email: '',
      password: '',
    },
  })
  useDocumentTitle(t('login'))

  useEffect(() => {
    void queryClient.invalidateQueries({ queryKey: ['public-configs'] })
  }, [queryClient])

  useEffect(() => {
    if (session.user)
      navigate(redirectTo, { replace: true })
  }, [navigate, redirectTo, session.user])

  useEffect(() => {
    if (authError)
      toast.error(authError.title, { id: `auth-error-${authErrorCode}`, description: authError.description })
  }, [authError, authErrorCode])

  const handleLogin = form.handleSubmit((values) => {
    if (captchaEnabled && !captchaToken) {
      toast.error(t('loginPage.captchaRequired'))
      return
    }
    session.login(captchaEnabled ? { ...values, captchaToken } : values)
      .then(() => {
        toast.success(t('loginPage.success'))
        navigate(redirectTo)
      })
      .catch((error) => {
        if (captchaEnabled) {
          setCaptchaToken('')
          setCaptchaResetKey(prev => prev + 1)
        }
        if (error instanceof ApiError && (error.code === 'auth.captcha.required' || error.code === 'auth.captcha.invalid'))
          void queryClient.invalidateQueries({ queryKey: ['public-configs'] })
        toast.error(error.message)
      })
  })

  async function handlePasskeyLogin() {
    setIsPasskeyLoggingIn(true)
    try {
      const { challengeId, options } = await api.beginPasskeyLogin()
      const credential = await startAuthentication({
        optionsJSON: options as unknown as PublicKeyCredentialRequestOptionsJSON,
      })
      const result = await api.finishPasskeyLogin({ challengeId, credential })
      if (session.applyAuthenticatedUser)
        session.applyAuthenticatedUser(result.user)
      else
        await session.refreshUser()
      toast.success(t('loginPage.success'))
      navigate(redirectTo)
    }
    catch (error) {
      if (isPasskeyUserCancelledError(error))
        return
      toast.error(resolvePasskeyErrorMessage(error, t, t('loginPage.passkeyLoginFailed')))
    }
    finally {
      setIsPasskeyLoggingIn(false)
    }
  }

  function prefillRecentUser(email: string) {
    form.setValue('email', email, { shouldDirty: true, shouldTouch: true, shouldValidate: true })
    form.setValue('password', '', { shouldDirty: true, shouldTouch: true, shouldValidate: true })
  }

  if (!session.initialized || Boolean(session.user)) {
    return (
      <div className="grid min-h-dvh min-w-0 place-items-center bg-primary-subtle px-3 py-4 text-foreground sm:px-6 sm:py-6 lg:px-4 lg:py-8">
        <Card aria-label={t('common.loading')} className="grid w-full max-w-md gap-5 p-6 sm:p-8" role="status">
          <div className="flex items-center gap-3">
            <Skeleton className="size-11 shrink-0 rounded-feature" />
            <div className="grid flex-1 gap-2">
              <Skeleton className="h-5 w-36" />
              <Skeleton className="h-4 w-52 max-w-full" />
            </div>
          </div>
          <div className="grid gap-3">
            <Skeleton className="h-9 w-full rounded-control" />
            <Skeleton className="h-9 w-full rounded-control" />
            <Skeleton className="h-9 w-full rounded-control" />
          </div>
        </Card>
      </div>
    )
  }

  return (
    <div className="grid min-h-dvh min-w-0 place-items-center bg-primary-subtle px-3 py-4 text-foreground sm:px-6 sm:py-6 lg:px-4 lg:py-8">
      <PageMotion className="w-full max-w-5xl">
        <Card
          className="relative overflow-visible bg-surface p-4 shadow-overlay sm:p-6 lg:bg-[image:var(--auth-card-background)] lg:p-0"
          padding="none"
        >
          <div className="grid lg:min-h-160 lg:grid-cols-[1.08fr_0.92fr]">
            <div className="relative hidden overflow-hidden rounded-l-container lg:block">
              <div className="absolute inset-0 rounded-l-container bg-[image:var(--auth-illustration-background)]" />
              <img
                alt=""
                className="pointer-events-none absolute bottom-0 left-[51.5%] z-10 h-[96%] w-auto max-w-none -translate-x-1/2 select-none object-contain object-bottom"
                decoding="async"
                fetchPriority="high"
                height={1454}
                src="/brand/mascot-luna-catgirl-alpha.webp"
                width={1082}
              />
              <div className="absolute inset-0 z-20 rounded-l-container bg-gradient-to-r from-background/10 via-transparent to-background/15" />
            </div>
            <div className="flex min-w-0 items-center justify-center bg-transparent lg:rounded-r-container lg:bg-[image:var(--auth-form-scrim)] lg:p-10">
              <div className="w-full max-w-lg lg:max-w-sm">
                <div className="mb-6 flex items-center gap-3">
                  <img
                    alt=""
                    className="size-11 shrink-0 rounded-feature object-contain"
                    src={configs['site.logoUrl'] || '/luna-devops-logo.svg'}
                  />
                  <div className="min-w-0">
                    <h1 className="truncate text-lg font-semibold">{configs['site.title'] || t('appName')}</h1>
                    <p className="text-sm text-muted-foreground">{configs['site.loginSubtitle'] || t('loginPage.subtitle')}</p>
                  </div>
                </div>
                {authError && (
                  <Alert className="mb-4" variant="destructive">
                    <TriangleAlert />
                    <AlertTitle>{authError.title}</AlertTitle>
                    <AlertDescription>{authError.description}</AlertDescription>
                  </Alert>
                )}
                <form className="grid gap-3" onSubmit={handleLogin}>
                  {session.recentLoginUsers.length > 0 && (
                    <div className="grid gap-2">
                      <p className="text-xs font-medium text-muted-foreground">{t('loginPage.recentAccounts')}</p>
                      <div className="flex items-center gap-2">
                        {session.recentLoginUsers.map(user => (
                          <Tooltip key={user.id}>
                            <TooltipTrigger asChild>
                              <Button
                                aria-label={t('loginPage.selectRecentAccount', { email: user.email, name: user.name })}
                                className="group size-10 overflow-hidden rounded-full border border-border bg-muted p-0 text-sm font-semibold text-muted-foreground transition hover:border-primary hover:bg-muted hover:text-primary-text focus-visible:border-primary focus-visible:ring-3 focus-visible:ring-primary/30"
                                size="icon"
                                type="button"
                                variant="ghost"
                                onClick={() => prefillRecentUser(user.email)}
                              >
                                <UserAvatar className="size-full" user={user} />
                              </Button>
                            </TooltipTrigger>
                            <TooltipContent side="top">
                              <div className="grid gap-0.5">
                                <span className="font-medium">{user.name || t('common.noDescription')}</span>
                                <span className="text-background/80">{user.email}</span>
                              </div>
                            </TooltipContent>
                          </Tooltip>
                        ))}
                      </div>
                    </div>
                  )}
                  <Field error={form.formState.errors.email?.message} label={t('loginPage.email')} required>
                    <Input {...form.register('email')} aria-invalid={Boolean(form.formState.errors.email)} autoComplete="username" type="email" />
                  </Field>
                  <Field error={form.formState.errors.password?.message} label={t('loginPage.password')} required>
                    <Input {...form.register('password')} aria-invalid={Boolean(form.formState.errors.password)} autoComplete="current-password" type="password" />
                  </Field>
                  {captchaEnabled && (
                    <TurnstileWidget
                      resetKey={captchaResetKey}
                      siteKey={captchaSiteKey}
                      onTokenChange={setCaptchaToken}
                    />
                  )}
                  <Button disabled={session.isLoggingIn || isPasskeyLoggingIn || (captchaEnabled && !captchaToken)} type="submit">
                    {session.isLoggingIn ? <Loader2 className="animate-spin" size={16} /> : <LogIn size={16} />}
                    {t('login')}
                  </Button>
                  {supportsPasskey && (
                    <Button disabled={session.isLoggingIn || isPasskeyLoggingIn} type="button" variant="outline" onClick={() => void handlePasskeyLogin()}>
                      {isPasskeyLoggingIn ? <Loader2 className="animate-spin" size={16} /> : <KeyRound size={16} />}
                      {t('loginPage.usePasskeyLogin')}
                    </Button>
                  )}
                  {registration.data?.emailRegistrationEnabled && (
                    <Button asChild variant="ghost">
                      <Link to="/register">{t('loginPage.registration.createAccount')}</Link>
                    </Button>
                  )}
                </form>
                {providers.isPending
                  ? (
                      <div aria-label={t('common.loading')} className="mt-5 grid gap-2 border-t border-border pt-5" role="status">
                        <Skeleton className="h-9 w-full rounded-control" />
                      </div>
                    )
                  : providers.isError
                    ? (
                        <div className="mt-5 border-t border-border pt-5">
                          <ErrorState
                            retrying={providers.isFetching}
                            title={t('errors.request.failed')}
                            onRetry={() => void providers.refetch()}
                          />
                        </div>
                      )
                    : (providers.data ?? []).length > 0 && (
                        <div className="mt-5 grid gap-2 border-t border-border pt-5">
                          {(providers.data ?? []).map(provider => (
                            <Button
                              key={provider.id}
                              disabled={session.isLoggingIn || isPasskeyLoggingIn}
                              type="button"
                              variant="outline"
                              onClick={() => {
                                window.location.href = oidcStartUrl(provider.id, 'login', redirectTo)
                              }}
                            >
                              <LogIn size={16} />
                              {t('loginPage.useProviderLogin', { provider: provider.name })}
                            </Button>
                          ))}
                        </div>
                      )}
              </div>
            </div>
          </div>
        </Card>
      </PageMotion>
    </div>
  )
}

function safeRedirect(value: string | null) {
  if (!value || !value.startsWith('/') || value.startsWith('//'))
    return '/projects'
  if (value === '/login' || value.startsWith('/login?'))
    return '/projects'
  return value
}

function authErrorMessage(code: string, t: ReturnType<typeof useTranslation>['t']) {
  const messages: Record<string, { description: string, title: string }> = {
    oidc_callback_invalid: { title: t('loginPage.oidcCallbackInvalidTitle'), description: t('loginPage.oidcCallbackInvalid') },
    oidc_state_invalid: { title: t('loginPage.oidcStateInvalidTitle'), description: t('loginPage.oidcStateInvalid') },
    oidc_group_denied: { title: t('loginPage.oidcGroupDeniedTitle'), description: t('loginPage.oidcGroupDenied') },
    oidc_email_required: { title: t('loginPage.oidcEmailRequiredTitle'), description: t('loginPage.oidcEmailRequired') },
    oidc_admission_denied: { title: t('loginPage.oidcAdmissionDeniedTitle'), description: t('loginPage.oidcAdmissionDenied') },
    oidc_provider_disabled: { title: t('loginPage.oidcProviderDisabledTitle'), description: t('loginPage.oidcProviderDisabled') },
    oidc_disabled: { title: t('loginPage.oidcDisabledTitle'), description: t('loginPage.oidcDisabled') },
    oidc_discovery_failed: { title: t('loginPage.oidcDiscoveryFailedTitle'), description: t('loginPage.oidcDiscoveryFailed') },
    oidc_code_invalid: { title: t('loginPage.oidcCodeInvalidTitle'), description: t('loginPage.oidcCodeInvalid') },
    oidc_token_invalid: { title: t('loginPage.oidcTokenInvalidTitle'), description: t('loginPage.oidcTokenInvalid') },
    oidc_bind_failed: { title: t('loginPage.oidcBindFailedTitle'), description: t('loginPage.oidcBindFailed') },
    oidc_login_failed: { title: t('loginPage.oidcFallbackTitle'), description: t('loginPage.oidcFallback') },
    oidc_registration_disabled: { title: t('loginPage.oidcRegistrationDisabledTitle'), description: t('loginPage.oidcRegistrationDisabled') },
    auth_forbidden: { title: t('loginPage.authForbiddenTitle'), description: t('loginPage.authForbidden') },
  }
  return messages[code] ?? { title: t('loginPage.oidcFallbackTitle'), description: t('loginPage.oidcFallback') }
}
