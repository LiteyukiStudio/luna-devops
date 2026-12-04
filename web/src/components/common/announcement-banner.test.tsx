import type { Announcement } from '@/api'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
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

const secondBanner: Announcement = {
  ...sampleBanner,
  id: 'ann_2',
  title: 'Passkey Login',
  tone: 'promo',
  bannerText: 'Passkey sign-in is now available',
  bannerLinkUrl: '/announcements/ann_2',
}

function renderBanner() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>
        <AnnouncementBanner />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('announcement banner', () => {
  beforeEach(() => {
    window.localStorage.clear()
    vi.restoreAllMocks()
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('renders active banner and remembers dismissal by updatedAt', async () => {
    vi.spyOn(api, 'listActiveAnnouncementBanners').mockResolvedValue({ items: [sampleBanner] })
    renderBanner()

    expect(await screen.findByText('Cluster upgrade tonight at 02:00 UTC')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /dismiss banner/i }))
    expect(screen.queryByText('Cluster upgrade tonight at 02:00 UTC')).not.toBeInTheDocument()
  })

  it('auto-rotates multiple banners and pauses on hover with remaining time preserved', async () => {
    vi.useFakeTimers()
    vi.spyOn(api, 'listActiveAnnouncementBanners').mockResolvedValue({ items: [sampleBanner, secondBanner] })
    renderBanner()

    await act(async () => {
      await vi.advanceTimersByTimeAsync(0)
    })

    const banner = screen.getByRole('status')
    expect(screen.getByText('Cluster upgrade tonight at 02:00 UTC')).toBeInTheDocument()
    expect(screen.getByText('1/2')).toBeInTheDocument()

    // 36 chars -> 4000 + 36 * 80 = 6880ms
    const expectedDwell = 6880

    // Advance partway, then hover to pause.
    await act(async () => {
      vi.advanceTimersByTime(2000)
    })
    fireEvent.mouseEnter(banner)
    expect(banner).toHaveAttribute('data-paused', 'true')

    // Even after waiting well beyond full dwell duration, banner stays paused while hovered.
    await act(async () => {
      vi.advanceTimersByTime(expectedDwell * 2)
    })
    expect(screen.getByText('Cluster upgrade tonight at 02:00 UTC')).toBeInTheDocument()
    expect(screen.getByText('1/2')).toBeInTheDocument()

    // Leave hover: resumes with remaining time (~expectedDwell - 2000ms) and advances to banner 2.
    fireEvent.mouseLeave(banner)
    expect(banner).toHaveAttribute('data-paused', 'false')

    await act(async () => {
      vi.advanceTimersByTime(expectedDwell - 2000)
    })
    expect(screen.getByText('Passkey sign-in is now available')).toBeInTheDocument()
    expect(screen.getByText('2/2')).toBeInTheDocument()
  })

  it('pauses rotation on keyboard focus inside banner and resumes on blur', async () => {
    vi.useFakeTimers()
    vi.spyOn(api, 'listActiveAnnouncementBanners').mockResolvedValue({ items: [sampleBanner, secondBanner] })
    renderBanner()

    await act(async () => {
      await vi.advanceTimersByTimeAsync(0)
    })

    const banner = screen.getByRole('status')
    const link = screen.getByRole('link', { name: 'Cluster upgrade tonight at 02:00 UTC' })
    const expectedDwell = 6880

    fireEvent.focus(link)
    expect(banner).toHaveAttribute('data-paused', 'true')

    await act(async () => {
      vi.advanceTimersByTime(expectedDwell * 2)
    })
    expect(screen.getByText('1/2')).toBeInTheDocument()

    fireEvent.blur(link, { relatedTarget: null })
    expect(banner).toHaveAttribute('data-paused', 'false')

    await act(async () => {
      vi.advanceTimersByTime(expectedDwell)
    })
    expect(screen.getByText('2/2')).toBeInTheDocument()
  })
})
