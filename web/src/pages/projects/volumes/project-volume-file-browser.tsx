import type { ProjectVolume, VolumeBrowseEntry } from '@/api'
import type { ProjectVolumeCapabilities } from '@/lib/project-volume-capabilities'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ArrowUp,
  ChevronRight,
  Copy,
  Download,
  Eye,
  File,
  FileQuestion,
  FileText,
  Folder,
  FolderOpen,
  HardDrive,
  Link2,
  Lock,
  Power,
  RefreshCcw,
  Search,
} from 'lucide-react'
import { Fragment, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { api } from '@/api'
import { EmptyState } from '@/components/common/empty-state'
import { ErrorState } from '@/components/common/error-state'
import { formatSmartDateTime } from '@/components/common/time-format'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { liveObservationQueryPolicy } from '@/lib/live-observation-query'
import { startProjectVolumeFileDownload } from './volume-file-download'

function formatFileSize(value: number) {
  if (value <= 0)
    return '0 B'
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  const index = Math.min(Math.floor(Math.log(value) / Math.log(1024)), units.length - 1)
  return `${(value / 1024 ** index).toFixed(index === 0 ? 0 : 1)} ${units[index]}`
}

function parentPathOf(currentPath: string) {
  if (currentPath === '/' || !currentPath)
    return '/'
  const parts = currentPath.split('/').filter(Boolean)
  parts.pop()
  return parts.length === 0 ? '/' : `/${parts.join('/')}`
}

function breadcrumbSegments(currentPath: string) {
  const parts = currentPath.split('/').filter(Boolean)
  return parts.map((segment, index) => ({
    label: segment,
    path: `/${parts.slice(0, index + 1).join('/')}`,
  }))
}

export function ProjectVolumeFileBrowser({ capabilities, projectId, volume }: {
  capabilities: ProjectVolumeCapabilities
  projectId: string
  volume: ProjectVolume
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [currentPath, setCurrentPath] = useState('/')
  const [filterText, setFilterText] = useState('')
  const [previewTarget, setPreviewTarget] = useState<{ name: string, path: string } | null>(null)
  const [sessionClosed, setSessionClosed] = useState(false)
  const [downloadingPaths, setDownloadingPaths] = useState<ReadonlySet<string>>(() => new Set())

  const eligible = capabilities.canExport
    && volume.volumeMode !== 'Block'
    && volume.lifecycleState === 'ready'
    && capabilities.transferEnabled

  const listing = useQuery({
    ...liveObservationQueryPolicy,
    queryKey: ['project-volume-files', projectId, volume.id, currentPath],
    queryFn: ({ signal }) => api.listProjectVolumeFiles(projectId, volume.id, { path: currentPath }, signal),
    enabled: eligible && !sessionClosed,
    retry: false,
  })

  const closeSession = useMutation({
    mutationFn: () => api.closeProjectVolumeBrowseSession(projectId, volume.id),
    onSuccess: () => {
      setSessionClosed(true)
      setPreviewTarget(null)
      void queryClient.cancelQueries({ queryKey: ['project-volume-files', projectId, volume.id] })
      queryClient.removeQueries({ queryKey: ['project-volume-files', projectId, volume.id] })
      void queryClient.cancelQueries({ queryKey: ['project-volume-file-preview', projectId, volume.id] })
      queryClient.removeQueries({ queryKey: ['project-volume-file-preview', projectId, volume.id] })
      toast.success(t('projectVolumes.browse.sessionClosed'))
    },
    onError: error => toast.error(error.message),
  })

  const segments = useMemo(() => breadcrumbSegments(currentPath), [currentPath])
  const filteredEntries = useMemo(() => {
    const entries = listing.data?.entries ?? []
    const needle = filterText.trim().toLowerCase()
    if (!needle)
      return entries
    return entries.filter(entry => entry.name.toLowerCase().includes(needle))
  }, [filterText, listing.data?.entries])

  if (!capabilities.canExport) {
    return (
      <Alert>
        <Lock className="size-4" />
        <AlertTitle>{t('projectVolumes.browse.permissionRequiredTitle')}</AlertTitle>
        <AlertDescription>{t('projectVolumes.browse.permissionRequiredDescription')}</AlertDescription>
      </Alert>
    )
  }

  if (volume.volumeMode === 'Block') {
    return (
      <Alert>
        <HardDrive className="size-4" />
        <AlertTitle>{t('projectVolumes.browse.blockUnsupportedTitle')}</AlertTitle>
        <AlertDescription>{t('projectVolumes.browse.blockUnsupportedDescription')}</AlertDescription>
      </Alert>
    )
  }

  if (volume.lifecycleState !== 'ready') {
    return (
      <Alert>
        <AlertTitle>{t('projectVolumes.browse.notReadyTitle')}</AlertTitle>
        <AlertDescription>{t('projectVolumes.browse.notReadyDescription')}</AlertDescription>
      </Alert>
    )
  }

  if (!capabilities.transferEnabled) {
    return (
      <Alert>
        <AlertTitle>{t('projectVolumes.browse.unavailableTitle')}</AlertTitle>
        <AlertDescription>{t('projectVolumes.browse.unavailableDescription')}</AlertDescription>
      </Alert>
    )
  }

  if (sessionClosed) {
    return (
      <EmptyState
        actions={(
          <Button size="sm" type="button" onClick={() => setSessionClosed(false)}>
            <FolderOpen className="size-4" />
            {t('projectVolumes.browse.reopenSession')}
          </Button>
        )}
        description={t('projectVolumes.browse.sessionClosedDescription')}
        icon={<Power className="size-5" />}
        title={t('projectVolumes.browse.sessionClosedTitle')}
      />
    )
  }

  function navigateTo(nextPath: string) {
    setFilterText('')
    setCurrentPath(nextPath)
  }

  async function triggerDownload(entry: { name: string, path: string }) {
    if (downloadingPaths.has(entry.path))
      return
    setDownloadingPaths((current) => {
      const next = new Set(current)
      next.add(entry.path)
      return next
    })
    try {
      await startProjectVolumeFileDownload({
        filename: entry.name,
        path: entry.path,
        projectId,
        volumeId: volume.id,
      })
      toast.success(t('projectVolumes.browse.downloadStarted', { name: entry.name }))
    }
    catch (error) {
      toast.error(error instanceof Error ? error.message : t('errors.request.failed'))
    }
    finally {
      setDownloadingPaths((current) => {
        if (!current.has(entry.path))
          return current
        const next = new Set(current)
        next.delete(entry.path)
        return next
      })
    }
  }

  return (
    <div className="grid min-w-0 gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-control border border-border bg-surface-subtle px-3 py-2">
        <nav aria-label={t('projectVolumes.browse.breadcrumbLabel')} className="flex min-w-0 flex-1 flex-wrap items-center gap-1 text-sm">
          <Button
            className="h-7 px-2 font-mono text-xs"
            size="sm"
            type="button"
            variant={currentPath === '/' ? 'secondary' : 'ghost'}
            onClick={() => navigateTo('/')}
          >
            /
          </Button>
          {segments.map((segment, index) => {
            const isLast = index === segments.length - 1
            return (
              <Fragment key={segment.path}>
                <ChevronRight className="size-3.5 shrink-0 text-muted-foreground" />
                <Button
                  className="h-7 max-w-44 justify-start px-2 font-mono text-xs"
                  size="sm"
                  title={segment.label}
                  type="button"
                  variant={isLast ? 'secondary' : 'ghost'}
                  onClick={() => navigateTo(segment.path)}
                >
                  <span className="truncate">{segment.label}</span>
                </Button>
              </Fragment>
            )
          })}
        </nav>
        <div className="flex flex-wrap items-center gap-1.5">
          {currentPath !== '/' && (
            <Button
              aria-label={t('projectVolumes.browse.goUp')}
              size="sm"
              type="button"
              variant="outline"
              onClick={() => navigateTo(parentPathOf(currentPath))}
            >
              <ArrowUp className="size-3.5" />
              {t('projectVolumes.browse.goUp')}
            </Button>
          )}
          <Button
            aria-label={t('projectVolumes.browse.refresh')}
            disabled={listing.isFetching}
            size="sm"
            type="button"
            variant="outline"
            onClick={() => void listing.refetch()}
          >
            <RefreshCcw className={listing.isFetching ? 'size-3.5 animate-spin' : 'size-3.5'} />
            {t('projectVolumes.browse.refresh')}
          </Button>
          <Button
            aria-label={t('projectVolumes.browse.closeSession')}
            disabled={closeSession.isPending}
            size="sm"
            title={t('projectVolumes.browse.closeSessionHint')}
            type="button"
            variant="ghost"
            onClick={() => closeSession.mutate()}
          >
            <Power className="size-3.5" />
            {t('projectVolumes.browse.closeSession')}
          </Button>
        </div>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="relative min-w-48 flex-1">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            aria-label={t('projectVolumes.browse.filterPlaceholder')}
            className="h-8 pl-8 text-sm"
            placeholder={t('projectVolumes.browse.filterPlaceholder')}
            value={filterText}
            onChange={event => setFilterText(event.target.value)}
          />
        </div>
        <p className="text-xs text-muted-foreground">{t('projectVolumes.browse.sessionPolicyNote')}</p>
      </div>

      {listing.isPending
        ? (
            <div className="grid gap-2 rounded-container border border-border p-4">
              <p className="text-xs text-muted-foreground">{t('projectVolumes.browse.loadingHint')}</p>
              <Skeleton className="h-9 w-full" />
              <Skeleton className="h-9 w-full" />
              <Skeleton className="h-9 w-full" />
            </div>
          )
        : listing.isError
          ? (
              <ErrorState
                description={listing.error.message}
                retrying={listing.isFetching}
                title={t('projectVolumes.browse.loadFailedTitle')}
                onRetry={() => void listing.refetch()}
              />
            )
          : (
              <>
                {listing.data?.truncated && (
                  <Alert>
                    <AlertDescription>{t('projectVolumes.browse.truncatedNotice', { count: listing.data.totalReturned })}</AlertDescription>
                  </Alert>
                )}
                {filteredEntries.length === 0
                  ? (
                      <EmptyState
                        actions={filterText.trim()
                          ? (
                              <Button size="sm" type="button" variant="outline" onClick={() => setFilterText('')}>
                                {t('projectVolumes.clearFilters')}
                              </Button>
                            )
                          : undefined}
                        icon={<Folder className="size-5" />}
                        mode={filterText.trim() ? 'filtered' : 'actionable'}
                        title={filterText.trim()
                          ? t('projectVolumes.browse.noFilterMatches')
                          : t('projectVolumes.browse.emptyDirectory')}
                      />
                    )
                  : (
                      <div className="overflow-x-auto rounded-container border border-border">
                        <table className="w-full border-collapse text-left text-sm">
                          <thead className="border-b border-border bg-surface-subtle text-xs text-muted-foreground">
                            <tr>
                              <th className="px-3 py-2 font-medium">{t('projectVolumes.browse.columnName')}</th>
                              <th className="px-3 py-2 font-medium">{t('projectVolumes.browse.columnPermissions')}</th>
                              <th className="px-3 py-2 text-right font-medium">{t('projectVolumes.browse.columnSize')}</th>
                              <th className="px-3 py-2 font-medium">{t('projectVolumes.browse.columnModified')}</th>
                              <th className="px-3 py-2 text-right font-medium">{t('projectVolumes.browse.columnActions')}</th>
                            </tr>
                          </thead>
                          <tbody className="divide-y divide-border">
                            {filteredEntries.map(entry => (
                              <FileBrowserRow
                                key={entry.path}
                                downloading={downloadingPaths.has(entry.path)}
                                entry={entry}
                                onDownload={() => void triggerDownload(entry)}
                                onOpenDirectory={() => navigateTo(entry.path)}
                                onPreview={() => setPreviewTarget({ name: entry.name, path: entry.path })}
                              />
                            ))}
                          </tbody>
                        </table>
                      </div>
                    )}
              </>
            )}

      <VolumeFilePreviewDialog
        downloading={Boolean(previewTarget && downloadingPaths.has(previewTarget.path))}
        projectId={projectId}
        target={previewTarget}
        volumeId={volume.id}
        onDownload={entry => void triggerDownload(entry)}
        onOpenChange={(open) => {
          if (!open)
            setPreviewTarget(null)
        }}
      />
    </div>
  )
}

function FileBrowserRow({ downloading, entry, onDownload, onOpenDirectory, onPreview }: {
  downloading: boolean
  entry: VolumeBrowseEntry
  onDownload: () => void
  onOpenDirectory: () => void
  onPreview: () => void
}) {
  const { t } = useTranslation()
  const isDir = entry.type === 'dir'
  const isFile = entry.type === 'file'
  const isSymlink = entry.type === 'symlink'
  const canOpenDir = isDir && entry.readable
  const canReadFile = isFile && entry.readable

  return (
    <tr className="hover:bg-surface-subtle/60">
      <td className="max-w-72 px-3 py-2">
        <div className="flex min-w-0 items-center gap-2">
          {isDir
            ? <Folder className="size-4 shrink-0 text-primary" />
            : isFile
              ? <FileText className="size-4 shrink-0 text-muted-foreground" />
              : isSymlink
                ? <Link2 className="size-4 shrink-0 text-muted-foreground" />
                : <FileQuestion className="size-4 shrink-0 text-muted-foreground" />}
          <div className="min-w-0">
            {canOpenDir
              ? (
                  <button
                    className="block max-w-full truncate text-left font-medium hover:underline focus-visible:underline focus-visible:outline-none"
                    title={entry.name}
                    type="button"
                    onClick={onOpenDirectory}
                  >
                    {entry.name}
                  </button>
                )
              : canReadFile
                ? (
                    <button
                      className="block max-w-full truncate text-left font-normal hover:underline focus-visible:underline focus-visible:outline-none"
                      title={entry.name}
                      type="button"
                      onClick={onPreview}
                    >
                      {entry.name}
                    </button>
                  )
                : (
                    <span className="block max-w-full truncate text-muted-foreground" title={entry.name}>
                      {entry.name}
                    </span>
                  )}
            {isSymlink && entry.symlinkTarget && (
              <p className="truncate font-mono text-xs text-muted-foreground" title={entry.symlinkTarget}>
                →
                {' '}
                {entry.symlinkTarget}
              </p>
            )}
          </div>
        </div>
      </td>
      <td className="px-3 py-2 whitespace-nowrap">
        <div className="flex items-center gap-1.5">
          <span className="font-mono text-xs text-muted-foreground">{entry.mode}</span>
          {!entry.readable && !isSymlink && (
            <Badge variant="outline">
              <Lock className="size-3" />
              {t('projectVolumes.browse.unreadable')}
            </Badge>
          )}
          {isSymlink && (
            <Badge variant="outline">{t('projectVolumes.browse.symlinkBadge')}</Badge>
          )}
        </div>
      </td>
      <td className="px-3 py-2 text-right font-mono text-xs whitespace-nowrap text-muted-foreground">
        {isFile ? formatFileSize(entry.sizeBytes) : '—'}
      </td>
      <td className="px-3 py-2 text-xs whitespace-nowrap text-muted-foreground">
        {formatSmartDateTime(entry.modTime, t)}
      </td>
      <td className="px-3 py-2 text-right whitespace-nowrap">
        <div className="inline-flex items-center justify-end gap-1">
          {canReadFile && (
            <>
              <Button
                aria-label={t('projectVolumes.browse.previewFile', { name: entry.name })}
                size="sm"
                type="button"
                variant="ghost"
                onClick={onPreview}
              >
                <Eye className="size-3.5" />
                {t('projectVolumes.browse.preview')}
              </Button>
              <Button
                aria-label={t('projectVolumes.browse.downloadFile', { name: entry.name })}
                disabled={downloading}
                size="sm"
                type="button"
                variant="ghost"
                onClick={onDownload}
              >
                <Download className="size-3.5" />
                {t('projectVolumes.browse.download')}
              </Button>
            </>
          )}
        </div>
      </td>
    </tr>
  )
}

function VolumeFilePreviewDialog({ downloading, onDownload, onOpenChange, projectId, target, volumeId }: {
  downloading: boolean
  onDownload: (entry: { name: string, path: string }) => void
  onOpenChange: (open: boolean) => void
  projectId: string
  target: { name: string, path: string } | null
  volumeId: string
}) {
  const { t } = useTranslation()
  const preview = useQuery({
    ...liveObservationQueryPolicy,
    queryKey: ['project-volume-file-preview', projectId, volumeId, target?.path],
    queryFn: ({ signal }) => api.previewProjectVolumeFile(projectId, volumeId, { path: target!.path }, signal),
    enabled: Boolean(target),
    retry: false,
  })
  const hasFreshPreview = !preview.isPending && !preview.isError && Boolean(preview.data)

  async function copyContent() {
    if (!hasFreshPreview || !preview.data?.content)
      return
    try {
      await navigator.clipboard.writeText(preview.data.content)
      toast.success(t('projectVolumes.browse.copied'))
    }
    catch {
      toast.error(t('errors.request.failed'))
    }
  }

  return (
    <Dialog open={Boolean(target)} onOpenChange={onOpenChange}>
      <DialogContent className="w-[min(94vw,56rem)] max-w-none grid-cols-1 sm:max-w-none">
        <DialogHeader className="min-w-0">
          <DialogTitle className="flex min-w-0 items-center gap-2 font-mono text-sm">
            <File className="size-4 shrink-0" />
            <span className="truncate" title={target?.name}>{target?.name}</span>
          </DialogTitle>
          <DialogDescription className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 font-mono text-xs">
            <span className="min-w-0 truncate" title={target?.path}>{target?.path}</span>
            {hasFreshPreview && preview.data && (
              <span className="shrink-0">
                ·
                {' '}
                {formatFileSize(preview.data.sizeBytes)}
                {' '}
                ·
                {' '}
                {preview.data.contentType}
              </span>
            )}
          </DialogDescription>
        </DialogHeader>

        {preview.isPending
          ? <Skeleton className="h-64 w-full rounded-control" />
          : preview.isError
            ? (
                <ErrorState
                  description={preview.error.message}
                  retrying={preview.isFetching}
                  title={t('projectVolumes.browse.previewFailedTitle')}
                  onRetry={() => void preview.refetch()}
                />
              )
            : preview.data && (
              <div className="grid min-w-0 gap-3">
                {preview.data.isBinary
                  ? (
                      <Alert>
                        <AlertTitle>{t('projectVolumes.browse.binaryFileTitle')}</AlertTitle>
                        <AlertDescription>{t('projectVolumes.browse.binaryFileDescription')}</AlertDescription>
                      </Alert>
                    )
                  : (
                      <>
                        {preview.data.truncated && (
                          <Alert>
                            <AlertDescription>{t('projectVolumes.browse.previewTruncatedNotice')}</AlertDescription>
                          </Alert>
                        )}
                        <pre className="max-h-[60dvh] overflow-auto rounded-control border border-border bg-surface-inset p-4 font-mono text-xs leading-relaxed whitespace-pre-wrap break-words">
                          {preview.data.content || t('projectVolumes.browse.emptyFileContent')}
                        </pre>
                      </>
                    )}
              </div>
            )}

        <DialogFooter>
          {hasFreshPreview && preview.data && !preview.data.isBinary && preview.data.content && (
            <Button type="button" variant="outline" onClick={() => void copyContent()}>
              <Copy className="size-4" />
              {t('projectVolumes.browse.copy')}
            </Button>
          )}
          {target && (
            <Button disabled={downloading} type="button" variant="outline" onClick={() => onDownload(target)}>
              <Download className="size-4" />
              {t('projectVolumes.browse.download')}
            </Button>
          )}
          <Button type="button" variant="secondary" onClick={() => onOpenChange(false)}>
            {t('common.close')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
