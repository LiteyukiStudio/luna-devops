import type { ComponentProps } from 'react'
import type { Control, FieldErrors, UseFormRegisterReturn } from 'react-hook-form'
import type { GatewayRoute, GatewayRouteSSOScope } from '@/api'
import { Controller, useController, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { ControlledCheckboxField } from '@/components/common/checkbox-field'
import { FormField as Field } from '@/components/common/form-field'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { validateGatewayBypassPathsText } from './gateway-route-auth-utils'

export type GatewayRouteFormValues = Omit<
  GatewayRoute,
  'id' | 'projectId' | 'createdBy' | 'createdAt' | 'authConfig' | 'authCredentialCount' | 'certificateStatus' | 'certificateMessage' | 'certificateNotAfter' | 'certificateIssuerKind' | 'certificateIssuerName' | 'cnameName' | 'cnameTarget' | 'accessUrl' | 'deleteStatus' | 'deleteMessage' | 'deleteStartedAt' | 'deleteFinishedAt' | 'routeSummary' | 'conditions'
> & {
  authSsoScope: GatewayRouteSSOScope
  authBypassPathsText: string
  authPassUserHeaders: boolean
  authAllowPlatformPAT: boolean
  authAllowBearerBypass: boolean
}

export function GatewayRouteFormFields({
  applications = [],
  control,
  deploymentTargets,
  domainSuffixError = false,
  domainSuffixLoading = false,
  domainSuffixOptions = [],
  domainSuffixRetrying = false,
  enabledField,
  errors,
  gatewayAuthLoading = false,
  gatewayAuthSupported = true,
  hostField,
  hostPlaceholder,
  onAllowBearerBypassChange,
  onAllowPlatformPATChange,
  onDeploymentTargetChange,
  onRetryDomainSuffix,
  pathField,
  servicePortOptions = [],
  showApplication = false,
}: {
  applications?: Array<{ id: string, name: string }>
  control: Control<GatewayRouteFormValues>
  deploymentTargets: Array<{ id: string, label: string }>
  domainSuffixError?: boolean
  domainSuffixLoading?: boolean
  domainSuffixOptions?: Array<{ label: string, value: string }>
  domainSuffixRetrying?: boolean
  enabledField: ComponentProps<typeof ControlledCheckboxField>['field']
  errors?: FieldErrors<GatewayRouteFormValues>
  gatewayAuthLoading?: boolean
  gatewayAuthSupported?: boolean
  hostField: UseFormRegisterReturn<'host'>
  hostPlaceholder?: string
  onAllowBearerBypassChange?: (checked: boolean) => void
  onAllowPlatformPATChange?: (checked: boolean) => void
  onDeploymentTargetChange?: (deploymentTargetId: string) => void
  onRetryDomainSuffix?: () => void
  pathField: UseFormRegisterReturn<'path'>
  servicePortOptions?: Array<{ label: string, value: number }>
  showApplication?: boolean
}) {
  const { t } = useTranslation()
  const authMode = useWatch({ control, name: 'authMode' }) || 'none'
  const allowBearerBypass = useWatch({ control, name: 'authAllowBearerBypass' })
  const allowPlatformPAT = useWatch({ control, name: 'authAllowPlatformPAT' })
  const allowBearerBypassField = useController({ control, name: 'authAllowBearerBypass' }).field
  const allowPlatformPATField = useController({ control, name: 'authAllowPlatformPAT' }).field
  const passUserHeadersField = useController({ control, name: 'authPassUserHeaders' }).field

  return (
    <>
      {showApplication && (
        <Field error={errors?.applicationId?.message} label={t('apps.title')} required>
          {fieldControl => (
            <Controller
              control={control}
              name="applicationId"
              rules={{ required: t('common.required') }}
              render={({ field }) => (
                <Select value={field.value || undefined} onValueChange={field.onChange}>
                  <SelectTrigger {...fieldControl} className="w-full">
                    <SelectValue placeholder={t('common.select')} />
                  </SelectTrigger>
                  <SelectContent>
                    {applications.map(app => (
                      <SelectItem key={app.id} value={app.id}>{app.name}</SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              )}
            />
          )}
        </Field>
      )}
      <Field error={errors?.deploymentTargetId?.message} label={t('gatewayRoutesPage.deploymentTarget')} required>
        {fieldControl => (
          <Controller
            control={control}
            name="deploymentTargetId"
            rules={{ required: t('common.required') }}
            render={({ field }) => (
              <Select
                value={field.value || undefined}
                onValueChange={(next) => {
                  field.onChange(next)
                  onDeploymentTargetChange?.(next)
                }}
              >
                <SelectTrigger {...fieldControl} className="w-full">
                  <SelectValue placeholder={deploymentTargets.length === 0 ? t('common.noOptions') : t('common.select')} />
                </SelectTrigger>
                <SelectContent>
                  {deploymentTargets.length === 0
                    ? <SelectItem disabled value="__empty__">{t('common.noOptions')}</SelectItem>
                    : deploymentTargets.map(target => (
                        <SelectItem key={target.id} value={target.id}>{target.label}</SelectItem>
                      ))}
                </SelectContent>
              </Select>
            )}
          />
        )}
      </Field>
      <Field error={errors?.host?.message} hint={t('gatewayRoutesPage.hostHint')} label={t('gatewayRoutesPage.host')}>
        <Input {...hostField} aria-invalid={Boolean(errors?.host)} placeholder={hostPlaceholder || t('gatewayRoutesPage.hostPlaceholder')} />
      </Field>
      <Field error={errors?.domainSuffix?.message} hint={t('gatewayRoutesPage.domainSuffixHint')} label={t('gatewayRoutesPage.domainSuffix')} required>
        {fieldControl => (
          <div className="grid gap-1.5">
            <Controller
              control={control}
              name="domainSuffix"
              rules={{ required: t('common.required') }}
              render={({ field }) => {
                const selectOptions = !domainSuffixLoading && !domainSuffixError && field.value && !domainSuffixOptions.some(option => option.value === field.value)
                  ? [{ label: field.value, value: field.value }, ...domainSuffixOptions]
                  : domainSuffixOptions
                return (
                  <Select
                    disabled={domainSuffixLoading || (domainSuffixError && selectOptions.length === 0)}
                    value={!domainSuffixLoading && selectOptions.some(option => option.value === field.value) ? field.value : ''}
                    onValueChange={(next) => {
                      if (next)
                        field.onChange(next)
                    }}
                  >
                    <SelectTrigger {...fieldControl} className="w-full">
                      <SelectValue
                        placeholder={
                          domainSuffixLoading
                            ? t('common.loading')
                            : domainSuffixError
                              ? t('common.unavailable')
                              : selectOptions.length === 0
                                ? t('common.noOptions')
                                : t('common.select')
                        }
                      />
                    </SelectTrigger>
                    <SelectContent>
                      {domainSuffixLoading
                        ? <SelectItem disabled value="__loading__">{t('common.loading')}</SelectItem>
                        : selectOptions.length === 0
                          ? <SelectItem disabled value="__empty__">{t('common.noOptions')}</SelectItem>
                          : selectOptions.map(option => (
                              <SelectItem key={option.value} value={option.value}>{option.label}</SelectItem>
                            ))}
                    </SelectContent>
                  </Select>
                )
              }}
            />
            {domainSuffixError && (
              <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-danger" role="alert">
                <span>{t('common.unavailable')}</span>
                {onRetryDomainSuffix && (
                  <Button disabled={domainSuffixRetrying} size="sm" type="button" variant="outline" onClick={onRetryDomainSuffix}>
                    {t('common.retry')}
                  </Button>
                )}
              </div>
            )}
          </div>
        )}
      </Field>
      <Field error={errors?.path?.message} label={t('gatewayRoutesPage.path')}>
        <Input {...pathField} aria-invalid={Boolean(errors?.path)} />
      </Field>
      <Field error={errors?.servicePort?.message} label={t('gatewayRoutesPage.servicePort')}>
        {fieldControl => (
          <Controller
            control={control}
            name="servicePort"
            render={({ field }) => (
              <Select
                value={field.value ? String(field.value) : undefined}
                onValueChange={next => field.onChange(Number(next))}
              >
                <SelectTrigger {...fieldControl} className="w-full">
                  <SelectValue placeholder={t('common.select')} />
                </SelectTrigger>
                <SelectContent>
                  {servicePortOptions.map(option => (
                    <SelectItem key={option.value} value={String(option.value)}>{option.label}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          />
        )}
      </Field>
      <Field error={errors?.tlsMode?.message} label={t('gatewayRoutesPage.tlsMode')}>
        {fieldControl => (
          <Controller
            control={control}
            name="tlsMode"
            render={({ field }) => (
              <Select value={field.value || undefined} onValueChange={field.onChange}>
                <SelectTrigger {...fieldControl} className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="http-only">{t('gatewayRoutesPage.tlsHttpOnly')}</SelectItem>
                  <SelectItem value="http-challenge">{t('gatewayRoutesPage.tlsHttpChallenge')}</SelectItem>
                  <SelectItem value="manual-cert">{t('gatewayRoutesPage.tlsManualCert')}</SelectItem>
                  <SelectItem value="external">{t('gatewayRoutesPage.tlsExternal')}</SelectItem>
                </SelectContent>
              </Select>
            )}
          />
        )}
      </Field>
      <Field
        error={errors?.authMode?.message}
        hint={t('gatewayRoutesPage.authModeHint')}
        label={t('gatewayRoutesPage.authMode')}
      >
        {fieldControl => (
          <div className="grid gap-1.5">
            <Controller
              control={control}
              name="authMode"
              rules={{
                validate: value =>
                  !value
                  || value === 'none'
                  || (!gatewayAuthLoading && gatewayAuthSupported)
                  || t('gatewayRoutesPage.authModeUnsupportedHint'),
              }}
              render={({ field }) => (
                <Select value={field.value || 'none'} onValueChange={field.onChange}>
                  <SelectTrigger {...fieldControl} className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="none">{t('gatewayRoutesPage.authModeNone')}</SelectItem>
                    <SelectItem disabled={gatewayAuthLoading || !gatewayAuthSupported} value="basic">{t('gatewayRoutesPage.authModeBasic')}</SelectItem>
                    <SelectItem disabled={gatewayAuthLoading || !gatewayAuthSupported} value="bearer">{t('gatewayRoutesPage.authModeBearer')}</SelectItem>
                    <SelectItem disabled={gatewayAuthLoading || !gatewayAuthSupported} value="platform_sso">{t('gatewayRoutesPage.authModePlatformSso')}</SelectItem>
                  </SelectContent>
                </Select>
              )}
            />
            {!gatewayAuthLoading && !gatewayAuthSupported && !errors?.authMode && (
              <p className="text-xs text-muted-foreground">{t('gatewayRoutesPage.authModeUnsupportedHint')}</p>
            )}
          </div>
        )}
      </Field>
      {(authMode === 'bearer' || authMode === 'platform_sso') && (
        <div className="grid gap-3 rounded-container border border-border bg-surface-subtle p-3.5">
          {authMode === 'platform_sso' && (
            <Field error={errors?.authSsoScope?.message} hint={t('gatewayRoutesPage.authSsoScopeHint')} label={t('gatewayRoutesPage.authSsoScope')}>
              {fieldControl => (
                <Controller
                  control={control}
                  name="authSsoScope"
                  render={({ field }) => (
                    <Select value={field.value || 'project_members'} onValueChange={field.onChange}>
                      <SelectTrigger {...fieldControl} className="w-full">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="project_members">{t('gatewayRoutesPage.authSsoScopeProjectMembers')}</SelectItem>
                        <SelectItem value="project_admins">{t('gatewayRoutesPage.authSsoScopeProjectAdmins')}</SelectItem>
                        <SelectItem value="platform_users">{t('gatewayRoutesPage.authSsoScopePlatformUsers')}</SelectItem>
                      </SelectContent>
                    </Select>
                  )}
                />
              )}
            </Field>
          )}
          {authMode === 'platform_sso' && (
            <ControlledCheckboxField
              description={t('gatewayRoutesPage.authAllowBearerBypassHint')}
              field={{
                ...allowBearerBypassField,
                onChange: (checked: boolean) => {
                  allowBearerBypassField.onChange(checked)
                  onAllowBearerBypassChange?.(checked)
                },
              }}
            >
              {t('gatewayRoutesPage.authAllowBearerBypass')}
            </ControlledCheckboxField>
          )}
          {(authMode === 'bearer' || allowBearerBypass) && (
            <ControlledCheckboxField
              description={t('gatewayRoutesPage.authAllowPlatformPatHint')}
              field={{
                ...allowPlatformPATField,
                onChange: (checked: boolean) => {
                  allowPlatformPATField.onChange(checked)
                  onAllowPlatformPATChange?.(checked)
                },
              }}
            >
              {t('gatewayRoutesPage.authAllowPlatformPat')}
            </ControlledCheckboxField>
          )}
          {(authMode === 'platform_sso' || allowPlatformPAT) && (
            <ControlledCheckboxField
              description={t('gatewayRoutesPage.authPassUserHeadersHint')}
              field={passUserHeadersField}
            >
              {t('gatewayRoutesPage.authPassUserHeaders')}
            </ControlledCheckboxField>
          )}
          <Field
            error={errors?.authBypassPathsText?.message}
            hint={t('gatewayRoutesPage.authBypassPathsHint')}
            label={t('gatewayRoutesPage.authBypassPaths')}
          >
            {fieldControl => (
              <Controller
                control={control}
                name="authBypassPathsText"
                rules={{
                  validate: (value, formValues) =>
                    (formValues.authMode !== 'bearer' && formValues.authMode !== 'platform_sso')
                    || validateGatewayBypassPathsText(value || '')
                    || t('gatewayRoutesPage.authBypassPathsInvalid'),
                }}
                render={({ field }) => (
                  <Textarea
                    {...field}
                    {...fieldControl}
                    aria-invalid={Boolean(errors?.authBypassPathsText)}
                    placeholder="/healthz&#10;/api/webhook/"
                    rows={3}
                  />
                )}
              />
            )}
          </Field>
        </div>
      )}
      <ControlledCheckboxField
        description={t('gatewayRoutesPage.enabledHint')}
        field={enabledField}
      >
        {t('gatewayRoutesPage.enabled')}
      </ControlledCheckboxField>
    </>
  )
}
