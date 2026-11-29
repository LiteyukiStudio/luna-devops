import type { ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { TooltipProvider } from '@/components/ui/tooltip'
import i18next from '@/i18n'
import { mcpDocumentationUrl } from '@/lib/documentation-url'
import { AccountPage } from './AccountPage'

const mocks = vi.hoisted(() => {
  const updateProfile = vi.fn()
  return {
    getAuthRegistrationStatus: vi.fn(),
    listAuthProviders: vi.fn(),
    listMyExternalIdentities: vi.fn(),
    session: {
      updateProfile,
      user: {
        avatarUrl: '',
        brandColorPreset: '',
        email: 'owner@example.com',
        id: 'usr_owner',
        language: 'en-US',
        name: 'Owner',
        passwordSet: true,
        role: 'user',
      },
    },
  }
})

vi.mock('@/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api')>()
  return {
    ...actual,
    api: {
      ...actual.api,
      getAuthRegistrationStatus: mocks.getAuthRegistrationStatus,
      listAuthProviders: mocks.listAuthProviders,
      listMyExternalIdentities: mocks.listMyExternalIdentities,
    },
  }
})

vi.mock('motion/react', () => ({
  motion: {
    div: ({ children }: { children: ReactNode }) => <div>{children}</div>,
  },
}))

vi.mock('@/components/common/content-tabs', () => ({
  ContentTabs: ({ children, tabs, tools, value, onValueChange }: {
    children: ReactNode
    tabs: Array<{ label: ReactNode, value: string }>
    tools?: ReactNode
    value: string
    onValueChange: (value: string) => void
  }) => (
    <div data-active-tab={value} data-tab-order={tabs.map(tab => tab.value).join(',')} data-testid="content-tabs">
      <button type="button" onClick={() => onValueChange('security')}>security-tab</button>
      <button type="button" onClick={() => onValueChange('tokens')}>tokens-tab</button>
      <button type="button" onClick={() => onValueChange('mcp')}>mcp-tab</button>
      <button type="button" onClick={() => onValueChange('oauth-applications')}>oauth-applications-tab</button>
      <div data-testid="content-tabs-tools">{tools}</div>
      <div data-testid="account-tab-content">{children}</div>
    </div>
  ),
}))

vi.mock('@/components/ui/tabs', () => ({
  TabsContent: ({ children }: { children: ReactNode }) => <>{children}</>,
}))

vi.mock('./access-tokens-panel', () => ({
  AccessTokensPanel: ({ createDialogOpen, onOpenMcpGuide }: {
    createDialogOpen: boolean
    onOpenMcpGuide?: () => void
  }) => (
    <div data-create-dialog-open={createDialogOpen} data-testid="access-tokens-panel">
      {onOpenMcpGuide && (
        <button type="button" onClick={onOpenMcpGuide}>
          open-mcp-from-tokens
        </button>
      )}
    </div>
  ),
}))

vi.mock('./account-oauth-panels', () => ({
  OAuthApplicationsPanel: ({ createDialogOpen }: { createDialogOpen: boolean }) => (
    <div data-create-dialog-open={createDialogOpen} data-testid="oauth-applications-panel" />
  ),
  OAuthGrantsPanel: () => <div />,
}))

vi.mock('@/app/public-config-context', () => ({
  usePublicConfig: () => ({}),
}))

vi.mock('@/app/session-context', () => ({
  useSession: () => mocks.session,
}))

vi.mock('@/app/theme-context', () => ({
  useTheme: () => ({ mode: 'system', setMode: vi.fn() }),
}))

describe('account page tab tools and MCP access guide', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    window.history.replaceState(null, '', '/settings/account')
    mocks.session.user.passwordSet = true
    await i18next.changeLanguage('en-US')
  })

  it('places the access token create action in ContentTabs tools', () => {
    renderPage()

    fireEvent.click(screen.getByRole('button', { name: 'tokens-tab' }))

    const label = i18next.t('accessTokens.createTitle')
    const toolButton = within(screen.getByTestId('content-tabs-tools')).getByRole('button', { name: label })
    expect(within(screen.getByTestId('account-tab-content')).queryByRole('button', { name: label })).not.toBeInTheDocument()

    fireEvent.click(toolButton)
    expect(screen.getByTestId('access-tokens-panel')).toHaveAttribute('data-create-dialog-open', 'true')
  })

  it('places the OAuth application create action in ContentTabs tools', () => {
    renderPage()

    fireEvent.click(screen.getByRole('button', { name: 'oauth-applications-tab' }))

    const label = i18next.t('oauthApps.createApplication')
    const toolButton = within(screen.getByTestId('content-tabs-tools')).getByRole('button', { name: label })
    expect(within(screen.getByTestId('account-tab-content')).queryByRole('button', { name: label })).not.toBeInTheDocument()

    fireEvent.click(toolButton)
    expect(screen.getByTestId('oauth-applications-panel')).toHaveAttribute('data-create-dialog-open', 'true')
  })

  it('places the MCP tab adjacent to personal tokens and developer apps, supports ?tab=mcp and #tab=mcp, copies prompt, and links to auth tabs', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: { writeText },
    })

    window.history.replaceState(null, '', '/settings/account?tab=mcp')
    const { unmount } = renderPage()

    expect(screen.getByTestId('content-tabs')).toHaveAttribute(
      'data-tab-order',
      'profile,security,notifications,tokens,mcp,oauth-applications,oauth-grants',
    )
    const expectedEndpoint = `${window.location.origin}/api/v1/mcp`
    expect(screen.getByTestId('mcp-endpoint-url')).toHaveTextContent(expectedEndpoint)
    expect(screen.getByText('Streamable HTTP')).toBeInTheDocument()

    const docsAnchor = screen.getByRole('link', { name: i18next.t('accountPage.mcp.docsLink') })
    expect(docsAnchor).toHaveAttribute('href', mcpDocumentationUrl('en-US'))
    expect(docsAnchor).toHaveAttribute('target', '_blank')

    fireEvent.click(screen.getByRole('button', { name: i18next.t('accountPage.mcp.copyPrompt') }))
    await waitFor(() => expect(writeText).toHaveBeenCalledTimes(1))
    expect(writeText.mock.calls[0]?.[0]).toContain(expectedEndpoint)
    expect(writeText.mock.calls[0]?.[0]).toContain('Streamable HTTP')
    expect(writeText.mock.calls[0]?.[0]).toContain('search_tools')

    fireEvent.click(screen.getByRole('button', { name: i18next.t('accountPage.mcp.goToTokens') }))
    expect(screen.getByTestId('access-tokens-panel')).toBeInTheDocument()
    expect(window.location.hash).toBe('#tab=tokens')

    fireEvent.click(screen.getByRole('button', { name: 'open-mcp-from-tokens' }))
    expect(screen.getByTestId('mcp-endpoint-url')).toBeInTheDocument()
    expect(window.location.hash).toBe('#tab=mcp')

    fireEvent.click(screen.getByRole('button', { name: i18next.t('accountPage.mcp.goToOAuthApps') }))
    expect(screen.getByTestId('oauth-applications-panel')).toBeInTheDocument()
    expect(window.location.hash).toBe('#tab=oauth-applications')

    unmount()
    window.history.replaceState(null, '', '/settings/account#tab=mcp')
    renderPage()
    expect(screen.getByTestId('mcp-endpoint-url')).toHaveTextContent(expectedEndpoint)
  })

  it('shows the floating save bar on profile edits, supports discarding changes, and clears after saving', async () => {
    const user = userEvent.setup()
    mocks.session.updateProfile.mockResolvedValue({})
    renderPage()

    expect(document.querySelector('[data-slot="floating-form-save-bar"]')).toBeNull()

    const nameInput = screen.getByRole('textbox', { name: new RegExp(i18next.t('accountPage.profileName')) })
    await user.clear(nameInput)
    await user.type(nameInput, 'Owner Updated')

    const saveBar = document.querySelector('[data-slot="floating-form-save-bar"]') as HTMLElement
    expect(saveBar).not.toBeNull()
    expect(within(saveBar).getByText(i18next.t('common.unsavedChanges'))).toBeInTheDocument()

    await user.click(within(saveBar).getByRole('button', { name: i18next.t('common.discardChanges') }))
    expect(nameInput).toHaveValue('Owner')
    expect(document.querySelector('[data-slot="floating-form-save-bar"]')).toBeNull()

    await user.clear(nameInput)
    await user.type(nameInput, 'Owner Saved')
    await user.click(screen.getByRole('button', { name: i18next.t('accountPage.saveProfile') }))

    await waitFor(() => expect(mocks.session.updateProfile).toHaveBeenCalledWith(expect.objectContaining({ name: 'Owner Saved' })))
    await waitFor(() => expect(document.querySelector('[data-slot="floating-form-save-bar"]')).toBeNull())
  })

  it('renders skeletons instead of password disabled warning or empty identities while security queries are pending', () => {
    mocks.session.user.passwordSet = false
    mocks.getAuthRegistrationStatus.mockReturnValue(new Promise(() => {}))
    mocks.listAuthProviders.mockReturnValue(new Promise(() => {}))
    mocks.listMyExternalIdentities.mockReturnValue(new Promise(() => {}))

    const { container } = renderPage()
    fireEvent.click(screen.getByRole('button', { name: 'security-tab' }))

    expect(container.querySelectorAll('[data-slot="skeleton"]').length).toBeGreaterThan(0)
    expect(screen.queryByText(i18next.t('accountPage.password.disabledTitle'))).not.toBeInTheDocument()
    expect(screen.queryByText(i18next.t('settings.noIdentitiesTitle'))).not.toBeInTheDocument()
  })

  it('renders only the retryable provider ErrorState without stacking noIdentitiesTitle when identities are empty and providers fail', async () => {
    mocks.listMyExternalIdentities.mockResolvedValue([])
    mocks.listAuthProviders.mockRejectedValue(new Error('oidc down'))

    renderPage()
    fireEvent.click(screen.getByRole('button', { name: 'security-tab' }))

    expect(await screen.findByText(i18next.t('settings.providerLoadFailedTitle'))).toBeInTheDocument()
    expect(screen.queryByText(i18next.t('settings.noIdentitiesTitle'))).not.toBeInTheDocument()
  })

  it('does not crash on #tab=security when listMyExternalIdentities resolves null', async () => {
    window.history.replaceState(null, '', '/settings/account#tab=security')
    mocks.listMyExternalIdentities.mockResolvedValue(null)
    mocks.listAuthProviders.mockResolvedValue([])

    renderPage()

    expect(await screen.findByText(i18next.t('settings.noIdentitiesTitle'))).toBeInTheDocument()
  })
})

function renderPage() {
  const queryClient = new QueryClient({
    defaultOptions: { mutations: { retry: false }, queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={queryClient}>
      <TooltipProvider>
        <AccountPage />
      </TooltipProvider>
    </QueryClientProvider>,
  )
}
