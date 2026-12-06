import type { GatewayRoute } from '@/api'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { GatewayRouteAuthCredentialsDialog } from './gateway-route-auth-credentials-dialog'

const mocks = vi.hoisted(() => ({
  listGatewayRouteAuthCredentials: vi.fn(),
  createGatewayRouteAuthCredential: vi.fn(),
  deleteGatewayRouteAuthCredential: vi.fn(),
}))

vi.mock('@/api', () => ({
  api: {
    listGatewayRouteAuthCredentials: mocks.listGatewayRouteAuthCredentials,
    createGatewayRouteAuthCredential: mocks.createGatewayRouteAuthCredential,
    deleteGatewayRouteAuthCredential: mocks.deleteGatewayRouteAuthCredential,
  },
}))

const sampleRoute: GatewayRoute = {
  id: 'gwr_1',
  projectId: 'prj_1',
  applicationId: 'app_1',
  deploymentTargetId: 'dplt_1',
  host: 'loki.apps.example.com',
  domainSuffix: 'apps.example.com',
  path: '/',
  servicePort: 3100,
  tlsMode: 'http-only',
  authMode: 'basic',
  authCredentialCount: 1,
  certificateStatus: 'disabled',
  cnameName: 'loki.apps.example.com',
  cnameTarget: 'gw.example.com',
  accessUrl: 'http://loki.apps.example.com',
  dnsStatus: 'verified',
  status: 'active',
  enabled: true,
  parentGatewayName: 'luna-gateway',
  parentGatewayNamespace: 'kube-system',
  sectionName: '',
  pathMatchType: 'PathPrefix',
  requestHeaders: '',
  responseHeaders: '',
  urlRewrite: '',
  requestRedirect: '',
  backendWeight: 1,
  hostnameAliases: '',
  routeSummary: '',
  conditions: [],
  deleteStatus: 'active',
  deleteMessage: '',
  isDefault: false,
  createdBy: 'usr_1',
  createdAt: '2026-12-06T00:00:00Z',
}

function renderDialog(route: GatewayRoute = sampleRoute) {
  const queryClient = new QueryClient({
    defaultOptions: { mutations: { retry: false }, queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={queryClient}>
      <GatewayRouteAuthCredentialsDialog
        open
        projectId="prj_1"
        route={route}
        onOpenChange={() => {}}
      />
    </QueryClientProvider>,
  )
}

describe('gateway route auth credentials dialog', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.listGatewayRouteAuthCredentials.mockResolvedValue([
      {
        id: 'gwac_1',
        routeId: 'gwr_1',
        projectId: 'prj_1',
        kind: 'basic_user',
        name: 'existing-user',
        tokenPrefix: '',
        createdBy: 'usr_1',
        createdAt: '2026-12-06T00:00:00Z',
        updatedAt: '2026-12-06T00:00:00Z',
      },
    ])
    mocks.createGatewayRouteAuthCredential.mockResolvedValue({
      id: 'gwac_2',
      routeId: 'gwr_1',
      projectId: 'prj_1',
      kind: 'basic_user',
      name: 'ops-bot',
      tokenPrefix: '',
      createdBy: 'usr_1',
      createdAt: '2026-12-06T01:00:00Z',
      updatedAt: '2026-12-06T01:00:00Z',
    })
    mocks.deleteGatewayRouteAuthCredential.mockResolvedValue(undefined)
  })

  it('lists, validates, creates, and deletes Basic Auth credentials', async () => {
    const user = userEvent.setup()
    renderDialog()

    const dialog = await screen.findByRole('dialog', { name: i18next.t('gatewayRoutesPage.authCredentialsDialogTitle') })
    expect(await within(dialog).findByText('existing-user')).toBeInTheDocument()

    const usernameInput = within(dialog).getByLabelText(new RegExp(`^${i18next.t('gatewayRoutesPage.authUsername')}`), { selector: 'input' })
    const passwordInput = within(dialog).getByLabelText(new RegExp(`^${i18next.t('gatewayRoutesPage.authPassword')}`), { selector: 'input' })

    // Invalid reserved username & short password should block submit.
    await user.type(usernameInput, '__luna_locked__')
    await user.type(passwordInput, 'short')
    await user.click(within(dialog).getByRole('button', { name: i18next.t('gatewayRoutesPage.addAuthCredential') }))
    expect(await within(dialog).findByText(i18next.t('gatewayRoutesPage.authUsernameInvalid'))).toBeInTheDocument()
    expect(within(dialog).getByText(i18next.t('gatewayRoutesPage.authPasswordInvalid'))).toBeInTheDocument()
    expect(mocks.createGatewayRouteAuthCredential).not.toHaveBeenCalled()

    // Valid creation clears inputs and submits payload.
    await user.clear(usernameInput)
    await user.type(usernameInput, 'ops-bot')
    await user.clear(passwordInput)
    await user.type(passwordInput, 'super-secret-123')
    await user.click(within(dialog).getByRole('button', { name: i18next.t('gatewayRoutesPage.addAuthCredential') }))

    await waitFor(() => expect(mocks.createGatewayRouteAuthCredential).toHaveBeenCalledWith('prj_1', 'gwr_1', {
      kind: 'basic_user',
      name: 'ops-bot',
      password: 'super-secret-123',
    }))
    await waitFor(() => expect(passwordInput).toHaveValue(''))

    // Delete existing credential via confirm dialog.
    await user.click(within(dialog).getByRole('button', { name: i18next.t('gatewayRoutesPage.deleteAuthCredentialAria', { name: 'existing-user' }) }))
    const confirmDialog = await screen.findByRole('alertdialog', { name: i18next.t('gatewayRoutesPage.deleteAuthCredentialTitle') })
    await user.click(within(confirmDialog).getByRole('button', { name: i18next.t('common.delete') }))
    await waitFor(() => expect(mocks.deleteGatewayRouteAuthCredential).toHaveBeenCalledWith('prj_1', 'gwr_1', 'gwac_1'))
  })

  it('creates a Bearer token and displays the one-time secret banner', async () => {
    const user = userEvent.setup()
    mocks.listGatewayRouteAuthCredentials.mockResolvedValueOnce([
      {
        id: 'gwac_bt_1',
        routeId: 'gwr_2',
        projectId: 'prj_1',
        kind: 'bearer_token',
        name: 'prod-alloy',
        tokenPrefix: 'lgwt_abcdef1',
        expiresAt: null,
        lastUsedAt: null,
        createdBy: 'usr_1',
        createdAt: '2026-12-06T00:00:00Z',
        updatedAt: '2026-12-06T00:00:00Z',
      },
    ])
    mocks.createGatewayRouteAuthCredential.mockResolvedValueOnce({
      id: 'gwac_bt_2',
      routeId: 'gwr_2',
      projectId: 'prj_1',
      kind: 'bearer_token',
      name: 'ci-runner',
      tokenPrefix: 'lgwt_9999999',
      token: 'lgwt_9999999secretvalue1234567890',
      expiresAt: '2027-03-06T00:00:00Z',
      createdBy: 'usr_1',
      createdAt: '2026-12-06T01:00:00Z',
      updatedAt: '2026-12-06T01:00:00Z',
    })

    renderDialog({ ...sampleRoute, authMode: 'bearer', id: 'gwr_2' })

    const dialog = await screen.findByRole('dialog', { name: i18next.t('gatewayRoutesPage.bearerTokensDialogTitle') })
    expect(await within(dialog).findByText('prod-alloy')).toBeInTheDocument()
    expect(within(dialog).getByText('lgwt_abcdef1…')).toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: i18next.t('gatewayRoutesPage.deleteBearerTokenAria', { name: 'prod-alloy' }) })).toBeInTheDocument()
    expect(mocks.listGatewayRouteAuthCredentials).toHaveBeenCalledWith('prj_1', 'gwr_2', 'bearer_token')

    const nameInput = within(dialog).getByLabelText(new RegExp(`^${i18next.t('gatewayRoutesPage.bearerTokenName')}`), { selector: 'input' })
    await user.type(nameInput, 'ci-runner')
    await user.click(within(dialog).getByRole('button', { name: i18next.t('gatewayRoutesPage.addBearerToken') }))

    await waitFor(() => expect(mocks.createGatewayRouteAuthCredential).toHaveBeenCalledWith('prj_1', 'gwr_2', {
      expiresInDays: 90,
      kind: 'bearer_token',
      name: 'ci-runner',
    }))
    expect(await within(dialog).findByText('lgwt_9999999secretvalue1234567890')).toBeInTheDocument()
  })
})
