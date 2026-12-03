import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Save } from 'lucide-react'
import { useEffect } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { api } from '@/api'
import { ControlledCheckboxField } from '@/components/common/checkbox-field'
import { FormField as Field } from '@/components/common/form-field'
import { Section } from '@/components/common/section'
import { StatusBadge } from '@/components/common/status-badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

const TURNSTILE_ENABLED_KEY = 'security.captcha.turnstile.enabled'
const TURNSTILE_SITE_KEY = 'security.captcha.turnstile.siteKey'
const TURNSTILE_SECRET_KEY = 'security.captcha.turnstile.secretKey'

interface TurnstileFormValues {
  enabled: boolean
  siteKey: string
  secretKey: string
}

export interface TurnstileCaptchaSettingsSectionProps {
  values: Record<string, string>
}

export function TurnstileCaptchaSettingsSection({ values }: TurnstileCaptchaSettingsSectionProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const configuredSecret = values[TURNSTILE_SECRET_KEY] === 'true'
  const initialEnabled = values[TURNSTILE_ENABLED_KEY] === 'true'
  const initialSiteKey = values[TURNSTILE_SITE_KEY] ?? ''

  const form = useForm<TurnstileFormValues>({
    mode: 'onChange',
    defaultValues: {
      enabled: initialEnabled,
      siteKey: initialSiteKey,
      secretKey: '',
    },
  })

  useEffect(() => {
    if (form.formState.isDirty)
      return
    form.reset({
      enabled: initialEnabled,
      siteKey: initialSiteKey,
      secretKey: '',
    })
  }, [form, initialEnabled, initialSiteKey])

  const save = useMutation({
    mutationFn: (input: TurnstileFormValues) => {
      const payload: Record<string, unknown> = {
        [TURNSTILE_ENABLED_KEY]: input.enabled ? 'true' : 'false',
        [TURNSTILE_SITE_KEY]: input.siteKey.trim(),
      }
      if (input.secretKey.trim() !== '')
        payload[TURNSTILE_SECRET_KEY] = input.secretKey.trim()
      return api.updateConfigs(payload)
    },
    onSuccess: (result) => {
      toast.success(t('settings.captcha.saved'))
      queryClient.setQueryData(['configs'], result)
      queryClient.invalidateQueries({ queryKey: ['configs'] })
      queryClient.invalidateQueries({ queryKey: ['public-configs'] })
      form.reset({
        enabled: result[TURNSTILE_ENABLED_KEY] === 'true',
        siteKey: result[TURNSTILE_SITE_KEY] ?? '',
        secretKey: '',
      })
    },
    onError: error => toast.error(error.message),
  })

  const enabled = form.watch('enabled')
  const siteKey = form.watch('siteKey')
  const secretKey = form.watch('secretKey')
  const missingRequiredKeys = enabled && (siteKey.trim() === '' || (!configuredSecret && secretKey.trim() === ''))

  const onSubmit = form.handleSubmit((formValues) => {
    if (formValues.enabled && (formValues.siteKey.trim() === '' || (!configuredSecret && formValues.secretKey.trim() === ''))) {
      toast.error(t('settings.captcha.requireKeysError'))
      return
    }
    save.mutate(formValues)
  })

  return (
    <Section
      description={t('settings.captcha.description')}
      title={t('settings.captcha.title')}
      tools={(
        <StatusBadge tone={configuredSecret ? 'success' : 'neutral'}>
          {configuredSecret ? t('settings.captcha.configured') : t('settings.captcha.notConfigured')}
        </StatusBadge>
      )}
      variant="bordered"
    >
      <form className="grid gap-4" onSubmit={onSubmit}>
        <Controller
          control={form.control}
          name="enabled"
          render={({ field }) => (
            <ControlledCheckboxField description={t('settings.captcha.enabledHint')} field={field}>
              {t('settings.captcha.enabled')}
            </ControlledCheckboxField>
          )}
        />
        <Field hint={t('settings.captcha.siteKeyHint')} label={t('settings.captcha.siteKey')}>
          <Input
            autoComplete="off"
            placeholder={t('settings.captcha.siteKeyPlaceholder')}
            {...form.register('siteKey')}
          />
        </Field>
        <Field hint={t('settings.captcha.secretKeyHint')} label={t('settings.captcha.secretKey')}>
          <Input
            autoComplete="new-password"
            placeholder={configuredSecret ? t('settings.captcha.secretKeyKeepPlaceholder') : t('settings.captcha.secretKeyPlaceholder')}
            type="password"
            {...form.register('secretKey')}
          />
        </Field>
        {missingRequiredKeys && (
          <p className="text-sm text-danger-text">{t('settings.captcha.requireKeysError')}</p>
        )}
        <div className="flex justify-end">
          <Button disabled={save.isPending || !form.formState.isDirty || missingRequiredKeys} type="submit">
            <Save size={16} />
            {t('settings.captcha.save')}
          </Button>
        </div>
      </form>
    </Section>
  )
}
