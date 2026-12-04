import type { Announcement, AnnouncementTone } from '@/api'
import { useQuery } from '@tanstack/react-query'
import { AlertOctagon, AlertTriangle, ChevronLeft, ChevronRight, ExternalLink, Info, Sparkles, X } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { api } from '@/api'
import { useSession } from '@/app/session-context'
import { Button } from '@/components/ui/button'
import { safeStorageGet, safeStorageSet } from '@/lib/safe-storage'
import { cn } from '@/lib/utils'

const DISMISSED_STORAGE_KEY = 'luna.announcement.dismissed.v1'

// Ergonomic reading-time dwell bounds (WCAG 2.2.2 / NNG banner readability sweet spot):
// 4s orientation base + 80ms/char, clamped to [5s, 9s].
const BANNER_BASE_DWELL_MS = 4000
const BANNER_MS_PER_CHAR = 80
const BANNER_MIN_DWELL_MS = 5000
const BANNER_MAX_DWELL_MS = 9000
const BANNER_RESUME_GRACE_MS = 400

function calculateBannerDwellMs(text: string): number {
  const charCount = Array.from(text.trim()).length
  const computed = BANNER_BASE_DWELL_MS + charCount * BANNER_MS_PER_CHAR
  return Math.min(BANNER_MAX_DWELL_MS, Math.max(BANNER_MIN_DWELL_MS, computed))
}

function readDismissedMap(): Record<string, string> {
  const raw = safeStorageGet(DISMISSED_STORAGE_KEY)
  if (!raw)
    return {}
  try {
    const parsed = JSON.parse(raw) as unknown
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed))
      return parsed as Record<string, string>
  }
  catch {
    return {}
  }
  return {}
}

function writeDismissedMap(next: Record<string, string>) {
  safeStorageSet(DISMISSED_STORAGE_KEY, JSON.stringify(next))
}

function bannerToneClasses(tone: AnnouncementTone) {
  switch (tone) {
    case 'danger':
      return 'border-danger/25 bg-danger/10 text-foreground'
    case 'warning':
      return 'border-warning/30 bg-warning/10 text-foreground'
    case 'promo':
      return 'border-primary/25 bg-primary/10 text-foreground'
    default:
      return 'border-info/25 bg-info/10 text-foreground'
  }
}

function bannerProgressClasses(tone: AnnouncementTone) {
  switch (tone) {
    case 'danger':
      return 'bg-danger/45'
    case 'warning':
      return 'bg-warning/50'
    case 'promo':
      return 'bg-primary/40'
    default:
      return 'bg-info/40'
  }
}

function BannerToneIcon({ tone }: { tone: AnnouncementTone }) {
  switch (tone) {
    case 'danger':
      return <AlertOctagon aria-hidden="true" className="size-4 shrink-0 text-danger" />
    case 'warning':
      return <AlertTriangle aria-hidden="true" className="size-4 shrink-0 text-warning" />
    case 'promo':
      return <Sparkles aria-hidden="true" className="size-4 shrink-0 text-primary-text" />
    default:
      return <Info aria-hidden="true" className="size-4 shrink-0 text-info" />
  }
}

function isExternalLink(url: string) {
  return url.startsWith('https://')
}

function readPrefersReducedMotion(): boolean {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function')
    return false
  return window.matchMedia('(prefers-reduced-motion: reduce)').matches
}

function readDocumentHidden(): boolean {
  if (typeof document === 'undefined')
    return false
  return document.visibilityState === 'hidden'
}

export function AnnouncementBanner() {
  const { t } = useTranslation()
  const { user } = useSession()
  const [dismissed, setDismissed] = useState<Record<string, string>>(() => readDismissedMap())
  const [activeIndex, setActiveIndex] = useState(0)
  const [isHovered, setIsHovered] = useState(false)
  const [isFocused, setIsFocused] = useState(false)
  const [isDocumentHidden, setIsDocumentHidden] = useState(() => readDocumentHidden())
  const [prefersReducedMotion, setPrefersReducedMotion] = useState(() => readPrefersReducedMotion())

  const activeSlideKeyRef = useRef('')
  const remainingMsRef = useRef(BANNER_MIN_DWELL_MS)
  const startedAtRef = useRef<number | null>(null)

  useEffect(() => {
    if (typeof document === 'undefined')
      return
    const handleVisibilityChange = () => {
      setIsDocumentHidden(document.visibilityState === 'hidden')
    }
    document.addEventListener('visibilitychange', handleVisibilityChange)
    return () => document.removeEventListener('visibilitychange', handleVisibilityChange)
  }, [])

  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function')
      return
    const mediaQuery = window.matchMedia('(prefers-reduced-motion: reduce)')
    const handleChange = (event: MediaQueryListEvent) => {
      setPrefersReducedMotion(event.matches)
    }
    mediaQuery.addEventListener('change', handleChange)
    return () => mediaQuery.removeEventListener('change', handleChange)
  }, [])

  const banners = useQuery({
    queryKey: ['announcements', 'banners'],
    queryFn: api.listActiveAnnouncementBanners,
    enabled: Boolean(user),
    staleTime: 60_000,
    refetchOnWindowFocus: true,
  })

  const visibleItems = useMemo<Announcement[]>(() => {
    const items = banners.data?.items ?? []
    return items.filter(item => !item.bannerDismissible || dismissed[item.id] !== item.updatedAt)
  }, [banners.data?.items, dismissed])

  const safeIndex = visibleItems.length > 0 ? activeIndex % visibleItems.length : 0
  const current = visibleItems[safeIndex]
  const displayText = current ? (current.bannerText.trim() || current.title) : ''
  const dwellMs = useMemo(() => calculateBannerDwellMs(displayText), [displayText])
  const slideKey = current ? `${current.id}:${safeIndex}:${visibleItems.length}` : ''
  const canAutoRotate = Boolean(user) && visibleItems.length > 1 && !prefersReducedMotion
  const isPaused = isHovered || isFocused || isDocumentHidden

  useEffect(() => {
    if (!canAutoRotate || !slideKey) {
      startedAtRef.current = null
      activeSlideKeyRef.current = ''
      return
    }

    if (activeSlideKeyRef.current !== slideKey) {
      activeSlideKeyRef.current = slideKey
      remainingMsRef.current = dwellMs
    }

    if (isPaused)
      return

    startedAtRef.current = Date.now()
    const timer = window.setTimeout(() => {
      startedAtRef.current = null
      activeSlideKeyRef.current = ''
      setActiveIndex(prev => (prev + 1) % visibleItems.length)
    }, remainingMsRef.current)

    return () => {
      window.clearTimeout(timer)
      if (startedAtRef.current !== null) {
        const elapsed = Date.now() - startedAtRef.current
        remainingMsRef.current = Math.max(BANNER_RESUME_GRACE_MS, remainingMsRef.current - elapsed)
        startedAtRef.current = null
      }
    }
  }, [canAutoRotate, dwellMs, isPaused, slideKey, visibleItems.length])

  if (!user || !current)
    return null

  const handleDismiss = () => {
    const next = { ...dismissed, [current.id]: current.updatedAt }
    setDismissed(next)
    writeDismissedMap(next)
    setActiveIndex(0)
  }

  return (
    <div
      aria-live={visibleItems.length > 1 ? 'off' : 'polite'}
      className={cn(
        'relative flex shrink-0 items-center justify-between gap-2 overflow-hidden border-b px-page-inline py-2 text-xs transition-colors duration-200',
        bannerToneClasses(current.tone),
      )}
      data-paused={isPaused ? 'true' : 'false'}
      data-slot="announcement-banner"
      role="status"
      onBlurCapture={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget as Node | null))
          setIsFocused(false)
      }}
      onFocusCapture={() => setIsFocused(true)}
      onMouseEnter={() => setIsHovered(true)}
      onMouseLeave={() => setIsHovered(false)}
    >
      <div
        key={current.id}
        className={cn(
          'flex min-w-0 flex-1 items-center gap-2',
          visibleItems.length > 1 && 'luna-banner-slide-in',
        )}
      >
        <BannerToneIcon tone={current.tone} />
        <Link
          className="min-w-0 truncate font-medium text-foreground underline-offset-2 hover:underline"
          to={`/announcements/${encodeURIComponent(current.id)}`}
        >
          {displayText}
        </Link>
        {current.bannerLinkUrl
          ? isExternalLink(current.bannerLinkUrl)
            ? (
                <a
                  className="inline-flex shrink-0 items-center gap-1 font-medium text-primary-text hover:underline"
                  href={current.bannerLinkUrl}
                  rel="noreferrer noopener"
                  target="_blank"
                >
                  {t('announcementsPage.bannerLearnMore')}
                  <ExternalLink aria-hidden="true" className="size-3" />
                </a>
              )
            : (
                <Link
                  className="inline-flex shrink-0 items-center gap-1 font-medium text-primary-text hover:underline"
                  to={current.bannerLinkUrl}
                >
                  {t('announcementsPage.bannerLearnMore')}
                </Link>
              )
          : (
              <Link
                className="hidden shrink-0 font-medium text-primary-text hover:underline sm:inline"
                to={`/announcements/${encodeURIComponent(current.id)}`}
              >
                {t('announcementsPage.viewDetail')}
              </Link>
            )}
      </div>

      <div className="flex shrink-0 items-center gap-1">
        {visibleItems.length > 1 && (
          <div className="flex items-center gap-0.5 text-[11px] text-muted-foreground">
            <Button
              aria-label={t('announcementsPage.previousBanner')}
              className="size-6"
              size="icon"
              variant="ghost"
              onClick={() => setActiveIndex(prev => (prev - 1 + visibleItems.length) % visibleItems.length)}
            >
              <ChevronLeft aria-hidden="true" className="size-3.5" />
            </Button>
            <span className="tabular-nums">
              {safeIndex + 1}
              /
              {visibleItems.length}
            </span>
            <Button
              aria-label={t('announcementsPage.nextBanner')}
              className="size-6"
              size="icon"
              variant="ghost"
              onClick={() => setActiveIndex(prev => (prev + 1) % visibleItems.length)}
            >
              <ChevronRight aria-hidden="true" className="size-3.5" />
            </Button>
          </div>
        )}
        {current.bannerDismissible && (
          <Button
            aria-label={t('announcementsPage.dismissBanner')}
            className="size-6 text-muted-foreground hover:text-foreground"
            size="icon"
            variant="ghost"
            onClick={handleDismiss}
          >
            <X aria-hidden="true" className="size-3.5" />
          </Button>
        )}
      </div>

      {canAutoRotate && (
        <div
          key={slideKey}
          aria-hidden="true"
          className={cn(
            'pointer-events-none absolute inset-x-0 bottom-0 h-[2px] origin-left',
            bannerProgressClasses(current.tone),
          )}
          data-slot="announcement-banner-progress"
          style={{
            animation: `luna-devops-banner-progress ${dwellMs}ms linear forwards`,
            animationPlayState: isPaused ? 'paused' : 'running',
          }}
        />
      )}
    </div>
  )
}
