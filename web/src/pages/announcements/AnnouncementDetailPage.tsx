import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, ExternalLink, Pencil, Pin, Send, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { toast } from 'sonner'
import { api } from '@/api'
import { useSession } from '@/app/session-context'
import { ConfirmDialog } from '@/components/common/confirm-dialog'
import { ErrorState } from '@/components/common/error-state'
import { MarkdownContent } from '@/components/common/markdown-content'
import { PageChromeTools } from '@/components/common/page-chrome'
import { PageShell } from '@/components/common/page-shell'
import { StatusBadge } from '@/components/common/status-badge'
import { formatSmartDateTime } from '@/components/common/time-format'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { isPlatformAdmin } from '@/lib/roles'
import { AnnouncementDeliverDialog } from './announcement-deliver-dialog'
import { AnnouncementEditorDialog } from './announcement-editor-dialog'
import {
  announcementStatusBadgeTone,
  announcementStatusLabel,
  announcementToneBadgeTone,
  announcementToneLabel,
} from './announcement-tone'

export function AnnouncementDetailPage() {
  const { announcementId = '' } = useParams()
  const { t } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { user } = useSession()
  const isAdmin = isPlatformAdmin(user?.role)

  const [editorOpen, setEditorOpen] = useState(false)
  const [deliverOpen, setDeliverOpen] = useState(false)
  const [deleteOpen, setDeleteOpen] = useState(false)

  const detailQuery = useQuery({
    queryKey: ['announcements', 'detail', announcementId],
    queryFn: () => api.getAnnouncement(announcementId),
    enabled: Boolean(announcementId),
  })

  const deleteMutation = useMutation({
    mutationFn: () => api.deleteAnnouncement(announcementId),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['announcements'] })
      toast.success(t('announcementsPage.deletedToast'))
      navigate('/announcements')
    },
    onError: () => {
      toast.error(t('announcementsPage.deleteFailed'))
    },
  })

  const item = detailQuery.data

  return (
    <PageShell>
      <PageChromeTools>
        <Button asChild size="sm" variant="outline">
          <Link to="/announcements">
            <ArrowLeft aria-hidden="true" className="mr-1.5 size-3.5" />
            {t('announcementsPage.backToList')}
          </Link>
        </Button>
        {isAdmin && item && (
          <>
            <Button size="sm" variant="outline" onClick={() => setEditorOpen(true)}>
              <Pencil aria-hidden="true" className="mr-1.5 size-3.5" />
              {t('common.edit')}
            </Button>
            {item.status === 'published' && (
              <Button size="sm" onClick={() => setDeliverOpen(true)}>
                <Send aria-hidden="true" className="mr-1.5 size-3.5" />
                {t('announcementsPage.deliverAction')}
              </Button>
            )}
            <Button size="sm" variant="outline" onClick={() => setDeleteOpen(true)}>
              <Trash2 aria-hidden="true" className="mr-1.5 size-3.5 text-danger" />
              {t('common.delete')}
            </Button>
          </>
        )}
      </PageChromeTools>

      {detailQuery.isLoading
        ? (
            <div className="grid gap-3">
              <Skeleton className="h-10 w-2/3" />
              <Skeleton className="h-64 w-full" />
            </div>
          )
        : detailQuery.isError || !item
          ? (
              <ErrorState
                description={t('announcementsPage.notFoundDescription')}
                title={t('announcementsPage.notFoundTitle')}
                onRetry={() => void detailQuery.refetch()}
              />
            )
          : (
              <article className="mx-auto w-full max-w-4xl rounded-card border border-border bg-surface p-6">
                <div className="mb-3 flex flex-wrap items-center gap-1.5">
                  {item.pinned && (
                    <StatusBadge tone="info">
                      <Pin aria-hidden="true" className="mr-1 size-3" />
                      {t('announcementsPage.pinnedBadge')}
                    </StatusBadge>
                  )}
                  <StatusBadge tone={announcementToneBadgeTone(item.tone)}>
                    {announcementToneLabel(item.tone, t)}
                  </StatusBadge>
                  {isAdmin && (
                    <StatusBadge tone={announcementStatusBadgeTone(item.status)}>
                      {announcementStatusLabel(item.status, t)}
                    </StatusBadge>
                  )}
                  <span className="ml-auto text-xs text-muted-foreground">
                    {formatSmartDateTime(item.publishedAt || item.createdAt, t)}
                  </span>
                </div>

                <h1 className="text-xl font-semibold text-foreground">{item.title}</h1>
                {item.summary && (
                  <p className="mt-2 text-sm text-muted-foreground">{item.summary}</p>
                )}

                <div className="mt-6 border-t border-border pt-6">
                  {item.contentMarkdown.trim()
                    ? <MarkdownContent allowImages>{item.contentMarkdown}</MarkdownContent>
                    : <p className="text-sm text-muted-foreground">{item.summary || t('announcementsPage.emptyContent')}</p>}
                </div>

                {item.bannerLinkUrl && (
                  <div className="mt-6 border-t border-border pt-4">
                    {item.bannerLinkUrl.startsWith('https://')
                      ? (
                          <Button asChild size="sm" variant="outline">
                            <a href={item.bannerLinkUrl} rel="noreferrer noopener" target="_blank">
                              {t('announcementsPage.bannerLearnMore')}
                              <ExternalLink aria-hidden="true" className="ml-1.5 size-3.5" />
                            </a>
                          </Button>
                        )
                      : (
                          <Button asChild size="sm" variant="outline">
                            <Link to={item.bannerLinkUrl}>{t('announcementsPage.bannerLearnMore')}</Link>
                          </Button>
                        )}
                  </div>
                )}
              </article>
            )}

      {isAdmin && item && (
        <>
          <AnnouncementEditorDialog
            announcement={item}
            open={editorOpen}
            onOpenChange={setEditorOpen}
            onSaved={() => void detailQuery.refetch()}
          />
          <AnnouncementDeliverDialog
            announcement={item}
            open={deliverOpen}
            onOpenChange={setDeliverOpen}
          />
          <ConfirmDialog
            cancelText={t('common.cancel')}
            confirmText={t('common.delete')}
            confirmVariant="destructive"
            description={t('announcementsPage.deleteConfirmDescription', { title: item.title })}
            open={deleteOpen}
            pending={deleteMutation.isPending}
            title={t('announcementsPage.deleteConfirmTitle')}
            onConfirm={() => deleteMutation.mutate()}
            onOpenChange={setDeleteOpen}
          />
        </>
      )}
    </PageShell>
  )
}
