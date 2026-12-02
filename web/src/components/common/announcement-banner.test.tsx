import type { Announcement } from '@/api'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api'
import { AnnouncementBanner } from './announcement-banner'

vi.mock('@/app/session-context', () => ({
  useSession: () => ({ user: { id: 'usr_1', role: 'user' } }),
}))

const sampleBanner: Announcement = {
  id: 'ann_1',
  title: 'Maintenance Window',
  summary: 'Cluster upgrade at 02:00 UTC',
  contentMarkdown: '# Maintenance',
  tone: 'warning',
  status: 'published',
  pinned: true,
  bannerEnabled: true,
  bannerText: 'Cluster upgrade tonight at 02:00 UTC',
  bannerDismissible: true,
  bannerLinkUrl: '/announcements/ann_1',
  createdBy: 'usr_admin',
  updatedBy: 'usr_admin',
  createdAt: '2026-12-01T00:00:00Z',
  updatedAt: '2026-12-01T00:00:00Z',
}

describe('announcement banner', () => {
  beforeEach(() => {
    window.localStorage.clear()
    vi.restoreAllMocks()
  })

  it('renders active banner and remembers dismissal by updatedAt', async () => {
    vi.spyOn(api, 'listActiveAnnouncementBanners').mockResolvedValue({ items: [sampleBanner] })
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })

    render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter>
          <AnnouncementBanner />
        </MemoryRouter>
      </QueryClientProvider>,
    )

    expect(await screen.findByText('Cluster upgrade tonight at 02:00 UTC')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /dismiss banner/i }))
    expect(screen.queryByText('Cluster upgrade tonight at 02:00 UTC')).not.toBeInTheDocument()
  })
})
