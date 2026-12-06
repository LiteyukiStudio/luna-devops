import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { TooltipProvider } from '@/components/ui/tooltip'
import i18next from '@/i18n'
import { AIAssistantSettingsPanel } from './ai-assistant-settings-panel'

const mocks = vi.hoisted(() => ({
  getConfigs: vi.fn(),
  listConfigDefinitions: vi.fn(),
  updateConfigs: vi.fn(),
}))

vi.mock('@/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api')>()
  return {
    ...actual,
    api: {
      ...actual.api,
      getConfigs: mocks.getConfigs,
      listConfigDefinitions: mocks.listConfigDefinitions,
      updateConfigs: mocks.updateConfigs,
    },
  }
})

vi.mock('./ai-model-management', () => ({
  AIModelManagement: () => <section data-testid="ai-model-management">AI Models</section>,
}))

const runtimeDefaults = {
  'ai.provider.compatibility': 'auto',
  'ai.provider.prompt_cache_key_mode': 'auto',
  'ai.runtime.provider_timeout_seconds': '300',
  'ai.runtime.max_request_retries': '5',
  'ai.runtime.run_timeout_seconds': '3600',
  'ai.runtime.agent_concurrent_runs': '10',
}

function renderPanel() {
  const queryClient = new QueryClient({ defaultOptions: { mutations: { retry: false }, queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <TooltipProvider>
        <AIAssistantSettingsPanel />
      </TooltipProvider>
    </QueryClientProvider>,
  )
}

describe('aI assistant channel affinity setting', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    localStorage.clear()
    await i18next.changeLanguage('zh-CN')
    mocks.getConfigs.mockResolvedValue({ ...runtimeDefaults })
    mocks.listConfigDefinitions.mockResolvedValue(Object.entries(runtimeDefaults).map(([key, value]) => ({
      default: value,
      key,
      public: false,
      type: key.startsWith('ai.provider.') ? 'select' : 'number',
    })))
    mocks.updateConfigs.mockImplementation(async values => values)
  })

  it('defaults on, exposes its tip, and can be disabled', async () => {
    const user = userEvent.setup()
    renderPanel()

    const affinitySwitch = await screen.findByRole('switch', { name: i18next.t('settings.ai.channelAffinity') })
    expect(affinitySwitch).toBeChecked()
    await waitFor(() => expect(screen.getByRole('button', { name: i18next.t('settings.restoreDefaults') })).toBeEnabled())

    const help = screen.getByRole('button', { name: `${i18next.t('settings.ai.channelAffinity')}${i18next.t('common.helpSuffix')}` })
    await user.hover(help)
    expect(await screen.findByRole('tooltip')).toHaveTextContent(i18next.t('settings.ai.channelAffinityTip'))

    await user.click(affinitySwitch)
    expect(affinitySwitch).not.toBeChecked()
  })

  it('defaults capability-sensitive Provider policies to automatic mode', async () => {
    renderPanel()

    expect(await screen.findByRole('combobox', { name: i18next.t('settings.ai.providerCompatibility') })).toHaveTextContent(i18next.t('settings.ai.providerCompatibilityAuto'))
    expect(screen.getByRole('combobox', { name: i18next.t('settings.ai.promptCacheKeyMode') })).toHaveTextContent(i18next.t('settings.ai.promptCacheKeyModeAuto'))
  })

  it('preserves non-default select values without falsely dirtying the form and lets observability edits save', async () => {
    const user = userEvent.setup()
    localStorage.setItem('luna-settings-ai-observability-open', 'true')
    mocks.getConfigs.mockResolvedValue({
      ...runtimeDefaults,
      'ai.assistant.enabled': 'true',
      'ai.access.mode': 'admins',
      'ai.provider.base_url': 'https://llm.example.com/v1',
      'ai.provider.api_key': 'true',
      'ai.provider.compatibility': 'deepseek',
      'ai.provider.prompt_cache_key_mode': 'disabled',
      'ai.observability.enabled': 'true',
      'ai.observability.prometheus_url': 'http://prometheus:9090',
      'ai.observability.loki_url': 'http://loki:3100',
      'ai.observability.tempo_url': 'http://tempo:3200',
    })

    renderPanel()

    const promInput = await screen.findByDisplayValue('http://prometheus:9090')
    expect(screen.getByRole('combobox', { name: i18next.t('settings.ai.providerCompatibility') })).toHaveTextContent(i18next.t('settings.ai.providerCompatibilityDeepSeek'))
    expect(screen.queryByText(i18next.t('common.unsavedChanges'))).not.toBeInTheDocument()

    await user.clear(promInput)
    await user.type(promInput, 'https://prometheus.example.org')

    const saveButton = await screen.findByRole('button', { name: i18next.t('settings.saveConfig') })
    await waitFor(() => expect(saveButton).toBeEnabled())

    await user.click(saveButton)
    await waitFor(() => expect(mocks.updateConfigs).toHaveBeenCalledWith(expect.objectContaining({
      'ai.access.mode': 'admins',
      'ai.provider.compatibility': 'deepseek',
      'ai.provider.prompt_cache_key_mode': 'disabled',
      'ai.observability.prometheus_url': 'https://prometheus.example.org',
    })))
  })

  it('places model management between basic provider settings and advanced sections, with the floating save bar at the very bottom', async () => {
    const user = userEvent.setup()
    renderPanel()

    const baseUrlInput = await screen.findByPlaceholderText('https://api.example.com/v1')
    const modelSection = screen.getByTestId('ai-model-management')
    const observabilityHeading = screen.getByText(i18next.t('settings.ai.observabilityTitle'))

    expect(baseUrlInput.compareDocumentPosition(modelSection) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(modelSection.compareDocumentPosition(observabilityHeading) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()

    await user.click(screen.getByRole('switch', { name: i18next.t('settings.ai.channelAffinity') }))
    const saveBar = (await screen.findByText(i18next.t('common.unsavedChanges'))).closest('[data-slot="floating-form-save-bar"]')
    expect(saveBar).toBeTruthy()
    expect(observabilityHeading.compareDocumentPosition(saveBar!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })
})
