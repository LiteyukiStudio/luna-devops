import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { GatewayAuthLoggedOutPage } from './GatewayAuthLoggedOutPage'

const mocks = vi.hoisted(() => ({
  logout: vi.fn(),
  toastError: vi.fn(),
  verifyGatewayRouteSSOLogoutTarget: vi.fn(),
  session: {
    initialized: true,
    isLoggingOut: false,
    logout: vi.fn(),
    user: null as null | { id: string, name: string, email: string, role: 'user' | 'admin' },
  },
}))

vi.mock('@/api', () => ({
  api: {
    verifyGatewayRouteSSOLogoutTarget: mocks.verifyGatewayRouteSSOLogoutTarget,
  },
}))

vi.mock('@/app/session-context', () => ({
  useSession: () => mocks.session,
}))

vi.mock('@/app/site-config-context', () => ({
  useSiteConfig: () => ({ brandName: 'Luna DevOps', siteName: 'Luna DevOps' }),
}))

vi.mock('sonner', () => ({
  toast: {
    error: mocks.toastError,
  },
}))

function renderPage(initialEntry: string) {
  const queryClient = new QueryClient({
    defaultOptions: { mutations: { retry: false }, queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[initialEntry]}>
        <Routes>
          <Route element={<GatewayAuthLoggedOutPage />} path="/gateway-auth/logged-out" />
          <Route element={<div data-testid="login-page">Login</div>} path="/login" />
          <Route element={<div data-testid="dashboard-page">Dashboard</div>} path="/dashboard" />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('gateway auth logged out page', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.session.initialized = true
    mocks.session.isLoggingOut = false
    mocks.session.user = null
    mocks.session.logout = mocks.logout
    mocks.verifyGatewayRouteSSOLogoutTarget.mockResolvedValue({ valid: false })
  })

  it('shows skeleton instead of signed-out copy while platform session is initializing', () => {
    mocks.session.initialized = false
    renderPage('/gateway-auth/logged-out')

    expect(screen.getByRole('status', { name: i18next.t('common.loading') })).toBeInTheDocument()
    expect(screen.queryByText(i18next.t('gatewayRoutesPage.ssoLoggedOutPlatformSignedOut'))).not.toBeInTheDocument()
  })

  it('shows verified re-enter link and passes redirectTo/replace to session.logout when switching account', async () => {
    mocks.session.user = { email: 'snowykami@outlook.com', id: 'usr_1', name: 'snowykami', role: 'user' }
    mocks.logout.mockResolvedValueOnce(undefined)
    mocks.verifyGatewayRouteSSOLogoutTarget.mockResolvedValueOnce({
      redirectUrl: 'https://agyc.sfkm.me/',
      targetHost: 'agyc.sfkm.me',
      valid: true,
    })

    const entry = '/gateway-auth/logged-out?routeId=gwr_1&redirect=https%3A%2F%2Fagyc.sfkm.me%2F&exp=1999999999&sig=valid_sig'
    renderPage(entry)

    expect(screen.getByText(i18next.t('gatewayRoutesPage.ssoLoggedOutHeading'))).toBeInTheDocument()
    expect(await screen.findByText(i18next.t('gatewayRoutesPage.ssoAuthorizeTargetHost', { host: 'agyc.sfkm.me' }))).toBeInTheDocument()

    const reenterLink = await screen.findByRole('link', { name: i18next.t('gatewayRoutesPage.ssoLoggedOutReenterApp') })
    expect(reenterLink).toHaveAttribute('href', 'https://agyc.sfkm.me/')
    expect(reenterLink).toHaveAttribute('rel', 'noopener noreferrer')

    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: i18next.t('gatewayRoutesPage.ssoLoggedOutSwitchAccount') }))

    await waitFor(() => expect(mocks.logout).toHaveBeenCalledWith({
      redirectTo: `/login?redirect=${encodeURIComponent(entry)}`,
      replace: true,
    }))
  })

  it('stays on page and shows error toast when platform logout fails', async () => {
    mocks.session.user = { email: 'snowykami@outlook.com', id: 'usr_1', name: 'snowykami', role: 'user' }
    mocks.logout.mockRejectedValueOnce(new Error('network down'))

    renderPage('/gateway-auth/logged-out?routeId=gwr_1&redirect=https%3A%2F%2Fagyc.sfkm.me%2F&exp=1999999999&sig=valid_sig')

    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: i18next.t('gatewayRoutesPage.ssoLoggedOutSwitchAccount') }))

    await waitFor(() => expect(mocks.toastError).toHaveBeenCalledWith('network down'))
  })

  it('hides re-enter link when target signature is missing, invalid, or uses userinfo/non-http URL', async () => {
    mocks.verifyGatewayRouteSSOLogoutTarget.mockResolvedValueOnce({ valid: false })
    renderPage('/gateway-auth/logged-out?routeId=gwr_1&redirect=https%3A%2F%2Fevil.example.com%2Fphish&exp=1999999999&sig=bad')

    await waitFor(() => expect(mocks.verifyGatewayRouteSSOLogoutTarget).toHaveBeenCalledTimes(1))
    expect(screen.queryByRole('link', { name: i18next.t('gatewayRoutesPage.ssoLoggedOutReenterApp') })).not.toBeInTheDocument()
    expect(screen.queryByText(/evil\.example\.com/)).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: i18next.t('gatewayRoutesPage.ssoLoggedOutSignInOtherAccount') })).toBeInTheDocument()
  })
})
