import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api'
import i18next from '@/i18n'
import {
  ApplicationBreadcrumbSwitcher,
  ProjectBreadcrumbSwitcher,
} from './breadcrumb-switcher'
import {
  buildApplicationSwitchPath,
  buildProjectSwitchPath,
} from './breadcrumb-switcher-utils'

vi.mock('@/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api')>()
  return {
    ...actual,
    api: {
      ...actual.api,
      listApplications: vi.fn(),
    },
  }
})

function LocationDisplay() {
  const location = useLocation()
  return <div data-testid="location">{`${location.pathname}${location.search}`}</div>
}

describe('breadcrumb switcher helpers', () => {
  it('preserves active tab when switching applications and strips stale query params', () => {
    expect(buildApplicationSwitchPath('prj_1', 'app_2', '?tab=builds&page=3&status=failed', false)).toBe('/projects/prj_1/apps/app_2?tab=builds')
    expect(buildApplicationSwitchPath('prj_1', 'app_2', '', false)).toBe('/projects/prj_1/apps/app_2')
    expect(buildApplicationSwitchPath('prj_1', 'app_2', '?tab=deployments', true)).toBe('/projects/prj_1/apps/app_2')
  })

  it('preserves workspace section tab when switching directly between project workspaces', () => {
    expect(buildProjectSwitchPath('prj_2', '?tab=apps&page=2', true)).toBe('/projects/prj_2?tab=apps')
    expect(buildProjectSwitchPath('prj_2', '?tab=builds', false)).toBe('/projects/prj_2')
  })
})

describe('breadcrumb switchers', () => {
  beforeEach(async () => {
    await i18next.changeLanguage('zh-CN')
    vi.mocked(api.listApplications).mockReset()
  })

  it('lazily loads applications on open, filters by query, and preserves ?tab=builds on switch', async () => {
    const user = userEvent.setup()
    vi.mocked(api.listApplications).mockResolvedValue([
      { id: 'app_1', identifier: 'blog-api', name: '博客后端', icon: 'server', projectId: 'prj_1' } as never,
      { id: 'app_2', identifier: 'blog-web', name: '博客前端', icon: 'globe', projectId: 'prj_1' } as never,
    ])

    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={['/projects/prj_1/apps/app_1?tab=builds&page=2']}>
          <Routes>
            <Route
              path="/projects/:projectId/apps/:appId"
              element={(
                <>
                  <ApplicationBreadcrumbSwitcher
                    currentApplicationId="app_1"
                    currentSearch="?tab=builds&page=2"
                    headingLabel="博客后端"
                    isEditorRoute={false}
                    mode="heading"
                    projectId="prj_1"
                  />
                  <LocationDisplay />
                </>
              )}
            />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )

    expect(api.listApplications).not.toHaveBeenCalled()

    await user.click(screen.getByRole('button', { name: '博客后端 · 切换应用' }))
    await waitFor(() => expect(api.listApplications).toHaveBeenCalledWith('prj_1'))

    const searchInput = await screen.findByPlaceholderText('搜索应用…')
    await user.type(searchInput, 'blog-web')
    await user.click(await screen.findByText('博客前端'))

    expect(screen.getByTestId('location')).toHaveTextContent('/projects/prj_1/apps/app_2?tab=builds')
  })

  it('switches project spaces from ancestor breadcrumb button', async () => {
    const user = userEvent.setup()
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={['/projects/prj_1/apps/app_1?tab=builds']}>
          <Routes>
            <Route
              path="*"
              element={(
                <>
                  <ProjectBreadcrumbSwitcher
                    currentProjectId="prj_1"
                    currentSearch="?tab=builds"
                    isProjectWorkspaceRoute={false}
                    mode="ancestor"
                    projects={[
                      { id: 'prj_1', name: '个人博客', slug: 'personal-blog' },
                      { id: 'prj_2', name: '核心网关', slug: 'core-gateway' },
                    ]}
                  />
                  <LocationDisplay />
                </>
              )}
            />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )

    await user.click(screen.getByRole('button', { name: '切换项目空间' }))
    await user.click(await screen.findByText('核心网关'))
    expect(screen.getByTestId('location')).toHaveTextContent('/projects/prj_2')
  })

  it('shows error state with retry when applications fail to load, and recovers on retry', async () => {
    const user = userEvent.setup()
    vi.mocked(api.listApplications)
      .mockRejectedValueOnce(new Error('network error'))
      .mockResolvedValueOnce([
        { id: 'app_1', identifier: 'blog-api', name: '博客后端', icon: 'server', projectId: 'prj_1' } as never,
      ])

    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={['/projects/prj_1/apps/app_1']}>
          <Routes>
            <Route
              path="*"
              element={(
                <ApplicationBreadcrumbSwitcher
                  currentApplication={{ id: 'app_1', identifier: 'blog-api', name: '博客后端' }}
                  currentApplicationId="app_1"
                  currentSearch=""
                  headingLabel="博客后端"
                  isEditorRoute={false}
                  mode="heading"
                  projectId="prj_1"
                />
              )}
            />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )

    const trigger = screen.getByRole('button', { name: '博客后端 · 切换应用' })
    expect(trigger).toHaveAttribute('data-slot', 'breadcrumb-heading-switcher')
    await user.click(trigger)

    const alert = await screen.findByRole('alert')
    expect(alert).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: '重试' }))
    expect(await screen.findByText('blog-api')).toBeInTheDocument()
  })

  it('keeps footer link outside cmdk so keyboard Enter navigates cleanly and includes current non-member project', async () => {
    const user = userEvent.setup()
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={['/projects/prj_admin']}>
          <Routes>
            <Route
              path="*"
              element={(
                <>
                  <ProjectBreadcrumbSwitcher
                    currentProject={{ id: 'prj_admin', name: '只读空间', slug: 'admin-space' }}
                    currentProjectId="prj_admin"
                    currentSearch=""
                    isProjectWorkspaceRoute
                    mode="ancestor"
                    projects={[]}
                  />
                  <LocationDisplay />
                </>
              )}
            />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )

    const trigger = screen.getByRole('button', { name: '切换项目空间' })
    expect(trigger).toHaveAttribute('data-slot', 'breadcrumb-ancestor-switcher')
    await user.click(trigger)

    expect(await screen.findByText('只读空间')).toBeInTheDocument()
    const footerLink = screen.getByRole('link', { name: '全部项目空间' })
    footerLink.focus()
    await user.keyboard('{Enter}')
    expect(screen.getByTestId('location')).toHaveTextContent('/projects')
  })

  it('shows error alert with retry in ProjectBreadcrumbSwitcher even when currentProject is present', async () => {
    const user = userEvent.setup()
    const onRetry = vi.fn()
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={['/projects/prj_1']}>
          <Routes>
            <Route
              path="*"
              element={(
                <ProjectBreadcrumbSwitcher
                  currentProject={{ id: 'prj_1', name: '个人博客', slug: 'personal-blog' }}
                  currentProjectId="prj_1"
                  currentSearch=""
                  error
                  isProjectWorkspaceRoute
                  mode="ancestor"
                  projects={[]}
                  onRetry={onRetry}
                />
              )}
            />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )

    await user.click(screen.getByRole('button', { name: '切换项目空间' }))
    expect(await screen.findByRole('alert')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: '重试' }))
    expect(onRetry).toHaveBeenCalledTimes(1)
  })
})
