import type { Announcement, AnnouncementStatus, AnnouncementTone } from '@/api'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Megaphone, MoreHorizontal, Pencil, Pin, Plus, RefreshCw, Send, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { toast } from 'sonner'
import { api } from '@/api'
import { useSession } from '@/app/session-context'
import { ConfirmDialog } from '@/components/common/confirm-dialog'
import { EmptyState } from '@/components/common/empty-state'
import { ErrorState } from '@/components/common/error-state'
import { PageChromeTools } from '@/components/common/page-chrome'
import { PageShell } from '@/components/common/page-shell'
import { StatusBadge } from '@/components/common/status-badge'
import { formatSmartDateTime } from '@/components/common/time-format'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { isPlatformAdmin } from '@/lib/roles'
import { usePaginationSearchParams } from '@/lib/use-pagination-search-params'
import { cn } from '@/lib/utils'
import { AnnouncementDeliverDialog } from './announcement-deliver-dialog'
import { AnnouncementEditorDialog } from './announcement-editor-dialog'
import {
  announcementStatusBadgeTone,
  announcementStatusLabel,
  announcementToneBadgeTone,
  announcementToneLabel,
} from './announcement-tone'

export function AnnouncementsPage() {
  const { t } = useTranslation()
  const { user } = useSession()
  const queryClient = useQueryClient()
  const isAdmin = isPlatformAdmin(user?.role)

  const { page, pageSize, setPage } = usePaginationSearchParams({ defaultPageSize: 20 })
  const [search, setSearch] = useState('')
  const [toneFilter, setToneFilter] = useState<AnnouncementTone | 'all'>('all')
  const [statusFilter, setStatusFilter] = useState<AnnouncementStatus | 'all'>('all')
  const [editorState, setEditorState] = useState<{ open: boolean, target: Announcement | null }>({ open: false, target: null })
  const [deliverTarget, setDeliverTarget] = useState<Announcement | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Announcement | null>(null)

  const listQuery = useQuery({
    queryKey: ['announcements', 'list', page, pageSize, search, toneFilter, isAdmin ? statusFilter : 'published'],
    queryFn: () => api.listAnnouncements({
      page,
      pageSize,
      search: search.trim() || undefined,
      tone: toneFilter,
      ...(isAdmin ? { status: statusFilter } : {}),
    }),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => api.deleteAnnouncement(id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['announcements'] })
      setDeleteTarget(null)
      toast.success(t('announcementsPage.deletedToast'))
    },
    onError: () => {
      toast.error(t('announcementsPage.deleteFailed'))
    },
  })

  const items = listQuery.data?.items ?? []
  const totalPages = listQuery.data?.totalPages ?? 1

  return (
    <PageShell>
      <PageChromeTools>
        <Button
          size="sm"
          variant="outline"
          onClick={() => void listQuery.refetch()}
        >
          <RefreshCw aria-hidden="true" className={cn('mr-1.5 size-3.5', listQuery.isFetching && 'animate-spin')} />
          {t('common.refresh')}
        </Button>
        {isAdmin && (
          <Button size="sm" onClick={() => setEditorState({ open: true, target: null })}>
            <Plus aria-hidden="true" className="mr-1.5 size-3.5" />
            {t('announcementsPage.createButton')}
          </Button>
        )}
      </PageChromeTools>

      <div className="flex flex-wrap items-center gap-2">
        <Input
          className="h-9 w-full sm:max-w-xs"
          placeholder={t('announcementsPage.searchPlaceholder')}
          value={search}
          onChange={(event) => {
            setSearch(event.target.value)
            setPage(1)
          }}
        />
        <Select
          value={toneFilter}
          onValueChange={(value) => {
            setToneFilter(value as AnnouncementTone | 'all')
            setPage(1)
          }}
        >
          <SelectTrigger className="h-9 w-36">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{t('announcementsPage.allTones')}</SelectItem>
            <SelectItem value="info">{t('announcementsPage.tones.info')}</SelectItem>
            <SelectItem value="warning">{t('announcementsPage.tones.warning')}</SelectItem>
            <SelectItem value="danger">{t('announcementsPage.tones.danger')}</SelectItem>
            <SelectItem value="promo">{t('announcementsPage.tones.promo')}</SelectItem>
          </SelectContent>
        </Select>
        {isAdmin && (
          <Select
            value={statusFilter}
            onValueChange={(value) => {
              setStatusFilter(value as AnnouncementStatus | 'all')
              setPage(1)
            }}
          >
            <SelectTrigger className="h-9 w-36">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t('announcementsPage.allStatuses')}</SelectItem>
              <SelectItem value="published">{t('announcementsPage.statuses.published')}</SelectItem>
              <SelectItem value="draft">{t('announcementsPage.statuses.draft')}</SelectItem>
              <SelectItem value="archived">{t('announcementsPage.statuses.archived')}</SelectItem>
            </SelectContent>
          </Select>
        )}
      </div>

      {listQuery.isLoading
        ? (
            <div className="grid gap-3">
              <Skeleton className="h-24 w-full" />
              <Skeleton className="h-24 w-full" />
              <Skeleton className="h-24 w-full" />
            </div>
          )
        : listQuery.isError
          ? (
              <ErrorState
                description={t('announcementsPage.loadFailedDescription')}
                retrying={listQuery.isFetching}
                title={t('announcementsPage.loadFailedTitle')}
                onRetry={() => void listQuery.refetch()}
              />
            )
          : items.length === 0
            ? (
                <EmptyState
                  actions={isAdmin
                    ? (
                        <Button size="sm" onClick={() => setEditorState({ open: true, target: null })}>
                          <Plus aria-hidden="true" className="mr-1.5 size-3.5" />
                          {t('announcementsPage.createButton')}
                        </Button>
                      )
                    : undefined}
                  description={t('announcementsPage.emptyDescription')}
                  icon={<Megaphone aria-hidden="true" className="size-5" />}
                  title={t('announcementsPage.emptyTitle')}
                />
              )
            : (
                <div className="grid gap-3">
                  {items.map(item => (
                    <article
                      key={item.id}
                      className="flex flex-col gap-2 rounded-card border border-border bg-surface p-4 transition-colors hover:border-border-strong"
                    >
                      <div className="flex items-start justify-between gap-3">
                        <div className="min-w-0 flex-1">
                          <div className="mb-1.5 flex flex-wrap items-center gap-1.5">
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
                            {isAdmin && item.bannerEnabled && (
                              <StatusBadge tone="neutral">{t('announcementsPage.bannerBadge')}</StatusBadge>
                            )}
                          </div>
                          <Link
                            className="block truncate text-base font-semibold text-foreground hover:text-primary-text hover:underline"
                            to={`/announcements/${encodeURIComponent(item.id)}`}
                          >
                            {item.title}
                          </Link>
                          {item.summary && (
                            <p className="mt-1 line-clamp-2 text-sm text-muted-foreground">{item.summary}</p>
                          )}
                        </div>

                        <div className="flex shrink-0 items-center gap-2">
                          <span className="text-xs text-muted-foreground">
                            {formatSmartDateTime(item.publishedAt || item.createdAt, t)}
                          </span>
                          {isAdmin && (
                            <DropdownMenu>
                              <DropdownMenuTrigger asChild>
                                <Button aria-label={t('common.actions')} size="icon" variant="ghost">
                                  <MoreHorizontal aria-hidden="true" className="size-4" />
                                </Button>
                              </DropdownMenuTrigger>
                              <DropdownMenuContent align="end">
                                <DropdownMenuItem onSelect={() => setEditorState({ open: true, target: item })}>
                                  <Pencil aria-hidden="true" className="mr-2 size-4" />
                                  {t('common.edit')}
                                </DropdownMenuItem>
                                {item.status === 'published' && (
                                  <DropdownMenuItem onSelect={() => setDeliverTarget(item)}>
                                    <Send aria-hidden="true" className="mr-2 size-4" />
                                    {t('announcementsPage.deliverAction')}
                                  </DropdownMenuItem>
                                )}
                                <DropdownMenuSeparator />
                                <DropdownMenuItem
                                  className="text-danger focus:text-danger"
                                  onSelect={() => setDeleteTarget(item)}
                                >
                                  <Trash2 aria-hidden="true" className="mr-2 size-4" />
                                  {t('common.delete')}
                                </DropdownMenuItem>
                              </DropdownMenuContent>
                            </DropdownMenu>
                          )}
                        </div>
                      </div>
                    </article>
                  ))}

                  {totalPages > 1 && (
                    <div className="flex items-center justify-end gap-2 pt-1">
                      <Button
                        disabled={page <= 1}
                        size="sm"
                        variant="outline"
                        onClick={() => setPage(page - 1)}
                      >
                        {t('pagination.previous')}
                      </Button>
                      <span className="text-xs tabular-nums text-muted-foreground">
                        {page}
                        {' / '}
                        {totalPages}
                      </span>
                      <Button
                        disabled={page >= totalPages}
                        size="sm"
                        variant="outline"
                        onClick={() => setPage(page + 1)}
                      >
                        {t('pagination.next')}
                      </Button>
                    </div>
                  )}
                </div>
              )}

      {isAdmin && (
        <>
          <AnnouncementEditorDialog
            announcement={editorState.target}
            open={editorState.open}
            onOpenChange={open => setEditorState(prev => ({ ...prev, open }))}
          />
          <AnnouncementDeliverDialog
            announcement={deliverTarget}
            open={Boolean(deliverTarget)}
            onOpenChange={open => !open && setDeliverTarget(null)}
          />
          <ConfirmDialog
            cancelText={t('common.cancel')}
            confirmText={t('common.delete')}
            confirmVariant="destructive"
            description={t('announcementsPage.deleteConfirmDescription', { title: deleteTarget?.title ?? '' })}
            open={Boolean(deleteTarget)}
            pending={deleteMutation.isPending}
            title={t('announcementsPage.deleteConfirmTitle')}
            onConfirm={() => deleteTarget && deleteMutation.mutate(deleteTarget.id)}
            onOpenChange={open => !open && setDeleteTarget(null)}
          />
        </>
      )}
    </PageShell>
  )
}
