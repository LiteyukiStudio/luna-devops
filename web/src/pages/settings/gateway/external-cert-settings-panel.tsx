import type { PlatformExternalCertSettingsPayload } from '@/api/types'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { PlugZap, Save } from 'lucide-react'
import { useEffect, useMemo } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'
import { api } from '@/api'
import { ErrorState } from '@/components/common/error-state'
import { FormField as Field } from '@/components/common/form-field'
import { SettingsSkeleton } from '@/components/common/loading-states'
import { Section } from '@/components/common/section'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'

interface ExternalCertFormValues {
  enabled: boolean
  baseUrl: string
  signingSecret: string
  clearSigningSecret: boolean
  timeoutSeconds: number
  cooldownSeconds: number
  forceCooldownSeconds: number
}

const defaultValues: ExternalCertFormValues = {
  enabled: false,
  baseUrl: '',
  signingSecret: '',
  clearSigningSecret: false,
  timeoutSeconds: 5,
  cooldownSeconds: 60,
  forceCooldownSeconds: 300,
}

export function ExternalCertSettingsPanel() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()

  const schema = useMemo(() => z.object({
    enabled: z.boolean(),
    baseUrl: z.string(),
    signingSecret: z.string(),
    clearSigningSecret: z.boolean(),
    timeoutSeconds: z.number().int().min(1).max(60),
    cooldownSeconds: z.number().int().min(0).max(86400),
    forceCooldownSeconds: z.number().int().min(0).max(86400),
  }).superRefine((val, ctx) => {
    const trimmed = val.baseUrl.trim()
    if (val.enabled && !trimmed) {
      ctx.addIssue({ code: z.ZodIssueCode.custom, message: t('settings.externalCert.baseUrlRequired'), path: ['baseUrl'] })
      return
    }
    if (trimmed && !/^https?:\/\/[^/\s?#]+/.test(trimmed)) {
      ctx.addIssue({ code: z.ZodIssueCode.custom, message: t('settings.externalCert.baseUrlInvalid'), path: ['baseUrl'] })
    }
  }), [t])

  const form = useForm<ExternalCertFormValues>({
    defaultValues,
    mode: 'onChange',
    resolver: zodResolver(schema),
  })

  const settingsQuery = useQuery({
    queryKey: ['platform-external-cert-settings'],
    queryFn: api.getPlatformExternalCertSettings,
  })

  useEffect(() => {
    if (!settingsQuery.data)
      return
    form.reset({
      enabled: settingsQuery.data.enabled,
      baseUrl: settingsQuery.data.baseUrl,
      signingSecret: '',
      clearSigningSecret: false,
      timeoutSeconds: settingsQuery.data.timeoutSeconds,
      cooldownSeconds: settingsQuery.data.cooldownSeconds,
      forceCooldownSeconds: settingsQuery.data.forceCooldownSeconds,
    })
  }, [form, settingsQuery.data])

  const save = useMutation({
    mutationFn: (values: ExternalCertFormValues) => {
      const payload: PlatformExternalCertSettingsPayload = {
        enabled: values.enabled,
        baseUrl: values.baseUrl.trim(),
        timeoutSeconds: Math.trunc(values.timeoutSeconds),
        cooldownSeconds: Math.trunc(values.cooldownSeconds),
        forceCooldownSeconds: Math.trunc(values.forceCooldownSeconds),
        ...(values.clearSigningSecret
          ? { clearSigningSecret: true }
          : values.signingSecret.trim()
            ? { signingSecret: values.signingSecret.trim() }
            : {}),
      }
      return api.updatePlatformExternalCertSettings(payload)
    },
    onSuccess: (updated) => {
      queryClient.setQueryData(['platform-external-cert-settings'], updated)
      form.reset({
        enabled: updated.enabled,
        baseUrl: updated.baseUrl,
        signingSecret: '',
        clearSigningSecret: false,
        timeoutSeconds: updated.timeoutSeconds,
        cooldownSeconds: updated.cooldownSeconds,
        forceCooldownSeconds: updated.forceCooldownSeconds,
      })
      toast.success(t('settings.externalCert.saved'))
    },
    onError: error => toast.error(error.message),
  })

  const testConnection = useMutation({
    mutationFn: api.testPlatformExternalCertSettings,
    onSuccess: () => toast.success(t('settings.externalCert.testSucceeded')),
    onError: error => toast.error(error.message),
  })

  if (settingsQuery.isPending)
    return <SettingsSkeleton />

  if (settingsQuery.isError) {
    return (
      <ErrorState
        description={t('settings.externalCert.loadFailedDescription')}
        retrying={settingsQuery.isFetching}
        title={t('settings.externalCert.loadFailedTitle')}
        onRetry={() => void settingsQuery.refetch()}
      />
    )
  }

  const secretSet = Boolean(settingsQuery.data?.signingSecretSet)
  const clearSecret = form.watch('clearSigningSecret')
  const isDirty = form.formState.isDirty

  return (
    <div className="max-w-3xl">
      <Section
        description={t('settings.externalCert.description')}
        title={t('settings.externalCert.title')}
        variant="bordered"
      >
        <form className="grid gap-4" onSubmit={form.handleSubmit(values => save.mutate(values))}>
          <div className="flex items-center justify-between gap-4 rounded-lg border border-border px-4 py-3">
            <div className="grid gap-0.5">
              <div className="text-sm font-medium">{t('settings.externalCert.enabled')}</div>
              <p className="text-xs text-muted-foreground">{t('settings.externalCert.enabledHint')}</p>
            </div>
            <Controller
              control={form.control}
              name="enabled"
              render={({ field }) => (
                <Switch
                  aria-label={t('settings.externalCert.enabled')}
                  checked={field.value}
                  onCheckedChange={field.onChange}
                />
              )}
            />
          </div>

          <Field
            error={form.formState.errors.baseUrl?.message}
            hint={t('settings.externalCert.baseUrlHint')}
            label={t('settings.externalCert.baseUrl')}
          >
            <Input
              {...form.register('baseUrl')}
              aria-invalid={Boolean(form.formState.errors.baseUrl)}
              placeholder="https://cert-bridge.internal.example.com"
            />
          </Field>

          <Field
            hint={secretSet ? t('settings.externalCert.signingSecretConfiguredHint') : t('settings.externalCert.signingSecretHint')}
            label={t('settings.externalCert.signingSecret')}
          >
            <Input
              {...form.register('signingSecret')}
              autoComplete="new-password"
              disabled={clearSecret}
              placeholder={secretSet ? '••••••••' : ''}
              type="password"
            />
          </Field>

          {secretSet && (
            <label className="flex items-center gap-2 text-sm text-muted-foreground">
              <Controller
                control={form.control}
                name="clearSigningSecret"
                render={({ field }) => (
                  <Checkbox
                    checked={field.value}
                    onCheckedChange={checked => field.onChange(Boolean(checked))}
                  />
                )}
              />
              <span>{t('settings.externalCert.clearSigningSecret')}</span>
            </label>
          )}

          <div className="grid gap-4 md:grid-cols-3">
            <Field error={form.formState.errors.timeoutSeconds?.message} label={t('settings.externalCert.timeoutSeconds')}>
              <Input
                {...form.register('timeoutSeconds', { valueAsNumber: true })}
                max={60}
                min={1}
                type="number"
              />
            </Field>
            <Field error={form.formState.errors.cooldownSeconds?.message} label={t('settings.externalCert.cooldownSeconds')}>
              <Input
                {...form.register('cooldownSeconds', { valueAsNumber: true })}
                max={86400}
                min={0}
                type="number"
              />
            </Field>
            <Field error={form.formState.errors.forceCooldownSeconds?.message} label={t('settings.externalCert.forceCooldownSeconds')}>
              <Input
                {...form.register('forceCooldownSeconds', { valueAsNumber: true })}
                max={86400}
                min={0}
                type="number"
              />
            </Field>
          </div>

          <div className="flex flex-wrap items-center justify-end gap-2 border-t border-border pt-4">
            <Button
              disabled={testConnection.isPending || isDirty || !settingsQuery.data?.baseUrl}
              title={isDirty ? t('settings.externalCert.saveBeforeTest') : undefined}
              type="button"
              variant="outline"
              onClick={() => testConnection.mutate()}
            >
              <PlugZap className="size-4" />
              {t('settings.externalCert.testConnection')}
            </Button>
            <Button disabled={save.isPending || !form.formState.isValid} type="submit">
              <Save className="size-4" />
              {t('settings.saveConfig')}
            </Button>
          </div>
        </form>
      </Section>
    </div>
  )
}
