import { act, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import i18next from '@/i18n'
import {
  formatAbsoluteDateTime,
  formatPreciseDateTime,
  formatSmartDateTime,
} from './time-format'
import { TimeText } from './time-text'

describe('time-format (Tier A 24h smart formatting)', () => {
  const baseNow = new Date('2026-12-01T14:00:00Z').getTime()

  beforeEach(async () => {
    await i18next.changeLanguage('zh-CN')
  })

  it('formats relative time with natural Chinese units within 24 hours and omits zero minutes', () => {
    const t = i18next.t.bind(i18next)
    expect(formatSmartDateTime(new Date(baseNow - 20_000).toISOString(), t, '-', 'zh-CN', baseNow)).toBe('刚刚')
    expect(formatSmartDateTime(new Date(baseNow - 5 * 60_000).toISOString(), t, '-', 'zh-CN', baseNow)).toBe('5 分钟前')
    expect(formatSmartDateTime(new Date(baseNow - (1 * 60 + 20) * 60_000).toISOString(), t, '-', 'zh-CN', baseNow)).toBe('1 小时 20 分钟前')
    expect(formatSmartDateTime(new Date(baseNow - 2 * 60 * 60_000).toISOString(), t, '-', 'zh-CN', baseNow)).toBe('2 小时前')
    expect(formatSmartDateTime(new Date(baseNow - (5 * 60 + 40) * 60_000).toISOString(), t, '-', 'zh-CN', baseNow)).toBe('5 小时前')
    expect(formatSmartDateTime(new Date(baseNow - (23 * 60 + 59) * 60_000).toISOString(), t, '-', 'zh-CN', baseNow)).toBe('23 小时前')
  })

  it('tolerates slight future clock skew while formatting genuinely future timestamps as absolute', () => {
    const t = i18next.t.bind(i18next)
    const fiveSecondsAhead = new Date(baseNow + 5_000).toISOString()
    const twoHoursAhead = new Date(baseNow + 2 * 60 * 60_000).toISOString()

    expect(formatSmartDateTime(fiveSecondsAhead, t, '-', 'zh-CN', baseNow)).toBe('刚刚')
    expect(formatSmartDateTime(twoHoursAhead, t, '-', 'zh-CN', baseNow)).not.toBe('刚刚')
  })

  it('switches to localized absolute time at >= 24 hours, omitting same year and including cross-year', async () => {
    await i18next.changeLanguage('en-US')
    const t = i18next.t.bind(i18next)
    const twoDaysAgo = new Date(baseNow - 48 * 60 * 60_000).toISOString()
    const lastYear = '2025-11-30T14:00:00Z'

    const sameYearFormatted = formatSmartDateTime(twoDaysAgo, t, '-', 'en-US', baseNow)
    expect(sameYearFormatted).not.toContain('2026')
    expect(sameYearFormatted).toMatch(/Nov/)

    const crossYearFormatted = formatSmartDateTime(lastYear, t, '-', 'en-US', baseNow)
    expect(crossYearFormatted).toContain('2025')
    expect(formatAbsoluteDateTime(twoDaysAgo, '-', 'en-US')).toContain('2026')
    expect(formatPreciseDateTime(twoDaysAgo, '-', 'en-US')).toContain('2026')
  })

  it('falls back gracefully for invalid locale tags and invalid timestamps', () => {
    const t = i18next.t.bind(i18next)
    expect(formatSmartDateTime(undefined, t)).toBe('-')
    expect(formatSmartDateTime('invalid-date', t, 'N/A')).toBe('N/A')
    expect(formatAbsoluteDateTime(undefined)).toBe('-')
    expect(formatPreciseDateTime('invalid-date')).toBe('-')
    expect(formatAbsoluteDateTime('2026-12-01T14:00:00Z', '-', 'invalid_locale_!!!')).toContain('2026')
  })
})

describe('time text component', () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  it('renders semantic <time> with precise title tooltip and updates live within 24h window', async () => {
    vi.useFakeTimers()
    const now = new Date('2026-12-01T14:00:00Z')
    vi.setSystemTime(now)
    await i18next.changeLanguage('zh-CN')

    const thirtySecondsAgo = new Date(now.getTime() - 30_000).toISOString()
    render(<TimeText value={thirtySecondsAgo} />)

    const timeEl = screen.getByText('刚刚')
    expect(timeEl.tagName).toBe('TIME')
    expect(timeEl).toHaveAttribute('datetime', thirtySecondsAgo)
    expect(timeEl.getAttribute('title')).toBeTruthy()

    act(() => {
      vi.advanceTimersByTime(60_000)
    })

    expect(screen.getByText('1 分钟前')).toBeInTheDocument()
  })

  it('renders fresh relative time after idle period, handles brand-new events mid-interval, and transitions cleanly across 24h boundary', async () => {
    vi.useFakeTimers()
    const start = new Date('2026-12-01T14:00:00Z')
    vi.setSystemTime(start)
    await i18next.changeLanguage('zh-CN')

    // Simulate 10 minutes idle with 0 mounted TimeText subscribers
    vi.setSystemTime(new Date(start.getTime() + 10 * 60_000))
    const near24h = new Date(Date.now() - (24 * 60 * 60_000 - 20_000)).toISOString()
    const { rerender } = render(<TimeText value={near24h} />)
    expect(screen.getByText('23 小时前')).toBeInTheDocument()

    // Mid-interval (15s later), a brand-new event arrives while timer is running
    vi.setSystemTime(new Date(Date.now() + 15_000))
    const brandNew = new Date(Date.now()).toISOString()
    rerender(
      <>
        <TimeText value={near24h} />
        <TimeText value={brandNew} />
      </>,
    )
    expect(screen.getByText('刚刚')).toBeInTheDocument()

    // Advance 30s so near24h crosses the 24h boundary and switches to localized absolute date
    act(() => {
      vi.advanceTimersByTime(30_000)
    })
    expect(screen.queryByText('23 小时前')).not.toBeInTheDocument()
  })

  it('renders span fallback for missing/invalid value and supports absolute and precise modes', async () => {
    await i18next.changeLanguage('en-US')
    const { container } = render(
      <>
        <TimeText fallback="N/A" value={undefined} />
        <TimeText mode="absolute" value="2026-12-01T14:00:00Z" />
        <TimeText mode="precise" value="2026-12-01T14:00:00Z" />
      </>,
    )

    expect(screen.getByText('N/A').tagName).toBe('SPAN')
    expect(container.querySelectorAll('time')).toHaveLength(2)
  })
})
