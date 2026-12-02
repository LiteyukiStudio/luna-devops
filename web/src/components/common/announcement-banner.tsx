import type { Announcement, AnnouncementTone } from '@/api'
import { useQuery } from '@tanstack/react-query'
import { AlertOctagon, AlertTriangle, ChevronLeft, ChevronRight, ExternalLink, Info, Sparkles, X } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { api } from '@/api'
import { useSession } from '@/app/session-context'
import { Button } from '@/components/ui/button'
import { safeStorageGet, safeStorageSet } from '@/lib/safe-storage'
import { cn } from '@/lib/utils'

const DISMISSED_STORAGE_KEY = 'luna.announcement.dismissed.v1'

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

export function AnnouncementBanner() {
  const { t } = useTranslation()
  const { user } = useSession()
  const [dismissed, setDismissed] = useState<Record<string, string>>(() => readDismissedMap())
  const [activeIndex, setActiveIndex] = useState(0)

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

  if (!user || visibleItems.length === 0)
    return null

  const safeIndex = activeIndex % visibleItems.length
  const current = visibleItems[safeIndex]
  const displayText = current.bannerText.trim() || current.title

  const handleDismiss = () => {
    const next = { ...dismissed, [current.id]: current.updatedAt }
    setDismissed(next)
    writeDismissedMap(next)
    setActiveIndex(0)
  }

  return (
    <div
      className={cn(
        'flex shrink-0 items-center justify-between gap-2 border-b px-page-inline py-2 text-xs',
        bannerToneClasses(current.tone),
      )}
      data-slot="announcement-banner"
      role="status"
    >
      <div className="flex min-w-0 flex-1 items-center gap-2">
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
    </div>
  )
}
