import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { TooltipProvider } from '@/components/ui/tooltip'
import i18next from '@/i18n'
import { ProjectsPage } from './ProjectsPage'

const mocks = vi.hoisted(() => ({
  listProjectsPage: vi.fn(),
}))

vi.mock('@/app/session-context', () => ({
  useSession: () => ({ user: { id: 'usr_1', permissions: [], role: 'user' } }),
}))

vi.mock('@/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api')>()
  return {
    ...actual,
    api: {
      ...actual.api,
      listProjectsPage: mocks.listProjectsPage,
    },
  }
})

describe('projects page', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18next.changeLanguage('en-US')
    mocks.listProjectsPage.mockResolvedValue({ items: [], page: 1, pageSize: 10, sortBy: 'lastUsed', sortOrder: 'desc', total: 0, totalPages: 0 })
  })

  it('opens the create dialog from the create query parameter and removes it on close', async () => {
    const user = userEvent.setup()
    renderPage(['/projects?create=1'])

    expect(await screen.findByRole('dialog', { name: 'Create project space' })).toBeInTheDocument()

    await user.keyboard('{Escape}')
    expect(screen.queryByRole('dialog', { name: 'Create project space' })).not.toBeInTheDocument()
    expect(screen.getByTestId('location')).toHaveTextContent(/^\/projects$/)
  })

  it('reads initial page and pageSize from URL query parameters and syncs pagination links and search resets', async () => {
    const user = userEvent.setup()
    mocks.listProjectsPage.mockImplementation(async ({ page, pageSize }) => ({
      items: [
        {
          createdAt: '2026-11-20T00:00:00Z',
          description: 'Showcase project',
          id: `prj_${page}`,
          identifier: `showcase-${page}`,
          lastUsedAt: '2026-11-20T00:00:00Z',
          maxConcurrentBuilds: 2,
          name: `Showcase ${page}`,
          updatedAt: '2026-11-20T00:00:00Z',
          useCount: 5,
          webConsoleEnabled: true,
        },
      ],
      page,
      pageSize,
      sortBy: 'lastUsed',
      sortOrder: 'desc',
      total: 45,
      totalPages: Math.ceil(45 / pageSize),
    }))

    renderPage(['/projects?page=2&pageSize=20'])

    expect(await screen.findByText('Showcase 2')).toBeInTheDocument()
    expect(mocks.listProjectsPage).toHaveBeenCalledTimes(1)
    expect(mocks.listProjectsPage).toHaveBeenCalledWith(expect.objectContaining({ page: 2, pageSize: 20 }))

    const page3Link = screen.getByLabelText('Go to page 3')
    expect(page3Link).toHaveAttribute('href', '/projects?page=3&pageSize=20')
    await user.click(page3Link)

    expect(await screen.findByText('Showcase 3')).toBeInTheDocument()
    expect(screen.getByTestId('location')).toHaveTextContent('/projects?page=3&pageSize=20')

    await user.type(screen.getByPlaceholderText('Search project spaces'), 'api')
    expect(screen.getByTestId('location')).toHaveTextContent('/projects?pageSize=20')
  })
})

function LocationProbe() {
  const location = useLocation()
  return <div data-testid="location">{`${location.pathname}${location.search}`}</div>
}

function renderPage(initialEntries: string[]) {
  const queryClient = new QueryClient({ defaultOptions: { mutations: { retry: false }, queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <TooltipProvider>
        <MemoryRouter initialEntries={initialEntries}>
          <Routes>
            <Route
              element={(
                <>
                  <ProjectsPage />
                  <LocationProbe />
                </>
              )}
              path="/projects"
            />
          </Routes>
        </MemoryRouter>
      </TooltipProvider>
    </QueryClientProvider>,
  )
}
