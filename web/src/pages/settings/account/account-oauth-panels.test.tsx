import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { TooltipProvider } from '@/components/ui/tooltip'
import i18next from '@/i18n'
import { OAuthGrantsPanel } from './account-oauth-panels'

const mocks = vi.hoisted(() => ({
  listMyOAuthGrants: vi.fn(),
  listOAuthScopes: vi.fn(),
  updateMyOAuthGrant: vi.fn(),
  revokeMyOAuthGrant: vi.fn(),
}))

vi.mock('@/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api')>()
  return {
    ...actual,
    api: {
      ...actual.api,
      listMyOAuthGrants: mocks.listMyOAuthGrants,
      listOAuthScopes: mocks.listOAuthScopes,
      updateMyOAuthGrant: mocks.updateMyOAuthGrant,
      revokeMyOAuthGrant: mocks.revokeMyOAuthGrant,
    },
  }
})

describe('oauth grants panel', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18next.changeLanguage('en-US')
    mocks.listMyOAuthGrants.mockResolvedValue({
      items: [
        {
          id: 'ogrt_1',
          scope: 'project:read,user:read',
          createdAt: '2026-12-10T07:52:00Z',
          updatedAt: '2026-12-10T07:52:00Z',
          application: {
            id: 'oapp_1',
            name: 'Google Antigravity',
            description: '',
            homepageUrl: '',
            logoUrl: '',
            clientId: 'lyo_app_1',
            registrationSource: 'dynamic',
            redirectUris: ['http://127.0.0.1/callback'],
            allowedScopes: 'project:read,user:read,volume:import',
            accessTokenLifetimeDays: 30,
            revokedAt: null,
            createdAt: '2026-12-10T07:52:00Z',
            updatedAt: '2026-12-10T07:52:00Z',
          },
        },
      ],
      page: 1,
      pageSize: 10,
      sortBy: 'updatedAt',
      sortOrder: 'desc',
      total: 1,
      totalPages: 1,
    })
    mocks.listOAuthScopes.mockResolvedValue({
      items: [
        { value: 'project:read', group: 'project', recommended: true, creatableByUser: true, requiresAdminRole: false },
        { value: 'user:read', group: 'user', recommended: true, creatableByUser: true, requiresAdminRole: false },
        { value: 'volume:import', group: 'volume', recommended: false, creatableByUser: true, requiresAdminRole: false },
        { value: 'config:write', group: 'system', recommended: false, creatableByUser: false, requiresAdminRole: true },
      ],
    })
    mocks.updateMyOAuthGrant.mockResolvedValue({
      id: 'ogrt_1',
      scope: 'project:read,volume:import',
      createdAt: '2026-12-10T07:52:00Z',
      updatedAt: '2026-12-11T03:00:00Z',
      application: {
        id: 'oapp_1',
        name: 'Google Antigravity',
        description: '',
        homepageUrl: '',
        logoUrl: '',
        clientId: 'lyo_app_1',
        registrationSource: 'dynamic',
        redirectUris: ['http://127.0.0.1/callback'],
        allowedScopes: 'project:read,user:read,volume:import',
        accessTokenLifetimeDays: 30,
        revokedAt: null,
        createdAt: '2026-12-10T07:52:00Z',
        updatedAt: '2026-12-10T07:52:00Z',
      },
    })
  })

  it('allows editing grant scopes filtered by application allowedScopes and saves changes', async () => {
    const user = userEvent.setup()
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={queryClient}>
        <TooltipProvider>
          <OAuthGrantsPanel />
        </TooltipProvider>
      </QueryClientProvider>,
    )

    const editButton = await screen.findByRole('button', { name: 'Edit permissions' })
    await user.click(editButton)

    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText('Edit application permissions')).toBeInTheDocument()
    expect(within(dialog).getByText('Import volumes')).toBeInTheDocument()
    expect(within(dialog).queryByText('Update system config')).not.toBeInTheDocument()

    await user.click(within(dialog).getByText('Read users'))
    await user.click(within(dialog).getByText('Import volumes'))
    await user.click(within(dialog).getByRole('button', { name: 'Save' }))

    await waitFor(() => {
      expect(mocks.updateMyOAuthGrant).toHaveBeenCalledWith('ogrt_1', {
        scope: 'project:read,volume:import',
      })
    })
  })

  it('prunes stale allowedScopes and demoted admin-only scopes so saving succeeds without 403', async () => {
    mocks.listMyOAuthGrants.mockResolvedValueOnce({
      items: [
        {
          id: 'ogrt_stale',
          scope: 'project:read,volume:import,config:write',
          createdAt: '2026-12-10T07:52:00Z',
          updatedAt: '2026-12-10T07:52:00Z',
          application: {
            id: 'oapp_stale',
            name: 'Narrowed App',
            description: '',
            homepageUrl: '',
            logoUrl: '',
            clientId: 'lyo_app_stale',
            registrationSource: 'manual',
            redirectUris: ['https://example.com/callback'],
            allowedScopes: 'project:read,config:write',
            accessTokenLifetimeDays: 30,
            revokedAt: null,
            createdAt: '2026-12-10T07:52:00Z',
            updatedAt: '2026-12-10T07:52:00Z',
          },
        },
      ],
      page: 1,
      pageSize: 10,
      sortBy: 'updatedAt',
      sortOrder: 'desc',
      total: 1,
      totalPages: 1,
    })

    const user = userEvent.setup()
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={queryClient}>
        <TooltipProvider>
          <OAuthGrantsPanel />
        </TooltipProvider>
      </QueryClientProvider>,
    )

    await user.click(await screen.findByRole('button', { name: 'Edit permissions' }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText('1 selected')).toBeInTheDocument()

    await user.click(within(dialog).getByRole('button', { name: 'Save' }))
    await waitFor(() => {
      expect(mocks.updateMyOAuthGrant).toHaveBeenCalledWith('ogrt_stale', {
        scope: 'project:read',
      })
    })
  })
})
