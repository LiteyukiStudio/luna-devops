import type { ScheduledJob, ScheduledJobRun } from '@/api/domains/scheduled-jobs'
import { useQuery } from '@tanstack/react-query'
import { RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '@/api'
import { EmptyState } from '@/components/common/empty-state'
import { ErrorState } from '@/components/common/error-state'
import { PaginationController } from '@/components/common/pagination'
import { formatSmartDateTime } from '@/components/common/time-format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { Skeleton } from '@/components/ui/skeleton'

function runStatusVariant(status: ScheduledJobRun['status']): 'default' | 'secondary' | 'destructive' | 'outline' {
  switch (status) {
    case 'succeeded':
      return 'default'
    case 'failed':
    case 'timed_out':
      return 'destructive'
    case 'running':
    case 'queued':
      return 'secondary'
    default:
      return 'outline'
  }
}

export function ScheduledJobRunsSheet({
  projectId,
  job,
  onClose,
}: {
  projectId: string
  job: ScheduledJob | null
  onClose: () => void
}) {
  const { t } = useTranslation()
  const [page, setPage] = useState(1)
  const [selectedRunId, setSelectedRunId] = useState<string | null>(null)

  const runsQuery = useQuery({
    queryKey: ['scheduled-job-runs', projectId, job?.id, page],
    queryFn: ({ signal }) => api.listScheduledJobRuns(projectId, job!.id, { page, pageSize: 15, sortBy: 'createdAt', sortOrder: 'desc' }, signal),
    enabled: Boolean(projectId && job?.id),
    refetchInterval: (query) => {
      const items = query.state.data?.items ?? []
      return items.some(r => r.status === 'queued' || r.status === 'running') ? 3000 : false
    },
  })

  const items = runsQuery.data?.items ?? []
  const total = runsQuery.data?.total ?? 0
  const selectedRun = items.find(r => r.id === selectedRunId)

  const logQuery = useQuery({
    queryKey: ['scheduled-job-run-log', projectId, job?.id, selectedRunId, selectedRun?.status],
    queryFn: ({ signal }) => api.getScheduledJobRunLog(projectId, job!.id, selectedRunId!, signal),
    enabled: Boolean(projectId && job?.id && selectedRunId),
  })

  function statusLabel(status: ScheduledJobRun['status']) {
    switch (status) {
      case 'queued': return t('scheduledJobs.statusQueued')
      case 'running': return t('scheduledJobs.statusRunning')
      case 'succeeded': return t('scheduledJobs.statusSucceeded')
      case 'failed': return t('scheduledJobs.statusFailed')
      case 'timed_out': return t('scheduledJobs.statusTimedOut')
      case 'skipped': return t('scheduledJobs.statusSkipped')
      default: return status
    }
  }

  return (
    <Sheet
      open={Boolean(job)}
      onOpenChange={(open) => {
        if (!open) {
          setPage(1)
          setSelectedRunId(null)
          onClose()
        }
      }}
    >
      <SheetContent className="flex w-full flex-col gap-4 overflow-y-auto sm:max-w-2xl">
        <SheetHeader>
          <div className="flex items-center justify-between gap-2 pr-8">
            <SheetTitle>{job ? `${job.name} · ${t('scheduledJobs.runs.title')}` : t('scheduledJobs.runs.title')}</SheetTitle>
            <Button
              size="sm"
              type="button"
              variant="outline"
              onClick={() => {
                void runsQuery.refetch()
                if (selectedRunId)
                  void logQuery.refetch()
              }}
            >
              <RefreshCw className={runsQuery.isFetching ? 'animate-spin' : ''} size={14} />
              {t('scheduledJobs.runs.refresh')}
            </Button>
          </div>
          {job && (
            <SheetDescription className="font-mono text-xs">
              {`${job.cronExpr} (${job.timezone})`}
            </SheetDescription>
          )}
        </SheetHeader>

        {runsQuery.isError
          ? (
              <ErrorState
                description={t('scheduledJobs.runs.loadErrorDescription')}
                retrying={runsQuery.isFetching}
                title={t('scheduledJobs.runs.loadErrorTitle')}
                onRetry={() => void runsQuery.refetch()}
              />
            )
          : runsQuery.isPending
            ? (
                <div className="grid gap-2">
                  {Array.from({ length: 4 }, (_, i) => <Skeleton key={i} className="h-14 w-full" />)}
                </div>
              )
            : items.length === 0
              ? (
                  <EmptyState
                    description={t('scheduledJobs.runs.emptyDescription')}
                    title={t('scheduledJobs.runs.emptyTitle')}
                    variant="plain"
                  />
                )
              : (
                  <div className="grid gap-2">
                    {items.map((run) => {
                      const isSelected = selectedRunId === run.id
                      const durationText = run.durationMs >= 1000
                        ? t('scheduledJobs.runs.durationSec', { sec: (run.durationMs / 1000).toFixed(1) })
                        : t('scheduledJobs.runs.durationMs', { ms: run.durationMs })
                      return (
                        <div key={run.id} className="rounded-container border border-border p-3">
                          <div className="flex flex-wrap items-center justify-between gap-2">
                            <div className="flex flex-wrap items-center gap-2">
                              <Badge variant={runStatusVariant(run.status)}>{statusLabel(run.status)}</Badge>
                              <Badge variant="outline">
                                {run.triggerType === 'manual' ? t('scheduledJobs.runs.triggerManual') : t('scheduledJobs.runs.triggerCron')}
                              </Badge>
                              <span className="text-xs text-muted-foreground">{formatSmartDateTime(run.createdAt, t)}</span>
                              {run.durationMs > 0 && <span className="text-xs text-muted-foreground">{durationText}</span>}
                              {(run.status === 'failed' || run.status === 'timed_out') && (
                                <span className="font-mono text-xs text-destructive">
                                  {t('scheduledJobs.runs.exitCode', { code: run.exitCode })}
                                </span>
                              )}
                            </div>
                            <Button
                              size="sm"
                              type="button"
                              variant={isSelected ? 'secondary' : 'ghost'}
                              onClick={() => setSelectedRunId(isSelected ? null : run.id)}
                            >
                              {t('scheduledJobs.runs.viewLog')}
                            </Button>
                          </div>
                          {run.message && (
                            <p className="mt-1.5 text-xs text-muted-foreground">{run.message}</p>
                          )}
                          {isSelected && (
                            <div className="mt-3 rounded-control bg-muted/60 p-3">
                              {logQuery.isError
                                ? (
                                    <div className="flex items-center justify-between gap-2">
                                      <p className="text-xs text-destructive">{t('scheduledJobs.runs.logLoadError')}</p>
                                      <Button size="sm" type="button" variant="outline" onClick={() => void logQuery.refetch()}>
                                        {t('scheduledJobs.runs.refresh')}
                                      </Button>
                                    </div>
                                  )
                                : logQuery.isPending
                                  ? <Skeleton className="h-24 w-full" />
                                  : logQuery.data?.content
                                    ? (
                                        <>
                                          {logQuery.data.truncated && (
                                            <p className="mb-2 text-xs text-amber-600 dark:text-amber-400">
                                              {t('scheduledJobs.runs.logTruncated')}
                                            </p>
                                          )}
                                          <pre className="max-h-72 overflow-auto whitespace-pre-wrap break-all font-mono text-xs">
                                            {logQuery.data.content}
                                          </pre>
                                        </>
                                      )
                                    : <p className="text-xs text-muted-foreground">{t('scheduledJobs.runs.logEmpty')}</p>}
                            </div>
                          )}
                        </div>
                      )
                    })}
                    {total > 0 && (
                      <PaginationController
                        initialPage={page}
                        pageSize={15}
                        total={total}
                        onPageChange={setPage}
                      />
                    )}
                  </div>
                )}
      </SheetContent>
    </Sheet>
  )
}
