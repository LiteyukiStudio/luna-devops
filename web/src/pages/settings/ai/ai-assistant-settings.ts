import i18next from 'i18next'
import { z } from 'zod'

function httpUrlSchema(messageKey: string) {
  return z.string().superRefine((value, context) => {
    const trimmed = value.trim()
    if (!trimmed)
      return
    try {
      const parsed = new URL(trimmed)
      if (['http:', 'https:'].includes(parsed.protocol) && parsed.hostname && !parsed.username && !parsed.password && !parsed.search && !parsed.hash)
        return
    }
    catch {
      // Fall through to report localized URL validation error.
    }
    context.addIssue({ code: 'custom', message: i18next.t(messageKey) })
  })
}

const observabilityUrl = httpUrlSchema('settings.ai.observabilityUrlInvalid')

function boundedInt(min: number, max: number, messageKey: string) {
  // 校验文案在校验时按当前语言求值，切换语言后新的错误提示随之生效。
  const error = () => i18next.t(messageKey, { min, max })
  return z.number({ error }).int({ error }).min(min, { error }).max(max, { error })
}

export const aiSettingsSchema = z.object({
  enabled: z.boolean(),
  accessMode: z.enum(['all_authenticated', 'admins']),
  baseUrl: httpUrlSchema('settings.ai.baseUrlInvalid'),
  apiKey: z.string(),
  apiKeyConfigured: z.boolean(),
  providerCompatibility: z.enum(['auto', 'openai', 'deepseek']),
  promptCacheKeyMode: z.enum(['auto', 'enabled', 'disabled']),
  channelAffinityEnabled: z.boolean(),
  webProxyEnabled: z.boolean(),
  webProxyPool: z.string().superRefine((value, context) => {
    const entries = value.split(/\r?\n/).map(item => item.trim()).filter(Boolean)
    if (entries.length > 16) {
      context.addIssue({ code: 'custom', message: i18next.t('settings.ai.webProxyPoolInvalid') })
      return
    }
    for (const entry of entries) {
      try {
        const parsed = new URL(entry)
        if (!['http:', 'https:'].includes(parsed.protocol) || !parsed.hostname || parsed.search || parsed.hash || (parsed.pathname && parsed.pathname !== '/'))
          throw new Error('invalid proxy')
      }
      catch {
        context.addIssue({ code: 'custom', message: i18next.t('settings.ai.webProxyPoolInvalid') })
        return
      }
    }
  }),
  webProxyPoolConfigured: z.boolean(),
  providerTimeoutSeconds: z.number({ error: () => i18next.t('settings.ai.providerTimeoutInvalid') })
    .int({ error: () => i18next.t('settings.ai.providerTimeoutInvalid') })
    .min(1, { error: () => i18next.t('settings.ai.providerTimeoutInvalid') })
    .max(900, { error: () => i18next.t('settings.ai.providerTimeoutInvalid') }),
  maxRequestRetries: boundedInt(0, 10, 'settings.ai.maxRequestRetriesInvalid'),
  runTimeoutSeconds: z.number({ error: () => i18next.t('settings.ai.runTimeoutInvalid') })
    .int({ error: () => i18next.t('settings.ai.runTimeoutInvalid') })
    .min(30, { error: () => i18next.t('settings.ai.runTimeoutInvalid') })
    .max(7200, { error: () => i18next.t('settings.ai.runTimeoutInvalid') }),
  agentConcurrentRuns: z.number({ error: () => i18next.t('settings.ai.agentConcurrentRunsInvalid') })
    .int({ error: () => i18next.t('settings.ai.agentConcurrentRunsInvalid') })
    .min(1, { error: () => i18next.t('settings.ai.agentConcurrentRunsInvalid') })
    .max(100, { error: () => i18next.t('settings.ai.agentConcurrentRunsInvalid') }),
  observabilityEnabled: z.boolean(),
  prometheusUrl: observabilityUrl,
  prometheusToken: z.string(),
  prometheusTokenConfigured: z.boolean(),
  lokiUrl: observabilityUrl,
  lokiTenantId: z.string(),
  lokiToken: z.string(),
  lokiTokenConfigured: z.boolean(),
  tempoUrl: observabilityUrl,
  tempoTenantId: z.string(),
  tempoToken: z.string(),
  tempoTokenConfigured: z.boolean(),
}).superRefine((value, context) => {
  if (value.enabled) {
    if (!value.baseUrl.trim())
      context.addIssue({ code: 'custom', path: ['baseUrl'], message: i18next.t('settings.ai.baseUrlRequired') })
    if (!value.apiKey.trim() && !value.apiKeyConfigured)
      context.addIssue({ code: 'custom', path: ['apiKey'], message: i18next.t('settings.ai.apiKeyRequired') })
  }
  if (value.webProxyEnabled && !value.webProxyPool.trim() && !value.webProxyPoolConfigured)
    context.addIssue({ code: 'custom', path: ['webProxyPool'], message: i18next.t('settings.ai.webProxyPoolRequired') })
  if (value.observabilityEnabled) {
    for (const field of ['prometheusUrl', 'lokiUrl', 'tempoUrl'] as const) {
      if (!value[field].trim())
        context.addIssue({ code: 'custom', path: [field], message: i18next.t('settings.ai.observabilityUrlRequired') })
    }
  }
})

export type AISettingsFormValues = z.infer<typeof aiSettingsSchema>

export function aiSettingsPayload(values: AISettingsFormValues) {
  const payload: Record<string, unknown> = {
    'ai.assistant.enabled': values.enabled,
    'ai.access.mode': values.accessMode,
    'ai.provider.base_url': values.baseUrl.trim(),
    'ai.provider.compatibility': values.providerCompatibility,
    'ai.provider.prompt_cache_key_mode': values.promptCacheKeyMode,
    'ai.provider.channel_affinity_enabled': values.channelAffinityEnabled,
    'ai.web.proxy_enabled': values.webProxyEnabled,
    'ai.runtime.provider_timeout_seconds': values.providerTimeoutSeconds,
    'ai.runtime.max_request_retries': values.maxRequestRetries,
    'ai.runtime.run_timeout_seconds': values.runTimeoutSeconds,
    'ai.runtime.agent_concurrent_runs': values.agentConcurrentRuns,
    'ai.observability.enabled': values.observabilityEnabled,
    'ai.observability.prometheus_url': values.prometheusUrl.trim(),
    'ai.observability.loki_url': values.lokiUrl.trim(),
    'ai.observability.loki_tenant_id': values.lokiTenantId.trim(),
    'ai.observability.tempo_url': values.tempoUrl.trim(),
    'ai.observability.tempo_tenant_id': values.tempoTenantId.trim(),
  }
  if (values.apiKey.trim())
    payload['ai.provider.api_key'] = values.apiKey.trim()
  if (values.webProxyPool.trim())
    payload['ai.web.proxy_pool'] = values.webProxyPool.trim()
  if (values.prometheusToken.trim())
    payload['ai.observability.prometheus_token'] = values.prometheusToken.trim()
  if (values.lokiToken.trim())
    payload['ai.observability.loki_token'] = values.lokiToken.trim()
  if (values.tempoToken.trim())
    payload['ai.observability.tempo_token'] = values.tempoToken.trim()
  return payload
}
