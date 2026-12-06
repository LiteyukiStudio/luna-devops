import type { AISettingsFormValues } from './ai-assistant-settings'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { FlaskConical, LoaderCircle, RotateCcw } from 'lucide-react'
import { useEffect, useId, useMemo } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { api } from '@/api'
import { ControlledCheckboxField } from '@/components/common/checkbox-field'
import { ErrorState } from '@/components/common/error-state'
import { FloatingFormSaveBar } from '@/components/common/floating-form-save-bar'
import { FormField as Field } from '@/components/common/form-field'
import { HelpTip } from '@/components/common/help-tip'
import { SettingsSkeleton } from '@/components/common/loading-states'
import { PageChromeTools } from '@/components/common/page-chrome'
import { ProgressiveSection } from '@/components/common/progressive-section'
import { StatusBadge } from '@/components/common/status-badge'
import { Surface } from '@/components/common/surface'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { aiSettingsPayload, aiSettingsSchema } from './ai-assistant-settings'
import { AIModelManagement } from './ai-model-management'

type FormValues = AISettingsFormValues

const defaults: FormValues = {
  enabled: false,
  accessMode: 'all_authenticated',
  baseUrl: '',
  apiKey: '',
  apiKeyConfigured: false,
  providerCompatibility: 'auto',
  promptCacheKeyMode: 'auto',
  channelAffinityEnabled: true,
  webProxyEnabled: false,
  webProxyPool: '',
  webProxyPoolConfigured: false,
  providerTimeoutSeconds: 300,
  maxRequestRetries: 5,
  runTimeoutSeconds: 3600,
  agentConcurrentRuns: 10,
  observabilityEnabled: false,
  prometheusUrl: '',
  prometheusToken: '',
  prometheusTokenConfigured: false,
  lokiUrl: '',
  lokiTenantId: '',
  lokiToken: '',
  lokiTokenConfigured: false,
  tempoUrl: '',
  tempoTenantId: '',
  tempoToken: '',
  tempoTokenConfigured: false,
}

const runtimeDefaultFields = [
  ['ai.runtime.provider_timeout_seconds', 'providerTimeoutSeconds'],
  ['ai.runtime.max_request_retries', 'maxRequestRetries'],
  ['ai.runtime.run_timeout_seconds', 'runTimeoutSeconds'],
  ['ai.runtime.agent_concurrent_runs', 'agentConcurrentRuns'],
] as const

export function AIAssistantSettingsPanel() {
  const { t } = useTranslation()
  const settingsFormId = useId()
  const queryClient = useQueryClient()
  const configs = useQuery({ queryKey: ['configs'], queryFn: api.getConfigs })
  const definitions = useQuery({ queryKey: ['config-definitions'], queryFn: api.listConfigDefinitions })
  const form = useForm<FormValues>({ resolver: zodResolver(aiSettingsSchema), mode: 'onChange', defaultValues: defaults })
  const runtimeDefaults = useMemo(() => Object.fromEntries(
    (definitions.data ?? []).map(definition => [definition.key, definition.default]),
  ), [definitions.data])
  const runtimeDefaultsReady = runtimeDefaultFields.every(([configKey]) => Number.isFinite(Number(runtimeDefaults[configKey])))

  useEffect(() => {
    if (!configs.data)
      return
    form.reset(aiSettingsFormValues(configs.data))
  }, [configs.data, form])

  const save = useMutation({
    mutationFn: (values: FormValues) => api.updateConfigs(aiSettingsPayload(values)),
    onSuccess: (values) => {
      queryClient.setQueryData(['configs'], values)
      void queryClient.invalidateQueries({ queryKey: ['ai', 'capabilities'] })
      toast.success(t('settings.ai.saved'))
      form.reset(aiSettingsFormValues(values))
    },
    onError: error => toast.error(error instanceof Error ? error.message : t('settings.ai.saveFailed')),
  })

  const restoreRuntimeDefaults = () => {
    if (!runtimeDefaultsReady)
      return
    const restoredValues = { ...form.getValues() }
    for (const [configKey, fieldName] of runtimeDefaultFields)
      restoredValues[fieldName] = Number(runtimeDefaults[configKey])
    form.reset(restoredValues, { keepDefaultValues: true })
    void form.trigger()
    toast.info(t('settings.ai.defaultsRestored'))
  }

  const submitSettings = form.handleSubmit(values => save.mutate(values))

  const errors = form.formState.errors
  const providerTimeoutSeconds = form.watch('providerTimeoutSeconds')
  const maxRequestRetries = form.watch('maxRequestRetries')
  const runTimeoutSeconds = form.watch('runTimeoutSeconds')
  const agentConcurrentRuns = form.watch('agentConcurrentRuns')
  const webProxyEnabled = form.watch('webProxyEnabled')
  const observabilityEnabled = form.watch('observabilityEnabled')

  return (
    <div className="grid max-w-3xl gap-5">
      {configs.isPending || definitions.isPending
        ? (
            <>
              <SettingsSkeleton />
              <AIModelManagement />
            </>
          )
        : configs.isError || definitions.isError
          ? (
              <>
                <ErrorState
                  description={t('settings.configDefinitionsFailedDescription')}
                  retrying={configs.isFetching || definitions.isFetching}
                  title={t('settings.configDefinitionsFailedTitle')}
                  onRetry={() => {
                    if (configs.isError)
                      void configs.refetch()
                    if (definitions.isError)
                      void definitions.refetch()
                  }}
                />
                <AIModelManagement />
              </>
            )
          : (
              <>
                <PageChromeTools>
                  <Button
                    disabled={!runtimeDefaultsReady || save.isPending}
                    type="button"
                    variant="outline"
                    onClick={restoreRuntimeDefaults}
                  >
                    <RotateCcw aria-hidden="true" className="size-4" />
                    {t('settings.restoreDefaults')}
                  </Button>
                </PageChromeTools>
                <form className="grid gap-5" id={settingsFormId} onSubmit={submitSettings}>
                  <Surface className="grid gap-5 p-6" variant="bordered">
                    <Controller
                      control={form.control}
                      name="enabled"
                      render={({ field }) => <ControlledCheckboxField description={t('settings.ai.enabledHint')} field={field}>{t('settings.ai.enabled')}</ControlledCheckboxField>}
                    />
                    <Field error={errors.accessMode?.message} hint={t('settings.ai.accessModeHint')} label={t('settings.ai.accessMode')} required>
                      {fieldControl => (
                        <Controller
                          control={form.control}
                          name="accessMode"
                          render={({ field }) => (
                            <Select name={field.name} value={field.value} onValueChange={field.onChange}>
                              <SelectTrigger {...fieldControl} ref={field.ref} className="w-full" onBlur={field.onBlur}>
                                <SelectValue />
                              </SelectTrigger>
                              <SelectContent>
                                <SelectItem value="all_authenticated">{t('settings.ai.accessModeAllAuthenticated')}</SelectItem>
                                <SelectItem value="admins">{t('settings.ai.accessModeAdmins')}</SelectItem>
                              </SelectContent>
                            </Select>
                          )}
                        />
                      )}
                    </Field>
                    <div className="grid gap-4 @xl/workspace:grid-cols-2">
                      <Field error={errors.baseUrl?.message} hint={t('settings.ai.baseUrlHint')} label={t('settings.ai.baseUrl')} required>
                        <Input autoComplete="url" placeholder="https://api.example.com/v1" {...form.register('baseUrl')} />
                      </Field>
                      <Field error={errors.providerCompatibility?.message} hint={t('settings.ai.providerCompatibilityHint')} label={t('settings.ai.providerCompatibility')} required>
                        {fieldControl => (
                          <Controller
                            control={form.control}
                            name="providerCompatibility"
                            render={({ field }) => (
                              <Select name={field.name} value={field.value} onValueChange={field.onChange}>
                                <SelectTrigger {...fieldControl} ref={field.ref} aria-label={t('settings.ai.providerCompatibility')} className="w-full" onBlur={field.onBlur}>
                                  <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                  <SelectItem value="auto">{t('settings.ai.providerCompatibilityAuto')}</SelectItem>
                                  <SelectItem value="openai">{t('settings.ai.providerCompatibilityOpenAI')}</SelectItem>
                                  <SelectItem value="deepseek">{t('settings.ai.providerCompatibilityDeepSeek')}</SelectItem>
                                </SelectContent>
                              </Select>
                            )}
                          />
                        )}
                      </Field>
                    </div>
                    <Field error={errors.apiKey?.message} hint={t('settings.ai.apiKeyHint')} label={t('settings.ai.apiKey')} required>
                      <Input autoComplete="off" placeholder={form.getValues('apiKeyConfigured') ? t('settings.ai.secretUnchanged') : 'sk-…'} type="password" {...form.register('apiKey')} />
                    </Field>
                    <Field error={errors.promptCacheKeyMode?.message} hint={t('settings.ai.promptCacheKeyModeHint')} label={t('settings.ai.promptCacheKeyMode')} required>
                      {fieldControl => (
                        <Controller
                          control={form.control}
                          name="promptCacheKeyMode"
                          render={({ field }) => (
                            <Select name={field.name} value={field.value} onValueChange={field.onChange}>
                              <SelectTrigger {...fieldControl} ref={field.ref} aria-label={t('settings.ai.promptCacheKeyMode')} className="w-full" onBlur={field.onBlur}>
                                <SelectValue />
                              </SelectTrigger>
                              <SelectContent>
                                <SelectItem value="auto">{t('settings.ai.promptCacheKeyModeAuto')}</SelectItem>
                                <SelectItem value="enabled">{t('settings.ai.promptCacheKeyModeEnabled')}</SelectItem>
                                <SelectItem value="disabled">{t('settings.ai.promptCacheKeyModeDisabled')}</SelectItem>
                              </SelectContent>
                            </Select>
                          )}
                        />
                      )}
                    </Field>
                    <div className="flex items-center justify-between gap-4">
                      <div className="flex min-w-0 items-center gap-1.5">
                        <span className="text-sm font-medium" id="channel-affinity-label">{t('settings.ai.channelAffinity')}</span>
                        <HelpTip id="channel-affinity-description" label={t('settings.ai.channelAffinity')}>
                          {t('settings.ai.channelAffinityDescription')}
                          {' '}
                          {t('settings.ai.channelAffinityTip')}
                        </HelpTip>
                      </div>
                      <Controller
                        control={form.control}
                        name="channelAffinityEnabled"
                        render={({ field }) => (
                          <Switch
                            aria-describedby="channel-affinity-description"
                            aria-labelledby="channel-affinity-label"
                            checked={field.value}
                            name={field.name}
                            ref={field.ref}
                            onBlur={field.onBlur}
                            onCheckedChange={field.onChange}
                          />
                        )}
                      />
                    </div>
                    <p className="text-sm leading-6 text-muted-foreground">{t('settings.ai.securitySummary')}</p>
                  </Surface>
                </form>
                <AIModelManagement />
                <Surface className="grid gap-5 p-6" variant="bordered">
                  <ProgressiveSection
                    description={t('settings.ai.runtimeDescription')}
                    storageKey="luna-settings-ai-runtime-open"
                    summary={t('settings.ai.runtimeSummary', {
                      providerTimeout: providerTimeoutSeconds,
                      retries: maxRequestRetries,
                      runTimeout: runTimeoutSeconds,
                      concurrency: agentConcurrentRuns,
                    })}
                    title={t('settings.ai.runtimeTitle')}
                  >
                    <div className="grid gap-4 @xl/workspace:grid-cols-2">
                      <Field error={errors.providerTimeoutSeconds?.message} hint={t('settings.ai.providerTimeoutHint')} label={t('settings.ai.providerTimeout')}>
                        <Input form={settingsFormId} max={900} min={1} step={1} type="number" {...form.register('providerTimeoutSeconds', { valueAsNumber: true })} />
                      </Field>
                      <Field error={errors.maxRequestRetries?.message} hint={t('settings.ai.maxRequestRetriesHint')} label={t('settings.ai.maxRequestRetries')}>
                        <Input form={settingsFormId} max={10} min={0} step={1} type="number" {...form.register('maxRequestRetries', { valueAsNumber: true })} />
                      </Field>
                      <Field error={errors.runTimeoutSeconds?.message} hint={t('settings.ai.runTimeoutHint')} label={t('settings.ai.runTimeout')}>
                        <Input form={settingsFormId} max={7200} min={30} step={1} type="number" {...form.register('runTimeoutSeconds', { valueAsNumber: true })} />
                      </Field>
                      <Field error={errors.agentConcurrentRuns?.message} hint={t('settings.ai.agentConcurrentRunsHint')} label={t('settings.ai.agentConcurrentRuns')}>
                        <Input form={settingsFormId} max={100} min={1} step={1} type="number" {...form.register('agentConcurrentRuns', { valueAsNumber: true })} />
                      </Field>
                    </div>
                  </ProgressiveSection>
                  <ProgressiveSection
                    description={t('settings.ai.observabilityDescription')}
                    storageKey="luna-settings-ai-observability-open"
                    summary={observabilityEnabled ? t('settings.ai.observabilitySummaryEnabled') : t('settings.ai.observabilitySummaryDisabled')}
                    title={t('settings.ai.observabilityTitle')}
                  >
                    <Controller
                      control={form.control}
                      name="observabilityEnabled"
                      render={({ field }) => <ControlledCheckboxField description={t('settings.ai.observabilityEnabledHint')} field={field}>{t('settings.ai.observabilityEnabled')}</ControlledCheckboxField>}
                    />
                    <ObservabilitySourceFields form={form} formId={settingsFormId} source="prometheus" />
                    <ObservabilitySourceFields form={form} formId={settingsFormId} source="loki" tenant />
                    <ObservabilitySourceFields form={form} formId={settingsFormId} source="tempo" tenant />
                    <p className="text-xs text-muted-foreground">{t('settings.ai.observabilitySaveWarning')}</p>
                  </ProgressiveSection>
                  <ProgressiveSection
                    description={t('settings.ai.webProxyDescription')}
                    storageKey="luna-settings-ai-web-proxy-open"
                    summary={webProxyEnabled ? t('settings.ai.webProxySummaryEnabled') : t('settings.ai.webProxySummaryDirect')}
                    title={t('settings.ai.webProxyTitle')}
                  >
                    <div className="grid gap-4">
                      <Controller
                        control={form.control}
                        name="webProxyEnabled"
                        render={({ field }) => <ControlledCheckboxField description={t('settings.ai.webProxyEnabledHint')} field={field}>{t('settings.ai.webProxyEnabled')}</ControlledCheckboxField>}
                      />
                      <Field error={errors.webProxyPool?.message} hint={t('settings.ai.webProxyPoolHint')} label={t('settings.ai.webProxyPool')}>
                        <Textarea
                          autoComplete="off"
                          className="min-h-28 font-mono text-sm"
                          form={settingsFormId}
                          placeholder={form.getValues('webProxyPoolConfigured') ? t('settings.ai.secretUnchanged') : 'http://user:password@proxy.example.com:888'}
                          {...form.register('webProxyPool')}
                        />
                      </Field>
                    </div>
                  </ProgressiveSection>
                </Surface>
                <FloatingFormSaveBar
                  open={form.formState.isDirty}
                  pending={save.isPending}
                  saveDisabled={!form.formState.isValid}
                  saveLabel={t('settings.saveConfig')}
                  saveType="button"
                  tone={form.formState.isValid ? 'primary' : 'danger'}
                  onDiscard={() => form.reset(configs.data ? aiSettingsFormValues(configs.data) : defaults)}
                  onSave={() => void submitSettings()}
                />
              </>
            )}
    </div>
  )
}

function aiSettingsFormValues(values: Record<string, string>): FormValues {
  return {
    enabled: values['ai.assistant.enabled'] === 'true',
    accessMode: values['ai.access.mode'] === 'admins' ? 'admins' : 'all_authenticated',
    baseUrl: values['ai.provider.base_url'] ?? '',
    apiKey: '',
    apiKeyConfigured: values['ai.provider.api_key'] === 'true',
    providerCompatibility: providerCompatibilityValue(values['ai.provider.compatibility']),
    promptCacheKeyMode: promptCacheKeyModeValue(values['ai.provider.prompt_cache_key_mode']),
    channelAffinityEnabled: values['ai.provider.channel_affinity_enabled'] !== 'false',
    webProxyEnabled: values['ai.web.proxy_enabled'] === 'true',
    webProxyPool: '',
    webProxyPoolConfigured: values['ai.web.proxy_pool'] === 'true',
    providerTimeoutSeconds: Number(values['ai.runtime.provider_timeout_seconds'] ?? 300),
    maxRequestRetries: Number(values['ai.runtime.max_request_retries'] ?? 5),
    runTimeoutSeconds: Number(values['ai.runtime.run_timeout_seconds'] ?? 3600),
    agentConcurrentRuns: Number(values['ai.runtime.agent_concurrent_runs'] ?? 10),
    observabilityEnabled: values['ai.observability.enabled'] === 'true',
    prometheusUrl: values['ai.observability.prometheus_url'] ?? '',
    prometheusToken: '',
    prometheusTokenConfigured: values['ai.observability.prometheus_token'] === 'true',
    lokiUrl: values['ai.observability.loki_url'] ?? '',
    lokiTenantId: values['ai.observability.loki_tenant_id'] ?? '',
    lokiToken: '',
    lokiTokenConfigured: values['ai.observability.loki_token'] === 'true',
    tempoUrl: values['ai.observability.tempo_url'] ?? '',
    tempoTenantId: values['ai.observability.tempo_tenant_id'] ?? '',
    tempoToken: '',
    tempoTokenConfigured: values['ai.observability.tempo_token'] === 'true',
  }
}

function providerCompatibilityValue(value: string | undefined): FormValues['providerCompatibility'] {
  return value === 'openai' || value === 'deepseek' ? value : 'auto'
}

function promptCacheKeyModeValue(value: string | undefined): FormValues['promptCacheKeyMode'] {
  return value === 'enabled' || value === 'disabled' ? value : 'auto'
}

function ObservabilitySourceFields({ form, formId, source, tenant = false }: { form: ReturnType<typeof useForm<FormValues>>, formId: string, source: 'prometheus' | 'loki' | 'tempo', tenant?: boolean }) {
  const { t } = useTranslation()
  const urlField = `${source}Url` as const
  const tokenField = `${source}Token` as const
  const configuredField = `${source}TokenConfigured` as const
  const tenantField = `${source}TenantId` as 'lokiTenantId' | 'tempoTenantId'
  const errors = form.formState.errors
  const test = useMutation({
    mutationFn: () => api.testAgentObservabilitySource({
      source,
      url: form.getValues(urlField).trim(),
      token: form.getValues(tokenField).trim() || undefined,
      tenantId: tenant ? form.getValues(tenantField).trim() || undefined : undefined,
    }),
  })
  return (
    <div className="grid gap-4 border-t border-border pt-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm font-medium">{t(`settings.ai.observabilitySources.${source}`)}</p>
        <div className="flex items-center gap-2">
          {test.data && (
            <StatusBadge tone={test.data.reachable ? (test.data.dataAvailable ? 'success' : 'warning') : 'danger'}>
              {t(`settings.ai.observabilityTestCodes.${test.data.code.split('.').at(-1)}`, { defaultValue: test.data.code })}
              {' '}
              ·
              {test.data.latencyMs}
              {' '}
              ms
            </StatusBadge>
          )}
          {test.isError && <StatusBadge tone="danger">{t('settings.ai.observabilityTestFailed')}</StatusBadge>}
          <Button disabled={!form.watch(urlField) || test.isPending} size="sm" type="button" variant="outline" onClick={() => test.mutate()}>
            {test.isPending ? <LoaderCircle className="size-4 animate-spin" /> : <FlaskConical className="size-4" />}
            {t('settings.ai.observabilityTest')}
          </Button>
        </div>
      </div>
      <div className="grid gap-4 @xl/workspace:grid-cols-2">
        <Field error={errors[urlField]?.message} hint={t('settings.ai.observabilityUrlHint')} label={t('settings.ai.observabilityUrl')} required={form.watch('observabilityEnabled')}>
          <Input autoComplete="url" form={formId} placeholder={`http://${source}:${source === 'prometheus' ? '9090' : source === 'loki' ? '3100' : '3200'}`} {...form.register(urlField)} />
        </Field>
        {tenant && <Field label={t('settings.ai.observabilityTenantId')}><Input autoComplete="off" form={formId} {...form.register(tenantField)} /></Field>}
        <Field hint={t('settings.ai.observabilityTokenHint')} label={t('settings.ai.observabilityToken')}>
          <Input autoComplete="off" form={formId} placeholder={form.getValues(configuredField) ? t('settings.ai.secretUnchanged') : ''} type="password" {...form.register(tokenField)} />
        </Field>
      </div>
    </div>
  )
}
