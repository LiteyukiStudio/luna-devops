import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import i18next from 'i18next'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { GatewayAuthAuthorizePage } from './GatewayAuthAuthorizePage'

const mocks = vi.hoisted(() => ({
  authorizeGatewayRouteSSO: vi.fn(),
  session: {
    initialized: true,
    user: null as null | { id: string, name: string, email: string, role: 'user' | 'admin' },
  },
}))

vi.mock('@/api', () => ({
  api: {
    authorizeGatewayRouteSSO: mocks.authorizeGatewayRouteSSO,
  },
}))

vi.mock('@/app/session-context', () => ({
  useSession: () => mocks.session,
}))

vi.mock('@/app/site-config-context', () => ({
  useSiteConfig: () => ({ brandName: 'Luna DevOps', siteName: 'Luna DevOps' }),
}))

function renderPage(initialEntry: string) {
  const queryClient = new QueryClient({
    defaultOptions: { mutations: { retry: false }, queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[initialEntry]}>
        <Routes>
          <Route element={<GatewayAuthAuthorizePage />} path="/gateway-auth/authorize" />
          <Route element={<div data-testid="login-page">Login</div>} path="/login" />
          <Route element={<div data-testid="dashboard-page">Dashboard</div>} path="/dashboard" />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('gateway auth authorize page', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.session.initialized = true
    mocks.session.user = null
  })

  it('shows an error when routeId or redirect query params are missing or non-http', async () => {
    renderPage('/gateway-auth/authorize')
    expect(await screen.findByText(i18next.t('gatewayRoutesPage.ssoAuthorizeErrorTitle'))).toBeInTheDocument()
    expect(mocks.authorizeGatewayRouteSSO).not.toHaveBeenCalled()
  })

  it('rejects non-http redirect schemes before redirecting to login or calling authorize API', async () => {
    renderPage('/gateway-auth/authorize?routeId=gwr_1&redirect=javascript%3Aalert(1)&state=lgwst_teststate123456')
    expect(await screen.findByText(i18next.t('gatewayRoutesPage.ssoAuthorizeErrorTitle'))).toBeInTheDocument()
    expect(mocks.authorizeGatewayRouteSSO).not.toHaveBeenCalled()
  })

  it('rejects non-http callbackUrl returned from authorize API', async () => {
    mocks.session.user = { email: 'user@example.com', id: 'usr_1', name: 'User', role: 'user' }
    mocks.authorizeGatewayRouteSSO.mockResolvedValueOnce({
      callbackUrl: 'javascript:alert(1)',
      expiresInSeconds: 30,
      routeHost: 'app.example.com',
    })

    renderPage('/gateway-auth/authorize?routeId=gwr_1&redirect=https%3A%2F%2Fapp.example.com%2Fdashboard&state=lgwst_teststate123456')

    expect(await screen.findByText(i18next.t('gatewayRoutesPage.ssoAuthorizeDeniedTitle'))).toBeInTheDocument()
  })

  it('redirects unauthenticated users to /login with return path', async () => {
    renderPage('/gateway-auth/authorize?routeId=gwr_1&redirect=https%3A%2F%2Fapp.example.com%2F&state=lgwst_teststate123456')
    expect(await screen.findByTestId('login-page')).toBeInTheDocument()
    expect(mocks.authorizeGatewayRouteSSO).not.toHaveBeenCalled()
  })

  it('shows forbidden error state when SSO authorization is denied', async () => {
    mocks.session.user = { email: 'user@example.com', id: 'usr_1', name: 'User', role: 'user' }
    mocks.authorizeGatewayRouteSSO.mockRejectedValueOnce(new Error('Permission denied'))

    renderPage('/gateway-auth/authorize?routeId=gwr_1&redirect=https%3A%2F%2Fapp.example.com%2Fdashboard&state=lgwst_teststate123456')

    await waitFor(() => expect(mocks.authorizeGatewayRouteSSO).toHaveBeenCalledWith({
      redirect: 'https://app.example.com/dashboard',
      routeId: 'gwr_1',
      state: 'lgwst_teststate123456',
    }))
    expect(await screen.findByText(i18next.t('gatewayRoutesPage.ssoAuthorizeDeniedTitle'))).toBeInTheDocument()
    expect(screen.getByText('Permission denied')).toBeInTheDocument()
  })
})
