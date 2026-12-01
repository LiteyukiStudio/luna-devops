import type { ComponentProps } from 'react'
import type { AIAssistantRuntimeValue } from './ai-assistant/runtime-context'
import type { Application, AppTemplate, CurrentUser, Project, SearchResponse } from '@/api'
import type { SessionContextValue } from '@/app/session-context'
import type { ThemeContextValue } from '@/app/theme-context'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Boxes, LayoutDashboard } from 'lucide-react'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { SessionContext } from '@/app/session-context'
import { ThemeContext } from '@/app/theme-context'
import i18next from '@/i18n'
import { AIAssistantRuntimeContext } from './ai-assistant/runtime-context'
import { CommandPalette } from './command-palette'
import {
  parseInlineTemplateQuery,
  readCommandPaletteRecents,
  recordCommandPaletteRecent,
  resolveRoutePaletteContext,
} from './command-palette-model'

const mocks = vi.hoisted(() => ({
  listApplications: vi.fn(),
  listAppTemplates: vi.fn(),
  listProjects: vi.fn(),
  searchPlatformResources: vi.fn(),
  setMode: vi.fn(),
}))

vi.mock('@/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api')>()
  return {
    ...actual,
    api: {
      ...actual.api,
      listApplications: mocks.listApplications,
      listAppTemplates: mocks.listAppTemplates,
      listProjects: mocks.listProjects,
      searchPlatformResources: mocks.searchPlatformResources,
    },
  }
})

describe('command palette', () => {
  beforeAll(() => {
    // cmdk 会把选中项滚动到可见区域，jsdom 未实现该方法。
    Element.prototype.scrollIntoView = vi.fn()
  })

  beforeEach(async () => {
    vi.clearAllMocks()
    window.localStorage.clear()
    await i18next.changeLanguage('en-US')
    mocks.listProjects.mockResolvedValue([projectFixture()])
    mocks.listApplications.mockResolvedValue([applicationFixture()])
    mocks.listAppTemplates.mockResolvedValue([templateFixture()])
    mocks.searchPlatformResources.mockResolvedValue({
      query: '',
      visibility: 'related',
      items: [],
    } satisfies SearchResponse)
  })

  it('opens from the shortcut, closes with Escape, and ignores the shortcut inside editors', async () => {
    const user = userEvent.setup()
    renderPalette()

    fireEvent.keyDown(document.body, { key: 'k', metaKey: true })
    const dialog = await screen.findByRole('dialog', { name: 'Command palette' })
    expect(within(dialog).getByRole('combobox', { name: 'Command palette' })).toHaveFocus()

    await user.keyboard('{Escape}')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    const editor = document.createElement('div')
    editor.className = 'cm-editor'
    const content = document.createElement('div')
    content.tabIndex = 0
    editor.append(content)
    document.body.append(editor)
    fireEvent.keyDown(content, { ctrlKey: true, key: 'k' })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    editor.remove()
  })

  it('filters commands and navigates to pages including keyword aliases like PAT and Feishu', async () => {
    const user = userEvent.setup()
    renderPalette()

    await user.click(screen.getByRole('button', { name: 'Quick jump…' }))
    const dialog = await screen.findByRole('dialog', { name: 'Command palette' })
    expect(within(dialog).queryByRole('option', { name: 'Global Settings' })).not.toBeInTheDocument()

    const combobox = within(dialog).getByRole('combobox')
    await user.type(combobox, 'regis')
    expect(within(dialog).getByRole('option', { name: 'Registries' })).toBeInTheDocument()
    expect(within(dialog).queryByRole('option', { name: 'Dashboard' })).not.toBeInTheDocument()

    await user.keyboard('{Enter}')
    expect(await screen.findByTestId('location')).toHaveTextContent('/registries')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Quick jump…' }))
    const reopened = await screen.findByRole('dialog', { name: 'Command palette' })
    expect(within(reopened).getByTestId('command-palette-context-chip')).toHaveTextContent('Registries')
    const reopenedInput = within(reopened).getByRole('combobox')
    await user.type(reopenedInput, '{Backspace}feishu')
    expect(within(reopened).queryByTestId('command-palette-context-chip')).not.toBeInTheDocument()
    await user.click(within(reopened).getByRole('option', { name: 'Notification Channels' }))
    expect(await screen.findByTestId('location')).toHaveTextContent('/notification-channels')
  })

  it('lists project spaces and applications of the current project space', async () => {
    const user = userEvent.setup()
    renderPalette(['/projects/prj_1'], { permissions: ['user.manage'] })

    expect(mocks.listProjects).not.toHaveBeenCalled()
    await user.click(screen.getByRole('button', { name: 'Quick jump…' }))
    const dialog = await screen.findByRole('dialog', { name: 'Command palette' })
    expect(await within(dialog).findByRole('group', { name: 'Applications in Blog' })).toBeInTheDocument()
    expect(within(dialog).getByRole('option', { name: 'Global Settings' })).toBeInTheDocument()
    expect(mocks.listApplications).toHaveBeenCalledWith('prj_1')

    const appGroup = within(dialog).getByRole('group', { name: 'Applications in Blog' })
    await user.click(within(appGroup).getByRole('option', { name: /^Web/ }))
    expect(await screen.findByTestId('location')).toHaveTextContent('/projects/prj_1/apps/app_web')
  })

  it('lists the sections of the current project space supplied by the layout', async () => {
    const user = userEvent.setup()
    renderPalette(['/projects/prj_1/apps/app_web'], {}, [
      { icon: LayoutDashboard, label: 'Overview', to: '/projects/prj_1' },
      { icon: Boxes, label: 'Shared config', to: '/projects/prj_1?tab=shared-config' },
    ])

    await user.click(screen.getByRole('button', { name: 'Quick jump…' }))
    const dialog = await screen.findByRole('dialog', { name: 'Command palette' })
    const sections = await within(dialog).findByRole('group', { name: 'Sections in Blog' })
    expect(within(sections).getAllByRole('option').map(option => option.textContent)).toEqual(['Overview', 'Shared config'])

    await user.click(within(sections).getByRole('option', { name: 'Shared config' }))
    expect(await screen.findByTestId('location')).toHaveTextContent('/projects/prj_1?tab=shared-config')
  })

  it('runs existing actions', async () => {
    const user = userEvent.setup()
    renderPalette()

    await user.click(screen.getByRole('button', { name: 'Quick jump…' }))
    await user.click(await screen.findByRole('option', { name: 'Toggle light/dark theme' }))
    expect(mocks.setMode).toHaveBeenCalledWith('dark')

    await user.click(screen.getByRole('button', { name: 'Quick jump…' }))
    await user.click(await screen.findByRole('option', { name: 'Create project space' }))
    expect(await screen.findByTestId('location')).toHaveTextContent('/projects?create=1')
  })

  it('searches cross-project resources via unified API, supports scope chips, and deep-links to target tabs', async () => {
    const user = userEvent.setup()
    mocks.searchPlatformResources.mockResolvedValue({
      query: 'pay.alpha',
      visibility: 'related',
      items: [
        {
          type: 'gateway_route',
          id: 'gwr_pay',
          title: 'pay.alpha.example.com/v1',
          subtitle: 'auto-https',
          identifier: '/v1',
          related: true,
          projectId: 'prj_2',
          projectName: 'Commerce',
          applicationId: 'app_checkout',
          applicationName: 'Checkout API',
          updatedAt: '2026-11-13T08:00:00Z',
        },
        {
          type: 'deployment_target',
          id: 'dplt_prod',
          title: 'Production',
          subtitle: 'ghcr.io/liteyuki/checkout:2.4.1',
          identifier: 'production',
          related: true,
          projectId: 'prj_2',
          projectName: 'Commerce',
          applicationId: 'app_checkout',
          applicationName: 'Checkout API',
          updatedAt: '2026-11-13T08:00:00Z',
        },
      ],
    } satisfies SearchResponse)

    renderPalette()
    await user.click(screen.getByRole('button', { name: 'Quick jump…' }))
    const dialog = await screen.findByRole('dialog', { name: 'Command palette' })

    await user.click(within(dialog).getByRole('button', { name: 'Domains' }))
    await user.type(within(dialog).getByRole('combobox'), 'pay.alpha')

    await waitFor(() => {
      expect(mocks.searchPlatformResources).toHaveBeenCalledWith(
        expect.objectContaining({
          q: 'pay.alpha',
          types: ['gateway_route'],
          visibility: undefined,
        }),
        expect.any(AbortSignal),
      )
    })

    const domainGroup = await within(dialog).findByRole('group', { name: 'Domains & gateway routes' })
    await user.click(within(domainGroup).getByRole('option', { name: /pay\.alpha\.example\.com\/v1/ }))
    expect(await screen.findByTestId('location')).toHaveTextContent('/projects/prj_2/apps/app_checkout?tab=gateway')
  })

  it('allows platform administrators to toggle all-spaces visibility and marks global hits', async () => {
    const user = userEvent.setup()
    mocks.searchPlatformResources.mockResolvedValue({
      query: 'shadow',
      visibility: 'all',
      items: [
        {
          type: 'application',
          id: 'app_shadow',
          title: 'Shadow Worker',
          identifier: 'shadow-worker',
          related: false,
          projectId: 'prj_other',
          projectName: 'Other Space',
          applicationId: 'app_shadow',
          applicationName: 'Shadow Worker',
          updatedAt: '2026-11-13T08:00:00Z',
        },
      ],
    } satisfies SearchResponse)

    renderPalette(['/dashboard'], { role: 'platform_admin', permissions: ['user.manage'] })
    await user.click(screen.getByRole('button', { name: 'Quick jump…' }))
    const dialog = await screen.findByRole('dialog', { name: 'Command palette' })

    const allSpacesBtn = within(dialog).getByRole('button', { name: 'All spaces' })
    await user.click(allSpacesBtn)
    await user.type(within(dialog).getByRole('combobox'), 'shadow')

    await waitFor(() => {
      expect(mocks.searchPlatformResources).toHaveBeenCalledWith(
        expect.objectContaining({
          q: 'shadow',
          visibility: 'all',
        }),
        expect.any(AbortSignal),
      )
    })

    const appOption = await within(dialog).findByRole('option', { name: /Shadow Worker/ })
    expect(within(appOption).getByText('Global')).toBeInTheDocument()
  })

  it('isolates recent visits by userId and offers Luna Assistant handoff when enabled', async () => {
    recordCommandPaletteRecent('usr_other', {
      key: 'project:prj_secret',
      kind: 'project',
      id: 'prj_secret',
      label: 'Secret Space',
      to: '/projects/prj_secret',
    })
    recordCommandPaletteRecent('usr_1', {
      key: 'application:app_pay',
      kind: 'application',
      id: 'app_pay',
      projectId: 'prj_2',
      label: 'Checkout Service',
      sublabel: 'Commerce',
      to: '/projects/prj_2/apps/app_pay',
    })
    expect(readCommandPaletteRecents('usr_1').map(item => item.id)).toEqual(['app_pay'])

    const onDraftChange = vi.fn()
    const openAssistant = vi.fn()
    const user = userEvent.setup()

    renderPalette(['/dashboard'], {}, undefined, {
      enabled: true,
      openAssistant,
      onDraftChange,
    })

    await user.click(screen.getByRole('button', { name: 'Quick jump…' }))
    const dialog = await screen.findByRole('dialog', { name: 'Command palette' })

    const recentGroup = within(dialog).getByRole('group', { name: 'Recent' })
    expect(within(recentGroup).getByRole('option', { name: /Checkout Service/ })).toBeInTheDocument()
    expect(within(dialog).queryByText('Secret Space')).not.toBeInTheDocument()

    await user.type(within(dialog).getByRole('combobox'), 'why is pod crashing')
    const askOption = await within(dialog).findByRole('option', { name: /Ask Luna Assistant about "why is pod crashing"/ })
    await user.click(askOption)

    expect(onDraftChange).toHaveBeenCalledWith('why is pod crashing')
    expect(await screen.findByTestId('location')).toHaveTextContent('/ai-assistant')
  })

  it('injects removable route context chips and resets back to global search via Backspace or clear button', async () => {
    expect(resolveRoutePaletteContext('/app-templates')).toBe('app_template')
    expect(resolveRoutePaletteContext('/projects')).toBe('project')
    expect(resolveRoutePaletteContext('/projects/prj_1')).toBeNull()
    expect(resolveRoutePaletteContext('/clusters')).toBe('runtime_cluster')
    expect(resolveRoutePaletteContext('/registries')).toBe('artifact_registry')
    expect(resolveRoutePaletteContext('/code-repositories')).toBe('repository_binding')
    expect(resolveRoutePaletteContext('/notification-channels')).toBe('notification_channel')
    expect(resolveRoutePaletteContext('/settings/users')).toBe('user')

    const user = userEvent.setup()
    mocks.listAppTemplates.mockResolvedValue([
      { ...templateFixture(), id: 'tpl_basic', slug: 'basic', name: 'Basic Tool', featured: false, popularityWeight: 10 },
      { ...templateFixture(), id: 'tpl_pg', slug: 'postgresql', name: 'PostgreSQL', featured: true, popularityWeight: 100 },
    ])

    const view = renderPalette(['/app-templates'])
    fireEvent.keyDown(document.body, { key: 'k', metaKey: true })
    const dialog = await screen.findByRole('dialog', { name: 'Command palette' })

    expect(within(dialog).getByTestId('command-palette-context-chip')).toHaveTextContent('Templates')
    expect(within(dialog).getByRole('button', { name: 'Templates' })).toHaveAttribute('aria-pressed', 'true')

    const templatesGroup = await within(dialog).findByRole('group', { name: 'App Marketplace templates' })
    const templateLabels = within(templatesGroup).getAllByRole('option').map(el => el.textContent)
    expect(templateLabels[0]).toContain('PostgreSQL')
    expect(templateLabels[1]).toContain('Basic Tool')
    expect(within(dialog).queryByRole('option', { name: 'Dashboard' })).not.toBeInTheDocument()

    // Dismiss chip with Backspace when input is empty -> restores global search
    await user.keyboard('{Backspace}')
    expect(within(dialog).queryByTestId('command-palette-context-chip')).not.toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: 'All' })).toHaveAttribute('aria-pressed', 'true')
    expect(within(dialog).getByRole('option', { name: 'Dashboard' })).toBeInTheDocument()
    view.unmount()

    // Opening on /clusters scopes server search to runtime_cluster and clicking × clears it
    renderPalette(['/clusters'])
    await user.click(screen.getByRole('button', { name: 'Quick jump…' }))
    const clusterDialog = await screen.findByRole('dialog', { name: 'Command palette' })
    expect(within(clusterDialog).getByTestId('command-palette-context-chip')).toHaveTextContent('Clusters')
    expect(within(clusterDialog).getByText('Type to search in Clusters, or press Backspace for global search')).toBeInTheDocument()

    await user.type(within(clusterDialog).getByRole('combobox'), 'prod')
    await waitFor(() => {
      expect(mocks.searchPlatformResources).toHaveBeenCalledWith(
        expect.objectContaining({
          q: 'prod',
          types: ['runtime_cluster'],
        }),
        expect.any(AbortSignal),
      )
    })

    await user.clear(within(clusterDialog).getByRole('combobox'))
    await user.click(within(clusterDialog).getByRole('button', { name: 'Remove Clusters filter and return to global search' }))
    expect(within(clusterDialog).queryByTestId('command-palette-context-chip')).not.toBeInTheDocument()
    expect(within(clusterDialog).getByRole('option', { name: 'Dashboard' })).toBeInTheDocument()
  })

  it('supports zero-input template recommendations in Templates scope and inline template:/luna-app: prefixes', async () => {
    expect(parseInlineTemplateQuery('template:redis')).toEqual({ matched: true, query: 'redis' })
    expect(parseInlineTemplateQuery('luna-app:')).toEqual({ matched: true, query: '' })
    expect(parseInlineTemplateQuery('https://example.com')).toEqual({ matched: false, query: 'https://example.com' })

    const user = userEvent.setup()
    mocks.listAppTemplates.mockResolvedValue([
      { ...templateFixture(), id: 'redis', slug: 'redis', name: 'Redis', description: 'In-memory store', featured: true, popularityWeight: 95 },
      { ...templateFixture(), id: 'memos', slug: 'memos', name: 'Memos', description: 'Lightweight notes', featured: false, popularityWeight: 40 },
    ])

    renderPalette(['/dashboard'])
    await user.click(screen.getByRole('button', { name: 'Quick jump…' }))
    const dialog = await screen.findByRole('dialog', { name: 'Command palette' })

    // Zero-input in Templates scope shows recommended templates immediately
    await user.click(within(dialog).getByRole('button', { name: 'Templates' }))
    const templatesGroup = await within(dialog).findByRole('group', { name: 'App Marketplace templates' })
    expect(within(templatesGroup).getByRole('option', { name: /Redis/ })).toBeInTheDocument()
    expect(within(templatesGroup).getByRole('option', { name: /Memos/ })).toBeInTheDocument()

    // Switch back to All and use inline luna-app: prefix
    await user.click(within(dialog).getByRole('button', { name: 'All' }))
    await user.type(within(dialog).getByRole('combobox'), 'luna-app:memos')
    const inlineGroup = await within(dialog).findByRole('group', { name: 'App Marketplace templates' })
    expect(within(inlineGroup).getByRole('option', { name: /Memos/ })).toBeInTheDocument()
    expect(within(inlineGroup).queryByRole('option', { name: /Redis/ })).not.toBeInTheDocument()
    expect(mocks.searchPlatformResources).not.toHaveBeenCalled()

    await user.click(within(inlineGroup).getByRole('option', { name: /Memos/ }))
    expect(await screen.findByTestId('location')).toHaveTextContent('/app-templates?template=memos')
  })

  it('keeps scope buttons keyboard-tabbable and surfaces a retryable error alert on server search failure', async () => {
    const user = userEvent.setup()
    mocks.searchPlatformResources.mockRejectedValueOnce(new Error('backend 503'))

    renderPalette(['/clusters'], { role: 'platform_admin', permissions: ['user.manage'] })
    await user.click(screen.getByRole('button', { name: 'Quick jump…' }))
    const dialog = await screen.findByRole('dialog', { name: 'Command palette' })

    expect(within(dialog).getByRole('combobox')).toHaveFocus()
    expect(within(dialog).getByRole('button', { name: 'Remove Clusters filter and return to global search' })).not.toHaveAttribute('tabindex', '-1')
    expect(within(dialog).getByRole('button', { name: 'Domains' })).not.toHaveAttribute('tabindex', '-1')
    expect(within(dialog).getByRole('button', { name: 'All spaces' })).not.toHaveAttribute('tabindex', '-1')

    await user.type(within(dialog).getByRole('combobox'), 'prod-k8s')
    const alert = await within(dialog).findByRole('alert')
    expect(within(alert).getByText('Could not search platform resources. Try again.')).toBeInTheDocument()
    expect(within(dialog).queryByText('No matching results')).not.toBeInTheDocument()

    await user.click(within(alert).getByRole('button', { name: 'Retry' }))
    await waitFor(() => expect(mocks.searchPlatformResources).toHaveBeenCalledTimes(2))
  })

  it('shows a scope prompt instead of No matching results when selecting a server-only scope with an empty query', async () => {
    const user = userEvent.setup()
    renderPalette(['/dashboard'])

    await user.click(screen.getByRole('button', { name: 'Quick jump…' }))
    const dialog = await screen.findByRole('dialog', { name: 'Command palette' })

    await user.click(within(dialog).getByRole('button', { name: 'Domains' }))
    expect(within(dialog).getByText('Type keywords to search in Domains')).toBeInTheDocument()
    expect(within(dialog).queryByText('No matching results')).not.toBeInTheDocument()
  })

  it('pins the dialog near the top with a fixed result-list height so empty states never shift the input or scope bar', async () => {
    const user = userEvent.setup()
    renderPalette()

    await user.click(screen.getByRole('button', { name: 'Quick jump…' }))
    const dialog = await screen.findByRole('dialog', { name: 'Command palette' })
    const commandRoot = dialog.querySelector('[data-slot="command"]')
    const list = dialog.querySelector('[data-slot="command-list"]') as HTMLDivElement | null

    expect(dialog).toHaveClass('top-4', 'flex', 'flex-col', 'translate-y-0', 'sm:top-[13dvh]')
    expect(dialog).not.toHaveClass('top-1/2', '-translate-y-1/2', 'grid')
    expect(commandRoot).toHaveClass('min-h-0', 'flex-1')
    expect(list).toHaveClass('h-[min(24rem,56dvh)]', 'min-h-0')

    if (list)
      list.scrollTop = 180
    await user.click(within(dialog).getByRole('button', { name: 'Domains' }))
    expect(list?.scrollTop).toBe(0)
    const emptyState = dialog.querySelector('[data-slot="command-empty"]')
    expect(emptyState).toHaveClass('flex', 'flex-1', 'items-center', 'justify-center')
  })

  it('cycles scope tabs with ArrowLeft and ArrowRight only when the input is empty and not composing or modified', async () => {
    const user = userEvent.setup()
    renderPalette(['/registries'])

    await user.click(screen.getByRole('button', { name: 'Quick jump…' }))
    const dialog = await screen.findByRole('dialog', { name: 'Command palette' })
    const combobox = within(dialog).getByRole('combobox')
    const list = dialog.querySelector('[data-slot="command-list"]') as HTMLDivElement | null
    expect(within(dialog).getByTestId('command-palette-context-chip')).toHaveTextContent('Registries')

    // Empty input + ArrowRight clears server-only route context and steps from 'all' -> 'application'
    if (list)
      list.scrollTop = 120
    await user.keyboard('{ArrowRight}')
    expect(within(dialog).queryByTestId('command-palette-context-chip')).not.toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: 'Apps' })).toHaveAttribute('aria-pressed', 'true')
    expect(list?.scrollTop).toBe(0)
    expect(combobox).toHaveFocus()

    // ArrowRight again -> 'Domains', then ArrowLeft three times wraps to 'Pages & Actions'
    await user.keyboard('{ArrowRight}')
    expect(within(dialog).getByRole('button', { name: 'Domains' })).toHaveAttribute('aria-pressed', 'true')
    await user.keyboard('{ArrowLeft}{ArrowLeft}{ArrowLeft}')
    expect(within(dialog).getByRole('button', { name: 'Pages & Actions' })).toHaveAttribute('aria-pressed', 'true')

    // Modifier keys and IME composition must not switch scopes
    fireEvent.keyDown(combobox, { key: 'ArrowRight', metaKey: true })
    fireEvent.keyDown(combobox, { key: 'ArrowRight', shiftKey: true })
    fireEvent.keyDown(combobox, { isComposing: true, key: 'ArrowRight' })
    fireEvent.keyDown(combobox, { key: 'ArrowRight', keyCode: 229 })
    expect(within(dialog).getByRole('button', { name: 'Pages & Actions' })).toHaveAttribute('aria-pressed', 'true')

    // Once query is non-empty, ArrowLeft / ArrowRight must not switch scopes (moves cursor natively)
    await user.type(combobox, 'dash')
    await user.keyboard('{ArrowLeft}{ArrowRight}')
    expect(within(dialog).getByRole('button', { name: 'Pages & Actions' })).toHaveAttribute('aria-pressed', 'true')
  })
})

const currentUser: CurrentUser = {
  id: 'usr_1',
  email: 'user@example.com',
  name: 'User',
  avatarUrl: '',
  passwordSet: true,
  role: 'user',
  language: 'en-US',
  brandColorPreset: 'blue',
  permissions: [],
}

function LocationProbe() {
  const location = useLocation()
  return <div data-testid="location">{`${location.pathname}${location.search}${location.hash}`}</div>
}

function renderPalette(
  initialEntries = ['/dashboard'],
  userOverrides: Partial<CurrentUser> = {},
  projectSections?: ComponentProps<typeof CommandPalette>['projectSections'],
  aiOverrides?: { enabled: boolean, openAssistant: () => void, onDraftChange: (value: string) => void },
) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const user: CurrentUser = { ...currentUser, ...userOverrides }
  const theme: ThemeContextValue = { mode: 'light', setMode: mocks.setMode }
  const aiContextValue = aiOverrides
    ? ({
        enabled: aiOverrides.enabled,
        open: false,
        openAssistant: aiOverrides.openAssistant,
        closeAssistant: vi.fn(),
        rememberWorkspaceLocation: vi.fn(),
        composerProps: {
          draft: '',
          onDraftChange: aiOverrides.onDraftChange,
          onSend: vi.fn(),
          disabled: false,
          running: false,
          models: [],
          onCancel: vi.fn(),
          onModelChange: vi.fn(),
        },
      } as unknown as AIAssistantRuntimeValue)
    : null

  return render(
    <QueryClientProvider client={queryClient}>
      <SessionContext value={sessionValue(user)}>
        <ThemeContext value={theme}>
          <AIAssistantRuntimeContext value={aiContextValue}>
            <MemoryRouter initialEntries={initialEntries}>
              <CommandPalette projectSections={projectSections} />
              <Routes>
                <Route element={<LocationProbe />} path="*" />
              </Routes>
            </MemoryRouter>
          </AIAssistantRuntimeContext>
        </ThemeContext>
      </SessionContext>
    </QueryClientProvider>,
  )
}

function sessionValue(user: CurrentUser): SessionContextValue {
  return {
    initialized: true,
    isLoading: false,
    isLoggingIn: false,
    isLoggingOut: false,
    recentLoginUsers: [],
    user,
    login: vi.fn(async () => user),
    logout: vi.fn(async () => {}),
    refreshUser: vi.fn(async () => {}),
    updateProfile: vi.fn(async () => user),
    updateLanguage: vi.fn(async () => user),
  }
}

function projectFixture(): Project {
  return {
    id: 'prj_1',
    identifier: 'blog',
    kubernetesNamespace: 'blog',
    name: 'Blog',
    description: '',
    maxConcurrentBuilds: 2,
    webConsoleEnabled: true,
    billingOwnerUserId: 'usr_1',
    systemKey: '',
    deleteStatus: 'active',
    deleteMessage: '',
    dashboardOrder: 0,
    useCount: 0,
    createdAt: '2026-11-01T00:00:00Z',
    updatedAt: '2026-11-01T00:00:00Z',
  }
}

function applicationFixture(): Application {
  return {
    id: 'app_web',
    projectId: 'prj_1',
    identifier: 'web',
    name: 'Web',
    icon: '',
    deleteStatus: 'active',
    deleteMessage: '',
    deleteCode: '',
    createdAt: '2026-11-01T00:00:00Z',
    updatedAt: '2026-11-01T00:00:00Z',
  }
}

function templateFixture(): AppTemplate {
  return {
    id: 'tpl_probe',
    slug: 'traffic-probe',
    name: 'Traffic Probe',
    description: 'Cluster network traffic probe component',
    category: 'observability',
    icon: 'activity',
    officialWebsite: '',
    officialRepository: '',
    popularityWeight: 10,
    featured: true,
    image: 'ghcr.io/liteyuki/traffic-probe:latest',
    version: '1.0.0',
    servicePort: 8080,
    defaultReplicas: 1,
    defaultCPU: '100m',
    defaultMemory: '128Mi',
    dataVolumes: [],
    components: [],
    values: [],
  }
}
