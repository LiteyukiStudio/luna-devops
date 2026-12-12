import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import i18next from '@/i18n'
import { OAuthAuthorizePage } from './OAuthAuthorizePage'

const apiMocks = vi.hoisted(() => ({
  decideOAuthAuthorization: vi.fn(),
  getOAuthAuthorizationRequest: vi.fn(),
  listOAuthScopes: vi.fn(),
}))

vi.mock('@/api', async () => {
  const actual = await vi.importActual<typeof import('@/api')>('@/api')
  return {
    ...actual,
    api: {
      ...actual.api,
      decideOAuthAuthorization: apiMocks.decideOAuthAuthorization,
      getOAuthAuthorizationRequest: apiMocks.getOAuthAuthorizationRequest,
      listOAuthScopes: apiMocks.listOAuthScopes,
    },
  }
})

vi.mock('@/app/session-context', () => ({
  useSession: () => ({
    initialized: true,
    user: {
      id: 'usr_1',
      name: 'Alice',
      email: 'alice@example.com',
      role: 'user',
    },
  }),
}))

function renderPage(initialEntry: string) {
  const queryClient = new QueryClient({
    defaultOptions: {
      queries: { retry: false },
    },
  })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[initialEntry]}>
        <Routes>
          <Route element={<OAuthAuthorizePage />} path="/oauth/authorize" />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('oauth authorize page grouped scopes', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18next.changeLanguage('zh-CN')
    apiMocks.listOAuthScopes.mockResolvedValue({
      items: [
        { value: 'project:read', group: 'project', recommended: true, creatableByUser: true, requiresAdminRole: false },
        { value: 'project:write', group: 'project', recommended: false, creatableByUser: true, requiresAdminRole: false },
        { value: 'project:manage', group: 'project', recommended: false, creatableByUser: true, requiresAdminRole: false },
        { value: 'project:delete', group: 'project', recommended: false, creatableByUser: true, requiresAdminRole: false },
        { value: 'deployment:read', group: 'deployment', recommended: true, creatableByUser: true, requiresAdminRole: false },
        { value: 'deployment:release', group: 'deployment', recommended: true, creatableByUser: true, requiresAdminRole: false },
        { value: 'deployment:exec', group: 'deployment', recommended: false, creatableByUser: true, requiresAdminRole: false },
        { value: 'secret:read_summary', group: 'secret', recommended: true, creatableByUser: true, requiresAdminRole: false },
        { value: 'secret:view_value', group: 'secret', recommended: false, creatableByUser: true, requiresAdminRole: false },
      ],
    })
  })

  it('aggregates large expanded scope lists by group with expandable details and sensitive warning', async () => {
    const user = userEvent.setup()
    apiMocks.getOAuthAuthorizationRequest.mockResolvedValue({
      accessTokenLifetimeDays: 30,
      previouslyAuthorized: false,
      scope: 'project:read,project:write,project:manage,project:delete,deployment:read,deployment:release,deployment:exec,secret:view_value',
      application: {
        id: 'oapp_1',
        clientId: 'lyo_app_1',
        name: 'Antigravity MCP',
        description: '',
        homepageUrl: '',
        logoUrl: '',
        registrationSource: 'dynamic',
        allowedScopes: 'project:read,project:write',
        redirectUris: ['http://127.0.0.1:53124/oauth/callback'],
        accessTokenLifetimeDays: 30,
        revokedAt: null,
        createdAt: '2026-12-10T00:00:00Z',
        updatedAt: '2026-12-10T00:00:00Z',
      },
    })

    renderPage('/oauth/authorize?response_type=code&client_id=lyo_app_1&redirect_uri=http%3A%2F%2F127.0.0.1%3A53124%2Foauth%2Fcallback&scope=all&code_challenge=abc&code_challenge_method=S256')

    await waitFor(() => {
      expect(screen.getByText('Antigravity MCP')).toBeInTheDocument()
    })

    expect(screen.getByText('共 8 项权限（3 个分组）')).toBeInTheDocument()
    expect(screen.getByText(/包含敏感或高风险权限/)).toBeInTheDocument()

    const expandButton = screen.getByRole('button', { name: '展开详细权限' })
    expect(expandButton).toHaveAttribute('aria-expanded', 'false')
    expect(expandButton).toHaveAttribute('aria-controls', 'oauth-scope-details')
    await user.click(expandButton)
    expect(screen.getByRole('button', { name: '收起详细权限' })).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByTitle('secret:view_value')).toBeInTheDocument()
    expect(screen.getByTitle('deployment:exec')).toBeInTheDocument()
  })

  it('degrades gracefully without raw i18n keys or false N/N fractions when scope catalog fails', async () => {
    apiMocks.listOAuthScopes.mockRejectedValueOnce(new Error('network error'))
    apiMocks.getOAuthAuthorizationRequest.mockResolvedValue({
      accessTokenLifetimeDays: 30,
      previouslyAuthorized: false,
      scope: 'project:read,project:write,deployment:read,deployment:release,build:read,secret:read_summary,token:manage',
      application: {
        id: 'oapp_1',
        clientId: 'lyo_app_1',
        name: 'Fallback MCP',
        description: '',
        homepageUrl: '',
        logoUrl: '',
        registrationSource: 'dynamic',
        allowedScopes: 'project:read',
        redirectUris: ['http://127.0.0.1:53124/oauth/callback'],
        accessTokenLifetimeDays: 30,
        revokedAt: null,
        createdAt: '2026-12-10T00:00:00Z',
        updatedAt: '2026-12-10T00:00:00Z',
      },
    })

    renderPage('/oauth/authorize?response_type=code&client_id=lyo_app_1&redirect_uri=http%3A%2F%2F127.0.0.1%3A53124%2Foauth%2Fcallback&scope=all&code_challenge=abc&code_challenge_method=S256')

    await waitFor(() => {
      expect(screen.getByText('Fallback MCP')).toBeInTheDocument()
    })

    expect(screen.queryByText(/accessTokens\.scopeGroups\./)).not.toBeInTheDocument()
    expect(screen.queryByText(/\/1\b|\/2\b/)).not.toBeInTheDocument()
  })
})
