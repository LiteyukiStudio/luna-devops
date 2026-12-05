import type { ScheduledJob } from '@/api/domains/scheduled-jobs'
import type { DataListColumn } from '@/components/common/data-list'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Clock, History, Pencil, Play, Plus, Terminal, Trash2 } from 'lucide-react'
import { useImperativeHandle, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { api } from '@/api'
import { DataList } from '@/components/common/data-list'
import { formatSmartDateTime } from '@/components/common/time-format'
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from '@/components/ui/alert-dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { ScheduledJobFormDialog } from './scheduled-job-form-dialog'
import { ScheduledJobRunsSheet } from './scheduled-job-runs-sheet'

export interface ProjectScheduledJobsPageHandle {
  openCreateDialog: () => void
}

function statusBadgeVariant(status: string): 'default' | 'secondary' | 'destructive' | 'outline' {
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

export default function ProjectScheduledJobsPage({
  projectId,
  canWrite,
  canTrigger,
  ref,
}: {
  projectId: string
  canWrite: boolean
  canTrigger: boolean
  ref?: React.Ref<ProjectScheduledJobsPageHandle>
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [search, setSearch] = useState('')
  const [statusFilter, setStatusFilter] = useState<'all' | 'enabled' | 'disabled'>('all')
  const [page, setPage] = useState(1)
  const [formOpen, setFormOpen] = useState(false)
  const [editingJob, setEditingJob] = useState<ScheduledJob | null>(null)
  const [runsJob, setRunsJob] = useState<ScheduledJob | null>(null)
  const [deletingJob, setDeletingJob] = useState<ScheduledJob | null>(null)

  useImperativeHandle(ref, () => ({
    openCreateDialog: () => {
      setEditingJob(null)
      setFormOpen(true)
    },
  }))

  const enabledParam = statusFilter === 'all' ? undefined : statusFilter === 'enabled'

  const jobsQuery = useQuery({
    queryKey: ['project-scheduled-jobs', projectId, search, statusFilter, page],
    queryFn: ({ signal }) => api.listScheduledJobs(projectId, {
      q: search.trim() || undefined,
      enabled: enabledParam,
      page,
      pageSize: 20,
      sortBy: 'createdAt',
      sortOrder: 'desc',
    }, signal),
    enabled: Boolean(projectId),
  })

  const toggleMutation = useMutation({
    mutationFn: ({ jobId, enabled }: { jobId: string, enabled: boolean }) =>
      api.toggleScheduledJobEnabled(projectId, jobId, enabled),
    onSuccess: (updated) => {
      toast.success(t(updated.enabled ? 'scheduledJobs.toggleEnabledSuccess' : 'scheduledJobs.toggleDisabledSuccess'))
      void queryClient.invalidateQueries({ queryKey: ['project-scheduled-jobs', projectId] })
    },
    onError: (err: unknown) => {
      toast.error(err instanceof Error ? err.message : t('scheduledJobs.loadErrorTitle'))
    },
  })

  const triggerMutation = useMutation({
    mutationFn: (jobId: string) => api.triggerScheduledJob(projectId, jobId),
    onSuccess: (_, jobId) => {
      toast.success(t('scheduledJobs.triggerSuccess'))
      void queryClient.invalidateQueries({ queryKey: ['project-scheduled-jobs', projectId] })
      void queryClient.invalidateQueries({ queryKey: ['scheduled-job-runs', projectId, jobId] })
    },
    onError: (err: unknown) => {
      toast.error(err instanceof Error ? err.message : t('scheduledJobs.loadErrorTitle'))
    },
  })

  const deleteMutation = useMutation({
    mutationFn: (jobId: string) => api.deleteScheduledJob(projectId, jobId),
    onSuccess: () => {
      toast.success(t('scheduledJobs.deleteSuccess'))
      setDeletingJob(null)
      void queryClient.invalidateQueries({ queryKey: ['project-scheduled-jobs', projectId] })
    },
    onError: (err: unknown) => {
      toast.error(err instanceof Error ? err.message : t('scheduledJobs.loadErrorTitle'))
    },
  })

  const items = jobsQuery.data?.items ?? []
  const total = jobsQuery.data?.total ?? 0
  const totalPages = jobsQuery.data?.totalPages ?? 0
  const hasFilters = Boolean(search.trim() || statusFilter !== 'all')

  function statusLabel(status: string) {
    switch (status) {
      case 'queued': return t('scheduledJobs.statusQueued')
      case 'running': return t('scheduledJobs.statusRunning')
      case 'succeeded': return t('scheduledJobs.statusSucceeded')
      case 'failed': return t('scheduledJobs.statusFailed')
      case 'timed_out': return t('scheduledJobs.statusTimedOut')
      case 'skipped': return t('scheduledJobs.statusSkipped')
      default: return t('scheduledJobs.statusNeverRun')
    }
  }

  const columns: DataListColumn<ScheduledJob>[] = [
    {
      key: 'name',
      header: t('scheduledJobs.fields.name'),
      width: 'primary',
      render: job => (
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <span className="truncate font-medium text-foreground">{job.name}</span>
            <Badge variant="outline">
              {job.jobType === 'container_exec'
                ? (
                    <span className="inline-flex items-center gap-1">
                      <Terminal size={12} />
                      {t('scheduledJobs.typeContainerExec')}
                    </span>
                  )
                : t('scheduledJobs.typeScriptJob')}
            </Badge>
          </div>
          {job.description && (
            <p className="mt-0.5 truncate text-xs text-muted-foreground">{job.description}</p>
          )}
        </div>
      ),
    },
    {
      key: 'schedule',
      header: t('scheduledJobs.fields.cronExpr'),
      width: 'secondary',
      render: job => (
        <div className="text-xs">
          <div className="font-mono text-foreground">{job.cronExpr}</div>
          <div className="text-muted-foreground">{job.timezone}</div>
        </div>
      ),
    },
    {
      key: 'status',
      header: t('scheduledJobs.lastRunLabel'),
      width: 'status',
      render: job => (
        <div className="grid gap-1">
          <div>
            <Badge variant={statusBadgeVariant(job.lastStatus)}>{statusLabel(job.lastStatus)}</Badge>
          </div>
          {job.lastRunAt && (
            <span className="text-xs text-muted-foreground">{formatSmartDateTime(job.lastRunAt, t)}</span>
          )}
        </div>
      ),
    },
    {
      key: 'nextRun',
      header: t('scheduledJobs.nextRunLabel'),
      width: 'secondary',
      render: job => (
        <span className="text-xs text-muted-foreground">
          {job.enabled && job.nextRunAt ? formatSmartDateTime(job.nextRunAt, t) : '-'}
        </span>
      ),
    },
    {
      key: 'actions',
      header: '',
      width: 'actions',
      render: job => (
        <div className="flex items-center justify-end gap-1.5">
          {canWrite && (
            <Switch
              aria-label={job.enabled ? t('scheduledJobs.enabledLabel') : t('scheduledJobs.disabledLabel')}
              checked={job.enabled}
              disabled={toggleMutation.isPending && toggleMutation.variables?.jobId === job.id}
              onCheckedChange={checked => toggleMutation.mutate({ jobId: job.id, enabled: checked })}
            />
          )}
          {canTrigger && (
            <Button
              disabled={triggerMutation.isPending && triggerMutation.variables === job.id}
              size="sm"
              type="button"
              variant="outline"
              onClick={() => triggerMutation.mutate(job.id)}
            >
              <Play size={14} />
              {t('scheduledJobs.triggerNow')}
            </Button>
          )}
          <Button
            size="sm"
            type="button"
            variant="ghost"
            onClick={() => setRunsJob(job)}
          >
            <History size={14} />
            {t('scheduledJobs.viewRuns')}
          </Button>
          {canWrite && (
            <>
              <Button
                aria-label={t('scheduledJobs.editAction')}
                size="icon"
                type="button"
                variant="ghost"
                onClick={() => {
                  setEditingJob(job)
                  setFormOpen(true)
                }}
              >
                <Pencil size={15} />
              </Button>
              <Button
                aria-label={t('scheduledJobs.deleteAction')}
                size="icon"
                type="button"
                variant="ghost"
                onClick={() => setDeletingJob(job)}
              >
                <Trash2 size={15} />
              </Button>
            </>
          )}
        </div>
      ),
    },
  ]

  return (
    <>
      <DataList
        columns={columns}
        title={t('scheduledJobs.title')}
        emptyActions={hasFilters
          ? (
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  setSearch('')
                  setStatusFilter('all')
                  setPage(1)
                }}
              >
                {t('scheduledJobs.clearFilters')}
              </Button>
            )
          : canWrite
            ? (
                <Button
                  type="button"
                  onClick={() => {
                    setEditingJob(null)
                    setFormOpen(true)
                  }}
                >
                  <Plus size={16} />
                  {t('scheduledJobs.createAction')}
                </Button>
              )
            : undefined}
        emptyDescription={t(hasFilters ? 'scheduledJobs.emptyFilteredDescription' : 'scheduledJobs.emptyDescription')}
        emptyIcon={<Clock size={20} />}
        emptyMode={hasFilters ? 'filtered' : 'actionable'}
        emptyTitle={t(hasFilters ? 'scheduledJobs.emptyFilteredTitle' : 'scheduledJobs.emptyTitle')}
        error={jobsQuery.isError
          ? {
              title: t('scheduledJobs.loadErrorTitle'),
              description: t('scheduledJobs.loadErrorDescription'),
              retrying: jobsQuery.isFetching,
              onRetry: () => void jobsQuery.refetch(),
            }
          : undefined}
        items={items}
        loading={jobsQuery.isPending}
        pagination={total > 0
          ? {
              page,
              pageSize: 20,
              total,
              totalPages,
              pageInfoLabel: t('pagination.pageInfo', { page, totalPages, total }),
              onPageChange: setPage,
            }
          : undefined}
        rowKey={job => job.id}
        search={{
          value: search,
          placeholder: t('scheduledJobs.searchPlaceholder'),
          onChange: (value) => {
            setSearch(value)
            setPage(1)
          },
        }}
        toolbar={(
          <Select
            value={statusFilter}
            onValueChange={(v) => {
              setStatusFilter(v as 'all' | 'enabled' | 'disabled')
              setPage(1)
            }}
          >
            <SelectTrigger className="w-36">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t('scheduledJobs.filterAll')}</SelectItem>
              <SelectItem value="enabled">{t('scheduledJobs.filterEnabled')}</SelectItem>
              <SelectItem value="disabled">{t('scheduledJobs.filterDisabled')}</SelectItem>
            </SelectContent>
          </Select>
        )}
      />

      <ScheduledJobFormDialog
        editingJob={editingJob}
        open={formOpen}
        projectId={projectId}
        onOpenChange={setFormOpen}
      />

      <ScheduledJobRunsSheet
        key={runsJob?.id ?? 'closed'}
        job={runsJob}
        projectId={projectId}
        onClose={() => setRunsJob(null)}
      />

      <AlertDialog
        open={Boolean(deletingJob)}
        onOpenChange={(open) => {
          if (!open)
            setDeletingJob(null)
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('scheduledJobs.deleteConfirmTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('scheduledJobs.deleteConfirmDescription', { name: deletingJob?.name ?? '' })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              disabled={deleteMutation.isPending}
              onClick={() => {
                if (deletingJob)
                  deleteMutation.mutate(deletingJob.id)
              }}
            >
              {t('scheduledJobs.deleteAction')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}
