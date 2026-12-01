import type { Ref } from 'react'
import type { ArtifactRegistry, BuildJob, BuildRun, DeploymentTarget, RepositoryBinding } from '@/api'
import type { KeyValueRow } from '@/components/common/key-value-rows-editor'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Settings2 } from 'lucide-react'
import { useEffect, useImperativeHandle, useMemo, useState } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { useLocation } from 'react-router-dom'
import { toast } from 'sonner'
import { api, buildJobLogsStreamUrl } from '@/api'
import { BuildEnvironmentEditorDialog } from '@/components/common/build-environment-editor-dialog'
import { DataList } from '@/components/common/data-list'
import { FormField as Field } from '@/components/common/form-field'
import { ProgressiveSection } from '@/components/common/progressive-section'
import { SearchSelect } from '@/components/common/search-select'
import { TargetImageRefInput } from '@/components/common/target-image-ref-input'
import { CpuQuotaInput, MemoryQuotaInput } from '@/components/common/unit-input'
import { Button } from '@/components/ui/button'
import { Dialog, DialogBody, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { useBillingDisplay } from '@/lib/billing-display'
import { buildVariableRecordToRows, buildVariableRowsToRecord, secretStateToRows } from '@/lib/build-variables'
import { liveObservationQueryPolicy } from '@/lib/live-observation-query'
import { WORKFLOW_STATUS_REFETCH_INTERVAL_MS } from '@/lib/polling'
import { createTracedEventSource } from '@/lib/telemetry'
import { usePaginationSearchParams } from '@/lib/use-pagination-search-params'
import { defaultBuildCpuRequest, defaultBuildMemoryRequest, defaultBuildTimeoutSeconds } from '@/pages/applications/application-build-defaults'
import { branchOptions, defaultTargetImageRef, deploymentTargetImageRef, firstSelectableDeploymentTarget, registryInputPrefix, registryOptionLabel } from '@/pages/applications/application-config-utils'
import { ApplicationBuildLogPanel } from './application-build-log-panel'
import { buildRunIdFromHash } from './application-build-navigation'
import { ApplicationBuildRunFilterBar } from './application-build-run-filter-bar'
import { BuildRunActions, BuildRunImageCell, BuildRunSourceCell, BuildRunStatusCell, BuildRunTimeCell } from './application-build-run-row'

export interface BuildsPanelHandle {
  openTriggerDrawer: () => void
}

type TriggerForm = Partial<BuildRun>
interface BuildLogStreamState { attempt: number, content: string, error: boolean, jobId: string, streaming: boolean }

const triggerDefaults: TriggerForm = { applicationId: '', buildEnvironmentId: '', buildCpuRequest: defaultBuildCpuRequest, buildMemoryRequest: defaultBuildMemoryRequest, buildTimeoutSeconds: defaultBuildTimeoutSeconds, deploymentTargetId: '', sourceBranch: '', targetImageRef: '', targetRegistryId: '', triggerType: 'manual' }

function uniqueBuildFilterValues(values: Array<string | undefined>) {
  return [...new Set(values.map(value => value?.trim()).filter((value): value is string => Boolean(value)))]
    .sort((left, right) => left.localeCompare(right))
}

export function ApplicationBuildsPanel({
  applicationId,
  applicationIdentifier,
  binding,
  buildJobs,
  buildJobsError = false,
  buildJobsLoading = false,
  buildJobsRetrying = false,
  buildRuns,
  deploymentTargets,
  deploymentTargetsError = false,
  deploymentTargetsLoading = false,
  deploymentTargetsRetrying = false,
  listState,
  onRetryBuildJobs,
  onRetryDeploymentTargets,
  onRetryRegistries,
  onRetryRepositoryBindings,
  projectId,
  projectIdentifier,
  ref,
  registries,
  registriesError = false,
  registriesLoading = false,
  registriesRetrying = false,
  repositoryBindings,
  repositoryBindingsError = false,
  repositoryBindingsLoading = false,
  repositoryBindingsRetrying = false,
}: {
  applicationId: string
  applicationIdentifier: string
  binding?: { defaultBranch: string, gitAccountId: string, owner: string, repo: string }
  repositoryBindings: RepositoryBinding[]
  repositoryBindingsError?: boolean
  repositoryBindingsLoading?: boolean
  repositoryBindingsRetrying?: boolean
  deploymentTargets: DeploymentTarget[]
  deploymentTargetsError?: boolean
  deploymentTargetsLoading?: boolean
  deploymentTargetsRetrying?: boolean
  buildJobs: BuildJob[]
  buildJobsError?: boolean
  buildJobsLoading?: boolean
  buildJobsRetrying?: boolean
  buildRuns: BuildRun[]
  listState?: {
    loading: boolean
    error?: { onRetry: () => void, retrying: boolean }
  }
  onRetryBuildJobs?: () => void
  onRetryDeploymentTargets?: () => void
  onRetryRegistries?: () => void
  onRetryRepositoryBindings?: () => void
  projectId: string
  projectIdentifier: string
  ref?: Ref<BuildsPanelHandle>
  registries: ArtifactRegistry[]
  registriesError?: boolean
  registriesLoading?: boolean
  registriesRetrying?: boolean
}) {
  const { i18n, t } = useTranslation()
  const location = useLocation()
  const queryClient = useQueryClient()
  const billingDisplay = useBillingDisplay(i18n.language)
  const hashBuildRunId = buildRunIdFromHash(location.hash)
  const currentHashToken = hashBuildRunId ? `${location.key}:${hashBuildRunId}` : ''
  const [dialogOpen, setDialogOpen] = useState(false)
  const [branchSearch, setBranchSearch] = useState('')
  const [runSearch, setRunSearch] = useState('')
  const {
    page: runsPage,
    pageSize: runsPageSize,
    setPage: setRunsPage,
    setPageSize: setRunsPageSize,
  } = usePaginationSearchParams({
    clearHashOnChange: Boolean(hashBuildRunId),
    defaultPageSize: 10,
    pageSizeOptions: [10, 20, 50],
  })
  const [eventFilter, setEventFilter] = useState('')
  const [statusFilter, setStatusFilter] = useState('')
  const [branchFilter, setBranchFilter] = useState('')
  const [actorFilter, setActorFilter] = useState('')
  const [manualLogTarget, setManualLogTarget] = useState<{ job: BuildJob | null, runId: string } | null>(null)
  const [dismissedHashToken, setDismissedHashToken] = useState('')
  const [environmentDialogOpen, setEnvironmentDialogOpen] = useState(false)
  const [environmentVariableRows, setEnvironmentVariableRows] = useState<KeyValueRow[]>([])
  const [environmentSecretRows, setEnvironmentSecretRows] = useState<KeyValueRow[]>([])
  const [logRetryAttempt, setLogRetryAttempt] = useState(0)
  const [logStreamState, setLogStreamState] = useState<BuildLogStreamState>({ attempt: 0, content: '', error: false, jobId: '', streaming: false })
  const form = useForm<TriggerForm>({ defaultValues: triggerDefaults, mode: 'onChange' })
  const selectedDeploymentTarget = deploymentTargets.find(config => config.id === form.watch('deploymentTargetId')) ?? firstSelectableDeploymentTarget(deploymentTargets)
  const selectedBinding = repositoryBindings.find(item => item.id === selectedDeploymentTarget?.repositoryBindingId) ?? binding
  const selectedRegistry = registries.find(registry => registry.id === form.watch('targetRegistryId'))
  const targetImagePrefix = selectedRegistry ? registryInputPrefix(selectedRegistry) : ''
  const buildMinuteCost = billingDisplay.buildMinuteCost(form.watch('buildCpuRequest'), form.watch('buildMemoryRequest'))
  const buildTimeoutMinutes = Math.max(1, Math.round((Number(form.watch('buildTimeoutSeconds')) || defaultBuildTimeoutSeconds) / 60))
  const buildJobMap = useMemo(() => {
    const grouped = new Map<string, BuildJob[]>()
    for (const job of buildJobs) {
      const jobs = grouped.get(job.buildRunId) ?? []
      jobs.push(job)
      grouped.set(job.buildRunId, jobs)
    }
    for (const jobs of grouped.values()) {
      jobs.sort((left, right) => new Date(right.createdAt ?? '').getTime() - new Date(left.createdAt ?? '').getTime())
    }
    return grouped
  }, [buildJobs])
  const activeHashRunId = !manualLogTarget && currentHashToken && dismissedHashToken !== currentHashToken ? hashBuildRunId : ''
  const effectiveSearch = activeHashRunId || runSearch.trim()
  const effectivePage = activeHashRunId ? 1 : runsPage
  const effectiveActor = activeHashRunId ? undefined : (actorFilter || undefined)
  const effectiveBranch = activeHashRunId ? undefined : (branchFilter || undefined)
  const effectiveStatus = activeHashRunId ? undefined : (statusFilter ? statusFilter as BuildRun['status'] : undefined)
  const effectiveTrigger = activeHashRunId ? undefined : (eventFilter ? eventFilter as BuildRun['triggerType'] : undefined)
  const buildRunsPage = useQuery({
    queryKey: ['build-runs-page', projectId, applicationId, effectivePage, runsPageSize, effectiveSearch, effectiveTrigger ?? '', effectiveStatus ?? '', effectiveBranch ?? '', effectiveActor ?? ''],
    queryFn: () => api.listBuildRunsPage(projectId, {
      applicationId,
      createdBy: effectiveActor,
      page: effectivePage,
      pageSize: runsPageSize,
      search: effectiveSearch || undefined,
      sortBy: 'createdAt',
      sortOrder: 'desc',
      sourceBranch: effectiveBranch,
      status: effectiveStatus,
      triggerType: effectiveTrigger,
    }),
    enabled: Boolean(projectId && applicationId),
    refetchInterval: projectId && applicationId ? WORKFLOW_STATUS_REFETCH_INTERVAL_MS : false,
  })
  const saveApplicationEnvironment = useMutation({
    mutationFn: () => api.updateBuildEnvironmentConfig(
      { scope: 'application', projectId, applicationId },
      {
        variables: buildVariableRowsToRecord(environmentVariableRows),
        secrets: buildVariableRowsToRecord(environmentSecretRows),
      },
    ),
    onSuccess: (config) => {
      queryClient.setQueryData(['build-environment-config', 'application', projectId, applicationId], config)
      setEnvironmentDialogOpen(false)
      toast.success(t('buildsPage.buildEnvironmentSaved'))
    },
    onError: error => toast.error(error.message),
  })
  const openApplicationEnvironment = async () => {
    try {
      const config = await queryClient.fetchQuery({
        queryKey: ['build-environment-config', 'application', projectId, applicationId],
        queryFn: () => api.getBuildEnvironmentConfig({ scope: 'application', projectId, applicationId }),
      })
      setEnvironmentVariableRows(buildVariableRecordToRows(config.variables))
      setEnvironmentSecretRows(secretStateToRows(config.secrets))
      setEnvironmentDialogOpen(true)
    }
    catch (error) {
      toast.error(error instanceof Error ? error.message : t('buildsPage.buildEnvironmentLoadFailed'))
    }
  }
  const pagedRuns = useMemo(() => buildRunsPage.data?.items ?? [], [buildRunsPage.data?.items])
  const activeRunId = manualLogTarget?.runId ?? activeHashRunId
  const activeLogRun = useMemo(() => {
    if (!activeRunId)
      return undefined
    return pagedRuns.find(run => run.id === activeRunId) ?? buildRuns.find(run => run.id === activeRunId)
  }, [activeRunId, buildRuns, pagedRuns])
  const effectiveLogJob = useMemo(() => {
    if (manualLogTarget)
      return manualLogTarget.job ?? buildJobMap.get(manualLogTarget.runId)?.[0] ?? null
    if (activeHashRunId)
      return buildJobMap.get(activeHashRunId)?.[0] ?? null
    return null
  }, [activeHashRunId, buildJobMap, manualLogTarget])
  const logJobId = effectiveLogJob?.id ?? ''
  const logStreamMatches = logStreamState.jobId === logJobId && logStreamState.attempt === logRetryAttempt
  const logContent = logStreamMatches ? logStreamState.content : ''
  const logStreamError = Boolean(logJobId) && logStreamMatches && logStreamState.error
  const logStreaming = Boolean(logJobId) && (!logStreamMatches || logStreamState.streaming)
  const runsTotal = buildRunsPage.data?.total ?? 0
  const branchFilterOptions = useMemo(() => uniqueBuildFilterValues([
    selectedBinding?.defaultBranch,
    ...buildRuns.map(run => run.sourceBranch),
    branchFilter,
  ]), [selectedBinding?.defaultBranch, branchFilter, buildRuns])
  const actorFilterOptions = useMemo(() => uniqueBuildFilterValues([
    ...buildRuns.map(run => run.createdBy),
    actorFilter,
  ]), [actorFilter, buildRuns])
  const hasRunFilters = Boolean(effectiveSearch || eventFilter || statusFilter || branchFilter || actorFilter)
  // 构建记录只归属到它当时的部署配置所绑定的仓库，避免把旧构建算到替换后的仓库上。
  const runContext = (run: BuildRun) => {
    const config = deploymentTargets.find(item => item.id === run.deploymentTargetId)
    const rowBinding = config?.repositoryBindingId
      ? repositoryBindings.find(item => item.id === config.repositoryBindingId)
      : config ? binding : undefined
    return { binding: rowBinding, config }
  }
  const dismissHashFocus = () => {
    if (currentHashToken)
      setDismissedHashToken(currentHashToken)
  }
  const updateRunSearch = (value: string) => {
    setRunSearch(value)
    setRunsPage(1)
    dismissHashFocus()
  }
  const updateEventFilter = (value: string) => {
    setEventFilter(value)
    setRunsPage(1)
    dismissHashFocus()
  }
  const updateStatusFilter = (value: string) => {
    setStatusFilter(value)
    setRunsPage(1)
    dismissHashFocus()
  }
  const updateBranchFilter = (value: string) => {
    setBranchFilter(value)
    setRunsPage(1)
    dismissHashFocus()
  }
  const updateActorFilter = (value: string) => {
    setActorFilter(value)
    setRunsPage(1)
    dismissHashFocus()
  }
  const branches = useQuery({
    queryKey: ['git-branches', selectedBinding?.gitAccountId, selectedBinding?.owner, selectedBinding?.repo, branchSearch],
    queryFn: () => api.listGitBranches(selectedBinding?.gitAccountId ?? '', selectedBinding?.owner ?? '', selectedBinding?.repo ?? '', { search: branchSearch, limit: 50 }),
    enabled: Boolean(selectedBinding),
    ...liveObservationQueryPolicy,
  })
  const triggerBuild = useMutation({
    mutationFn: (values: TriggerForm) => api.triggerBuildRun(projectId, { ...values, applicationId }),
    onSuccess: () => {
      toast.success(t('buildsPage.buildQueued'))
      setDialogOpen(false)
      form.reset(triggerDefaults)
      queryClient.invalidateQueries({ queryKey: ['build-runs', projectId] })
      queryClient.invalidateQueries({ queryKey: ['build-runs-page', projectId] })
      queryClient.invalidateQueries({ queryKey: ['build-jobs', projectId] })
      queryClient.invalidateQueries({ queryKey: ['application', projectId, applicationId] })
      queryClient.invalidateQueries({ queryKey: ['applications', projectId] })
    },
    onError: error => toast.error(error.message),
  })
  const retryBuild = useMutation({
    mutationFn: (runId: string) => api.retryBuildRun(projectId, runId),
    onSuccess: () => {
      toast.success(t('buildsPage.retryQueued'))
      queryClient.invalidateQueries({ queryKey: ['build-runs', projectId] })
      queryClient.invalidateQueries({ queryKey: ['build-runs-page', projectId] })
      queryClient.invalidateQueries({ queryKey: ['build-jobs', projectId] })
    },
    onError: error => toast.error(error.message),
  })
  const cancelBuild = useMutation({
    mutationFn: (runId: string) => api.cancelBuildRun(projectId, runId),
    onSuccess: () => {
      toast.success(t('buildsPage.cancelled'))
      queryClient.invalidateQueries({ queryKey: ['build-runs', projectId] })
      queryClient.invalidateQueries({ queryKey: ['build-runs-page', projectId] })
      queryClient.invalidateQueries({ queryKey: ['build-jobs', projectId] })
    },
    onError: error => toast.error(error.message),
  })
  const deleteBuild = useMutation({
    mutationFn: (runId: string) => api.deleteBuildRun(projectId, runId),
    onSuccess: () => {
      toast.success(t('buildsPage.deleted'))
      queryClient.invalidateQueries({ queryKey: ['build-runs', projectId] })
      queryClient.invalidateQueries({ queryKey: ['build-runs-page', projectId] })
      queryClient.invalidateQueries({ queryKey: ['build-jobs', projectId] })
    },
    onError: error => toast.error(error.message),
  })
  const resolveDefaultRegistry = (items: ArtifactRegistry[]) =>
    items.find(registry => registry.credentialSet && registry.isDefault)
    ?? items.find(registry => registry.credentialSet)
    ?? items.find(registry => registry.isDefault)
    ?? items[0]

  const applyDeploymentTargetDefaults = (targetId: string) => {
    const targetConfig = deploymentTargets.find(config => config.id === targetId)
    if (!targetConfig)
      return
    const nextBinding = repositoryBindings.find(item => item.id === targetConfig.repositoryBindingId) ?? binding
    if (nextBinding)
      form.setValue('sourceBranch', nextBinding.defaultBranch || 'main', { shouldDirty: true, shouldValidate: true })
    if (targetConfig.targetRegistryId)
      form.setValue('targetRegistryId', targetConfig.targetRegistryId, { shouldDirty: true, shouldValidate: true })
    const configTargetImageRef = deploymentTargetImageRef(targetConfig)
    if (configTargetImageRef)
      form.setValue('targetImageRef', configTargetImageRef, { shouldDirty: true, shouldValidate: true })
    form.setValue('buildEnvironmentId', targetConfig.buildEnvironmentId || '', { shouldDirty: true, shouldValidate: true })
    form.setValue('buildCpuRequest', targetConfig.buildCpuRequest || defaultBuildCpuRequest, { shouldDirty: true, shouldValidate: true })
    form.setValue('buildMemoryRequest', targetConfig.buildMemoryRequest || defaultBuildMemoryRequest, { shouldDirty: true, shouldValidate: true })
    form.setValue('buildTimeoutSeconds', targetConfig.buildTimeoutSeconds || defaultBuildTimeoutSeconds, { shouldDirty: true, shouldValidate: true })
  }

  const openTriggerDialog = () => {
    const defaultConfig = firstSelectableDeploymentTarget(deploymentTargets)
    const defaultBinding = repositoryBindings.find(item => item.id === defaultConfig?.repositoryBindingId) ?? binding
    const fallbackRegistry = defaultConfig?.targetRegistryId
      ? registries.find(registry => registry.id === defaultConfig.targetRegistryId)
      : resolveDefaultRegistry(registries)
    const targetRegistryId = defaultConfig?.targetRegistryId || fallbackRegistry?.id || ''
    form.reset({
      ...triggerDefaults,
      applicationId,
      deploymentTargetId: defaultConfig?.id ?? '',
      buildEnvironmentId: defaultConfig?.buildEnvironmentId || '',
      buildCpuRequest: defaultConfig?.buildCpuRequest || defaultBuildCpuRequest,
      buildMemoryRequest: defaultConfig?.buildMemoryRequest || defaultBuildMemoryRequest,
      buildTimeoutSeconds: defaultConfig?.buildTimeoutSeconds || defaultBuildTimeoutSeconds,
      sourceBranch: defaultBinding ? (defaultBinding.defaultBranch || 'main') : '',
      targetImageRef: deploymentTargetImageRef(defaultConfig) || defaultTargetImageRef(fallbackRegistry, projectIdentifier, applicationIdentifier),
      targetRegistryId,
    })
    setDialogOpen(true)
  }

  useImperativeHandle(ref, () => ({
    openTriggerDrawer: openTriggerDialog,
  }))

  useEffect(() => {
    if (!logJobId)
      return
    let active = true
    const stream = createTracedEventSource(buildJobLogsStreamUrl(projectId, logJobId, 0), { withCredentials: true }, 'build.logs.stream')
    const handleChunk = (event: Event) => {
      try {
        const payload = JSON.parse((event as MessageEvent).data) as { content?: string }
        if (active && payload.content) {
          setLogStreamState(current => ({
            attempt: logRetryAttempt,
            content: (current.jobId === logJobId && current.attempt === logRetryAttempt ? current.content : '') + payload.content,
            error: false,
            jobId: logJobId,
            streaming: true,
          }))
        }
      }
      catch {
      }
    }
    const handleDone = () => {
      if (!active)
        return
      setLogStreamState(current => ({
        attempt: logRetryAttempt,
        content: current.jobId === logJobId && current.attempt === logRetryAttempt ? current.content : '',
        error: false,
        jobId: logJobId,
        streaming: false,
      }))
      stream.close()
      queryClient.invalidateQueries({ queryKey: ['build-runs-page', projectId] })
      queryClient.invalidateQueries({ queryKey: ['build-jobs', projectId] })
    }
    stream.addEventListener('chunk', handleChunk)
    stream.addEventListener('done', handleDone)
    stream.onerror = () => {
      if (!active)
        return
      setLogStreamState(current => ({
        attempt: logRetryAttempt,
        content: current.jobId === logJobId && current.attempt === logRetryAttempt ? current.content : '',
        error: true,
        jobId: logJobId,
        streaming: false,
      }))
      stream.close()
    }
    return () => {
      active = false
      stream.removeEventListener('chunk', handleChunk)
      stream.removeEventListener('done', handleDone)
      stream.close()
    }
  }, [logJobId, logRetryAttempt, projectId, queryClient])

  // 仅当打开弹窗时前置元数据尚未加载完成且用户未改动对应字段时，补齐初始默认值，不覆盖用户草稿。
  useEffect(() => {
    if (!dialogOpen)
      return
    if (selectedBinding && !form.getValues('sourceBranch') && !form.formState.dirtyFields.sourceBranch)
      form.setValue('sourceBranch', selectedBinding.defaultBranch || 'main', { shouldValidate: true })
    if (!registries.length || form.getValues('targetRegistryId') || form.formState.dirtyFields.targetRegistryId)
      return
    const defaultRegistry = resolveDefaultRegistry(registries)
    if (!defaultRegistry)
      return
    form.setValue('targetRegistryId', defaultRegistry.id, { shouldValidate: true })
    if (!form.getValues('targetImageRef') && !form.formState.dirtyFields.targetImageRef)
      form.setValue('targetImageRef', defaultTargetImageRef(defaultRegistry, projectIdentifier, applicationIdentifier), { shouldValidate: true })
  }, [applicationIdentifier, dialogOpen, form, projectIdentifier, registries, selectedBinding])

  return (
    <div className="grid gap-4">
      <DataList
        columns={[
          // 列宽上限按 1440 宽视口的正文宽度预算，长文本省略并悬停查看，宽屏不出现横向滚动。
          {
            key: 'status',
            header: t('common.status'),
            width: 'status',
            maxWidth: 160,
            render: run => (
              <BuildRunStatusCell
                latestJob={buildJobMap.get(run.id)?.[0]}
                run={run}
                onOpenDiagnosis={() => setManualLogTarget({ job: buildJobMap.get(run.id)?.[0] ?? null, runId: run.id })}
              />
            ),
          },
          { key: 'source', header: t('buildsPage.sourceColumn'), width: 'primary', maxWidth: 320, render: (run) => {
            const { binding: rowBinding, config } = runContext(run)
            return <BuildRunSourceCell binding={rowBinding} deploymentTargetName={config?.name} run={run} />
          } },
          { key: 'image', header: t('buildsPage.imageColumn'), width: 'normal', maxWidth: 224, mobile: 'hidden', render: run => <BuildRunImageCell run={run} /> },
          { key: 'time', header: t('buildsPage.timeColumn'), width: 'compact', render: run => <BuildRunTimeCell jobs={buildJobMap.get(run.id) ?? []} run={run} /> },
          { key: 'actions', header: t('common.actions'), mobileActions: 'inline', sticky: 'right', width: 'actions', render: (run) => {
            const { binding: rowBinding, config } = runContext(run)
            return (
              <BuildRunActions
                canRetry={Boolean(config && rowBinding)}
                canceling={cancelBuild.isPending}
                deleting={deleteBuild.isPending}
                latestJob={buildJobMap.get(run.id)?.[0]}
                retrying={retryBuild.isPending}
                run={run}
                onCancel={() => cancelBuild.mutate(run.id)}
                onDelete={() => deleteBuild.mutate(run.id)}
                onOpenLogs={job => setManualLogTarget({ job, runId: job.buildRunId })}
                onRetry={() => retryBuild.mutate(run.id)}
              />
            )
          } },
        ]}
        emptyMode={hasRunFilters ? 'filtered' : 'actionable'}
        emptyTitle={repositoryBindings.length || binding ? t('buildsPage.emptyRuns') : t('buildsPage.repositoryBindingRequired')}
        error={(listState?.error || buildRunsPage.isError)
          ? {
              description: t('buildsPage.runsLoadFailedDescription'),
              onRetry: () => {
                listState?.error?.onRetry()
                if (buildRunsPage.isError)
                  void buildRunsPage.refetch()
              },
              retrying: Boolean(listState?.error?.retrying || buildRunsPage.isFetching),
              title: t('buildsPage.runsLoadFailedTitle'),
            }
          : undefined}
        items={pagedRuns}
        loading={Boolean(listState?.loading || buildRunsPage.isPending || repositoryBindingsLoading)}
        pagination={{
          defaultPageSize: 10,
          page: buildRunsPage.data?.page ?? effectivePage,
          pageSize: buildRunsPage.data?.pageSize ?? runsPageSize,
          pageSizeOptions: [10, 20, 50],
          syncSearchParams: true,
          total: runsTotal,
          totalPages: buildRunsPage.data?.totalPages ?? 0,
          pageInfoLabel: t('buildsPage.workflowRunCount', { count: runsTotal }),
          onPageChange: (nextPage) => {
            dismissHashFocus()
            setRunsPage(nextPage)
          },
          onPageSizeChange: (pageSize) => {
            dismissHashFocus()
            setRunsPageSize(pageSize)
          },
        }}
        rowKey={run => run.id}
        search={{ value: effectiveSearch, placeholder: t('buildsPage.filterRuns'), onChange: updateRunSearch }}
        toolbar={(
          <ApplicationBuildRunFilterBar
            actor={actorFilter}
            actorOptions={actorFilterOptions}
            branch={branchFilter}
            branchOptions={branchFilterOptions}
            event={eventFilter}
            status={statusFilter}
            onActorChange={updateActorFilter}
            onBranchChange={updateBranchFilter}
            onEventChange={updateEventFilter}
            onStatusChange={updateStatusFilter}
          />
        )}
        toolbarActions={(
          <Button type="button" variant="outline" onClick={() => void openApplicationEnvironment()}>
            <Settings2 className="size-4" />
            {t('buildsPage.applicationBuildEnvironment')}
          </Button>
        )}
      />
      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent className="sm:max-w-2xl" scrollable>
          <DialogHeader>
            <DialogTitle>{t('buildsPage.triggerBuild')}</DialogTitle>
            <DialogDescription>{t('buildsPage.triggerDialogDescription')}</DialogDescription>
          </DialogHeader>
          <form className="flex min-h-0 flex-1 flex-col overflow-hidden" onSubmit={form.handleSubmit(values => triggerBuild.mutate(values))}>
            <input type="hidden" {...form.register('sourceBranch', { required: t('common.required') })} />
            <DialogBody className="grid gap-3">
              <Field error={form.formState.errors.deploymentTargetId?.message} hint={t('buildsPage.buildConfigHint')} label={t('buildsPage.buildConfig')} required>
                {fieldControl => (
                  <div className="grid gap-1.5">
                    <Controller
                      control={form.control}
                      name="deploymentTargetId"
                      rules={{ required: t('common.required') }}
                      render={({ field }) => (
                        <Select
                          disabled={deploymentTargetsLoading || deploymentTargetsError}
                          value={!deploymentTargetsLoading && !deploymentTargetsError && deploymentTargets.some(config => config.id === field.value) ? field.value : ''}
                          onValueChange={(next) => {
                            if (!next)
                              return
                            field.onChange(next)
                            applyDeploymentTargetDefaults(next)
                          }}
                        >
                          <SelectTrigger {...fieldControl} className="w-full">
                            <SelectValue
                              placeholder={
                                deploymentTargetsLoading
                                  ? t('common.loading')
                                  : deploymentTargetsError
                                    ? t('common.unavailable')
                                    : deploymentTargets.length === 0
                                      ? t('common.noOptions')
                                      : t('common.select')
                              }
                            />
                          </SelectTrigger>
                          <SelectContent>
                            {deploymentTargets.length === 0
                              ? <SelectItem disabled value="__empty__">{t('common.noOptions')}</SelectItem>
                              : deploymentTargets.map(config => (
                                  <SelectItem key={config.id} value={config.id}>{config.name}</SelectItem>
                                ))}
                          </SelectContent>
                        </Select>
                      )}
                    />
                    {deploymentTargetsError && onRetryDeploymentTargets && (
                      <div className="flex items-center justify-between gap-2 text-xs text-danger" role="alert">
                        <span>{t('common.unavailable')}</span>
                        <Button disabled={deploymentTargetsRetrying} size="sm" type="button" variant="outline" onClick={onRetryDeploymentTargets}>
                          {t('common.retry')}
                        </Button>
                      </div>
                    )}
                  </div>
                )}
              </Field>
              <Field error={form.formState.errors.sourceBranch?.message} label={t('repositories.defaultBranch')} required>
                {fieldControl => (
                  <div className="grid gap-1.5">
                    <SearchSelect
                      {...fieldControl}
                      disabled={repositoryBindingsLoading || repositoryBindingsError || !selectedBinding}
                      emptyLabel={
                        repositoryBindingsLoading
                          ? t('common.loading')
                          : repositoryBindingsError || branches.isError
                            ? t('common.unavailable')
                            : selectedBinding
                              ? t('common.noOptions')
                              : t('buildsPage.repositoryBindingRequired')
                      }
                      error={repositoryBindingsError || (Boolean(selectedBinding) && branches.isError)}
                      limited={branches.data?.limited}
                      loading={repositoryBindingsLoading || (!repositoryBindingsError && Boolean(selectedBinding) && (branches.isPending || branches.isFetching))}
                      options={repositoryBindingsLoading || repositoryBindingsError ? [] : branchOptions(branches.data?.items ?? [], form.watch('sourceBranch'))}
                      placeholder={
                        repositoryBindingsLoading
                          ? t('common.loading')
                          : repositoryBindingsError
                            ? t('common.unavailable')
                            : t('repositories.defaultBranchPlaceholder')
                      }
                      search={branchSearch}
                      value={repositoryBindingsLoading || repositoryBindingsError ? '' : (form.watch('sourceBranch') || '')}
                      onSearchChange={setBranchSearch}
                      onValueChange={value => form.setValue('sourceBranch', value, { shouldDirty: true, shouldValidate: true })}
                    />
                    {repositoryBindingsError
                      ? (
                          <div className="flex items-center justify-between gap-2 text-xs text-danger" role="alert">
                            <span>{t('common.unavailable')}</span>
                            {onRetryRepositoryBindings && (
                              <Button disabled={repositoryBindingsRetrying} size="sm" type="button" variant="outline" onClick={onRetryRepositoryBindings}>
                                {t('common.retry')}
                              </Button>
                            )}
                          </div>
                        )
                      : Boolean(selectedBinding) && branches.isError && (
                        <div className="flex items-center justify-between gap-2 text-xs text-danger" role="alert">
                          <span>{t('common.unavailable')}</span>
                          <Button disabled={branches.isFetching} size="sm" type="button" variant="outline" onClick={() => void branches.refetch()}>
                            {t('common.retry')}
                          </Button>
                        </div>
                      )}
                  </div>
                )}
              </Field>
              <Field error={form.formState.errors.targetRegistryId?.message} label={t('buildsPage.targetRegistry')} required>
                {fieldControl => (
                  <div className="grid gap-1.5">
                    <Controller
                      control={form.control}
                      name="targetRegistryId"
                      rules={{ required: t('common.required') }}
                      render={({ field }) => (
                        <Select
                          disabled={registriesLoading || registriesError}
                          value={!registriesLoading && !registriesError && registries.some(registry => registry.id === field.value) ? field.value : ''}
                          onValueChange={(next) => {
                            if (next)
                              field.onChange(next)
                          }}
                        >
                          <SelectTrigger {...fieldControl} className="w-full">
                            <SelectValue
                              placeholder={
                                registriesLoading
                                  ? t('common.loading')
                                  : registriesError
                                    ? t('common.unavailable')
                                    : registries.length === 0
                                      ? t('common.noOptions')
                                      : t('common.select')
                              }
                            />
                          </SelectTrigger>
                          <SelectContent>
                            {registries.length === 0
                              ? <SelectItem disabled value="__empty__">{t('common.noOptions')}</SelectItem>
                              : registries.map(registry => (
                                  <SelectItem key={registry.id} value={registry.id}>{registryOptionLabel(registry)}</SelectItem>
                                ))}
                          </SelectContent>
                        </Select>
                      )}
                    />
                    {registriesError && onRetryRegistries && (
                      <div className="flex items-center justify-between gap-2 text-xs text-danger" role="alert">
                        <span>{t('common.unavailable')}</span>
                        <Button disabled={registriesRetrying} size="sm" type="button" variant="outline" onClick={onRetryRegistries}>
                          {t('common.retry')}
                        </Button>
                      </div>
                    )}
                  </div>
                )}
              </Field>
              <Field error={form.formState.errors.targetImageRef?.message} hint={t('buildsPage.targetImageRefHint')} label={t('buildsPage.targetImageRef')} required>
                <TargetImageRefInput
                  {...form.register('targetImageRef', { required: t('common.required') })}
                  aria-invalid={Boolean(form.formState.errors.targetImageRef)}
                  placeholder={t('buildsPage.targetImageRefPlaceholder')}
                  prefix={targetImagePrefix}
                />
              </Field>
              <ProgressiveSection
                description={t('buildsPage.inheritedModuleHint')}
                summary={`${selectedDeploymentTarget?.dockerfilePath || 'Dockerfile'} · ${selectedDeploymentTarget?.buildContext || '.'}`}
                title={t('buildsPage.inheritedConfigTitle')}
              >
                <div className="grid gap-3 sm:grid-cols-2">
                  <Field label={t('buildsPage.dockerfilePath')}>
                    <Input readOnly value={selectedDeploymentTarget?.dockerfilePath || 'Dockerfile'} />
                  </Field>
                  <Field label={t('buildsPage.buildContext')}>
                    <Input readOnly value={selectedDeploymentTarget?.buildContext || '.'} />
                  </Field>
                </div>
                {selectedDeploymentTarget?.buildArgs?.trim() && (
                  <Field hint={t('buildsPage.inheritedBuildArgsHint')} label={t('buildsPage.buildArgs')}>
                    <Textarea readOnly className="min-h-20 font-mono" value={selectedDeploymentTarget.buildArgs} />
                  </Field>
                )}
              </ProgressiveSection>
              <div className="grid gap-3">
                <div>
                  <h3 className="text-sm font-semibold">{t('deploymentsPage.buildEnvironment')}</h3>
                  <p className="mt-1 text-sm text-muted-foreground">{t('buildsPage.buildEnvironmentOverrideHint')}</p>
                </div>
                <div className="grid items-start gap-3 md:grid-cols-3">
                  <Field error={form.formState.errors.buildCpuRequest?.message} label={t('deploymentsPage.buildCpuRequest')} required>
                    {fieldControl => (
                      <Controller
                        control={form.control}
                        name="buildCpuRequest"
                        rules={{ required: t('common.required') }}
                        render={({ field }) => (
                          <CpuQuotaInput
                            inputProps={fieldControl}
                            value={field.value ?? ''}
                            onChange={field.onChange}
                          />
                        )}
                      />
                    )}
                  </Field>
                  <Field error={form.formState.errors.buildMemoryRequest?.message} label={t('deploymentsPage.buildMemoryRequest')} required>
                    {fieldControl => (
                      <Controller
                        control={form.control}
                        name="buildMemoryRequest"
                        rules={{ required: t('common.required') }}
                        render={({ field }) => (
                          <MemoryQuotaInput
                            inputProps={fieldControl}
                            value={field.value ?? ''}
                            onChange={field.onChange}
                          />
                        )}
                      />
                    )}
                  </Field>
                  <Field hint={t('deploymentsPage.buildTimeoutHint')} label={t('deploymentsPage.buildTimeoutMinutes')} required>
                    {fieldControl => (
                      <div className="flex h-9 overflow-hidden rounded-control border border-input bg-background shadow-xs transition focus-within:border-ring focus-within:ring-2 focus-within:ring-ring/50">
                        <Input
                          {...fieldControl}
                          className="h-full min-w-0 flex-1 rounded-none border-0 bg-transparent px-3 shadow-none focus-visible:ring-0"
                          min={1}
                          type="number"
                          value={buildTimeoutMinutes}
                          onChange={event => form.setValue('buildTimeoutSeconds', Math.max(1, Number(event.target.value) || 1) * 60, { shouldDirty: true, shouldValidate: true })}
                        />
                        <span className="flex shrink-0 items-center border-l border-border px-3 text-sm font-medium text-muted-foreground">
                          {t('buildsPage.minutesUnit')}
                        </span>
                      </div>
                    )}
                  </Field>
                </div>
                <p className="text-xs text-muted-foreground">
                  {t('deploymentsPage.buildEstimatedPrice', { price: billingDisplay.formatAmountWithUnit(buildMinuteCost) })}
                </p>
              </div>
            </DialogBody>
            <DialogFooter>
              <DialogClose asChild>
                <Button disabled={triggerBuild.isPending} type="button" variant="outline">{t('common.cancel')}</Button>
              </DialogClose>
              <Button disabled={!form.formState.isValid || triggerBuild.isPending} type="submit">{t('buildsPage.queueBuild')}</Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
      <ApplicationBuildLogPanel
        applicationId={applicationId}
        content={logContent}
        job={effectiveLogJob}
        jobsError={buildJobsError}
        jobsLoading={buildJobsLoading}
        loading={logStreaming}
        projectId={projectId}
        retrying={Boolean(buildJobsRetrying || logStreaming)}
        run={activeLogRun}
        streamError={logStreamError}
        onActionExecuted={() => {
          void queryClient.invalidateQueries({ queryKey: ['build-runs', projectId] })
          void queryClient.invalidateQueries({ queryKey: ['build-runs-page', projectId] })
          void queryClient.invalidateQueries({ queryKey: ['releases', projectId] })
          void queryClient.invalidateQueries({ queryKey: ['deployment-targets', projectId, applicationId] })
          void queryClient.invalidateQueries({ queryKey: ['application-runtime', projectId, applicationId] })
        }}
        onClose={() => {
          setManualLogTarget(null)
          if (currentHashToken)
            setDismissedHashToken(currentHashToken)
        }}
        onRetry={() => {
          if (buildJobsError)
            onRetryBuildJobs?.()
          setLogRetryAttempt(attempt => attempt + 1)
        }}
      />
      <BuildEnvironmentEditorDialog
        description={t('buildsPage.applicationBuildEnvironmentDescription')}
        open={environmentDialogOpen}
        pending={saveApplicationEnvironment.isPending}
        secretRows={environmentSecretRows}
        title={t('buildsPage.applicationBuildEnvironment')}
        variableRows={environmentVariableRows}
        onOpenChange={setEnvironmentDialogOpen}
        onSave={() => saveApplicationEnvironment.mutate()}
        onSecretRowsChange={setEnvironmentSecretRows}
        onVariableRowsChange={setEnvironmentVariableRows}
      />
    </div>
  )
}
