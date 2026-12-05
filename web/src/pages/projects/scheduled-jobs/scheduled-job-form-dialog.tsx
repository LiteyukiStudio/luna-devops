import type { ScheduledJob, ScheduledJobPayload } from '@/api/domains/scheduled-jobs'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus, Trash2 } from 'lucide-react'
import { useEffect } from 'react'
import { Controller, useFieldArray, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'
import { api } from '@/api'
import { formatSmartDateTime } from '@/components/common/time-format'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'

const NONE_VALUE = '__none__'

const volumeMountSchema = z.object({
  name: z.string(),
  projectVolumeId: z.string(),
  mountPath: z.string(),
  readOnly: z.boolean(),
})

const scheduledJobSchema = z.object({
  name: z.string().trim().min(1, 'required').max(120),
  description: z.string().max(500),
  jobType: z.enum(['script_job', 'container_exec']),
  cronExpr: z.string().trim().min(1, 'required'),
  timezone: z.string().trim().min(1, 'required'),
  concurrencyPolicy: z.enum(['forbid', 'allow']),
  timeoutSeconds: z.number({ message: 'timeout' }).int('timeout').min(10, 'timeout').max(3600, 'timeout'),
  enabled: z.boolean(),
  clusterId: z.string(),
  deploymentTargetId: z.string(),
  containerName: z.string(),
  command: z.string(),
  imageSource: z.enum(['target', 'custom']),
  imageRef: z.string(),
  scriptSource: z.enum(['inline', 'hook']),
  hookConfigId: z.string(),
  shell: z.enum(['sh', 'bash']),
  script: z.string(),
  cpuRequest: z.string(),
  memoryRequest: z.string(),
  dataVolumes: z.array(volumeMountSchema),
}).superRefine((val, ctx) => {
  if (val.jobType === 'container_exec') {
    if (!val.deploymentTargetId.trim()) {
      ctx.addIssue({ code: z.ZodIssueCode.custom, path: ['deploymentTargetId'], message: 'required' })
    }
    if (!val.command.trim() || val.command.trim().length > 2000) {
      ctx.addIssue({ code: z.ZodIssueCode.custom, path: ['command'], message: 'required' })
    }
    return
  }
  if (val.imageSource === 'target' && !val.deploymentTargetId.trim()) {
    ctx.addIssue({ code: z.ZodIssueCode.custom, path: ['deploymentTargetId'], message: 'required' })
  }
  if (val.imageSource === 'custom' && !val.imageRef.trim()) {
    ctx.addIssue({ code: z.ZodIssueCode.custom, path: ['imageRef'], message: 'required' })
  }
  if (val.scriptSource === 'hook' && !val.hookConfigId.trim()) {
    ctx.addIssue({ code: z.ZodIssueCode.custom, path: ['hookConfigId'], message: 'required' })
  }
  if (val.scriptSource === 'inline' && !val.script.trim()) {
    ctx.addIssue({ code: z.ZodIssueCode.custom, path: ['script'], message: 'required' })
  }
  val.dataVolumes.forEach((vol, index) => {
    if (!vol.projectVolumeId.trim()) {
      ctx.addIssue({ code: z.ZodIssueCode.custom, path: ['dataVolumes', index, 'projectVolumeId'], message: 'required' })
    }
    if (!vol.mountPath.trim().startsWith('/')) {
      ctx.addIssue({ code: z.ZodIssueCode.custom, path: ['dataVolumes', index, 'mountPath'], message: 'absolute_path' })
    }
  })
})

type ScheduledJobFormValues = z.infer<typeof scheduledJobSchema>

function browserTimezone(): string {
  try {
    return new Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
  }
  catch {
    return 'UTC'
  }
}

function defaultFormValues(job?: ScheduledJob | null): ScheduledJobFormValues {
  if (!job) {
    return {
      name: '',
      description: '',
      jobType: 'script_job',
      cronExpr: '0 3 * * *',
      timezone: browserTimezone(),
      concurrencyPolicy: 'forbid',
      timeoutSeconds: 300,
      enabled: true,
      clusterId: '',
      deploymentTargetId: '',
      containerName: '',
      command: '',
      imageSource: 'custom',
      imageRef: '',
      scriptSource: 'inline',
      hookConfigId: '',
      shell: 'sh',
      script: '',
      cpuRequest: '',
      memoryRequest: '',
      dataVolumes: [],
    }
  }
  return {
    name: job.name,
    description: job.description ?? '',
    jobType: job.jobType,
    cronExpr: job.cronExpr,
    timezone: job.timezone || 'UTC',
    concurrencyPolicy: job.concurrencyPolicy,
    timeoutSeconds: job.timeoutSeconds || 300,
    enabled: job.enabled,
    clusterId: job.clusterId ?? '',
    deploymentTargetId: job.deploymentTargetId ?? '',
    containerName: job.containerName ?? '',
    command: job.command ?? '',
    imageSource: job.imageSource || 'custom',
    imageRef: job.imageRef ?? '',
    scriptSource: job.scriptSource || 'inline',
    hookConfigId: job.hookConfigId ?? '',
    shell: job.shell === 'bash' ? 'bash' : 'sh',
    script: job.script ?? '',
    cpuRequest: job.cpuRequest ?? '',
    memoryRequest: job.memoryRequest ?? '',
    dataVolumes: (job.dataVolumes ?? []).map(v => ({
      name: v.name ?? '',
      projectVolumeId: v.projectVolumeId,
      mountPath: v.mountPath,
      readOnly: Boolean(v.readOnly),
    })),
  }
}

export function ScheduledJobFormDialog({
  open,
  onOpenChange,
  projectId,
  editingJob,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  projectId: string
  editingJob: ScheduledJob | null
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()

  const form = useForm<ScheduledJobFormValues>({
    resolver: zodResolver(scheduledJobSchema),
    defaultValues: defaultFormValues(editingJob),
  })

  const { fields: volumeFields, append: appendVolume, remove: removeVolume } = useFieldArray({
    control: form.control,
    name: 'dataVolumes',
  })

  useEffect(() => {
    if (open) {
      form.reset(defaultFormValues(editingJob))
    }
  }, [open, editingJob, form])

  const jobType = form.watch('jobType')
  const cronExpr = form.watch('cronExpr')
  const timezone = form.watch('timezone')
  const imageSource = form.watch('imageSource')
  const scriptSource = form.watch('scriptSource')
  const deploymentTargetId = form.watch('deploymentTargetId')
  const errors = form.formState.errors

  function fieldErrorText(code?: string) {
    if (!code)
      return null
    if (code === 'timeout')
      return t('scheduledJobs.fields.validationTimeout')
    if (code === 'absolute_path')
      return t('scheduledJobs.fields.validationAbsolutePath')
    return t('scheduledJobs.fields.validationRequired')
  }

  const targetsQuery = useQuery({
    queryKey: ['scheduled-job-form-targets', projectId],
    queryFn: async () => {
      const apps = await api.listApplications(projectId)
      const allTargets = await Promise.all(
        apps.map(async (app) => {
          const targets = await api.listDeploymentTargets(projectId, app.id)
          return targets.map(target => ({
            id: target.id,
            label: `${app.name} / ${target.name} (${target.stage})`,
            clusterId: target.clusterId ?? '',
          }))
        }),
      )
      return allTargets.flat()
    },
    enabled: Boolean(open && projectId),
  })

  const clustersQuery = useQuery({
    queryKey: ['scheduled-job-form-clusters'],
    queryFn: () => api.listRuntimeClusters(),
    enabled: Boolean(open),
  })

  const hooksQuery = useQuery({
    queryKey: ['scheduled-job-form-hooks', projectId],
    queryFn: () => api.listProjectHooks(projectId),
    enabled: Boolean(open && projectId && jobType === 'script_job'),
  })

  const volumesQuery = useQuery({
    queryKey: ['scheduled-job-form-volumes', projectId],
    queryFn: () => api.listProjectVolumes(projectId, { page: 1, pageSize: 100 }),
    enabled: Boolean(open && projectId && jobType === 'script_job'),
  })

  const cronPreviewQuery = useQuery({
    queryKey: ['scheduled-job-cron-preview', projectId, cronExpr, timezone],
    queryFn: () => api.previewScheduledJobCron(projectId, cronExpr, timezone, 3),
    enabled: Boolean(open && projectId && cronExpr.trim().length > 0 && timezone.trim().length > 0),
    retry: false,
  })

  const saveMutation = useMutation({
    mutationFn: (values: ScheduledJobFormValues) => {
      const payload: ScheduledJobPayload = {
        name: values.name,
        description: values.description,
        jobType: values.jobType,
        cronExpr: values.cronExpr,
        timezone: values.timezone,
        concurrencyPolicy: values.concurrencyPolicy,
        timeoutSeconds: values.timeoutSeconds,
        enabled: values.enabled,
        clusterId: values.clusterId || undefined,
        deploymentTargetId: values.deploymentTargetId || undefined,
        containerName: values.containerName || undefined,
        command: values.command || undefined,
        imageSource: values.imageSource,
        imageRef: values.imageRef || undefined,
        scriptSource: values.scriptSource,
        hookConfigId: values.hookConfigId || undefined,
        shell: values.shell,
        script: values.script || undefined,
        runtimeConfigSetIds: editingJob && values.jobType === 'script_job' ? editingJob.runtimeConfigSetIds : undefined,
        envVars: editingJob && values.jobType === 'script_job' ? editingJob.envVars : undefined,
        cpuRequest: values.cpuRequest || undefined,
        memoryRequest: values.memoryRequest || undefined,
        dataVolumes: values.jobType === 'script_job'
          ? values.dataVolumes.map((v, idx) => ({
              name: v.name.trim() || `vol-${idx + 1}`,
              projectVolumeId: v.projectVolumeId,
              mountPath: v.mountPath.trim(),
              readOnly: v.readOnly,
            }))
          : [],
      }
      if (editingJob) {
        return api.updateScheduledJob(projectId, editingJob.id, payload)
      }
      return api.createScheduledJob(projectId, payload)
    },
    onSuccess: () => {
      toast.success(t(editingJob ? 'scheduledJobs.updateSuccess' : 'scheduledJobs.createSuccess'))
      void queryClient.invalidateQueries({ queryKey: ['project-scheduled-jobs', projectId] })
      onOpenChange(false)
    },
    onError: (err: unknown) => {
      toast.error(err instanceof Error ? err.message : t('scheduledJobs.loadErrorTitle'))
    },
  })

  const onSubmit = form.handleSubmit((values) => {
    saveMutation.mutate(values)
  })

  const cronPresets = [
    { label: t('scheduledJobs.fields.cronPresetHourly'), value: '0 * * * *' },
    { label: t('scheduledJobs.fields.cronPresetDaily'), value: '0 3 * * *' },
    { label: t('scheduledJobs.fields.cronPresetWeekly'), value: '0 3 * * 0' },
    { label: t('scheduledJobs.fields.cronPresetMonthly'), value: '0 3 1 * *' },
  ]

  const availableVolumes = volumesQuery.data?.items ?? []

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90dvh] max-w-2xl overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{t(editingJob ? 'scheduledJobs.editTitle' : 'scheduledJobs.createTitle')}</DialogTitle>
          <DialogDescription>{t('scheduledJobs.description')}</DialogDescription>
        </DialogHeader>

        <form className="grid gap-4" onSubmit={onSubmit}>
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="grid gap-1.5">
              <Label htmlFor="sjob-name">{t('scheduledJobs.fields.name')}</Label>
              <Input
                aria-invalid={Boolean(errors.name)}
                id="sjob-name"
                maxLength={120}
                placeholder={t('scheduledJobs.fields.namePlaceholder')}
                {...form.register('name')}
              />
              {errors.name && <p className="text-xs text-destructive">{fieldErrorText(errors.name.message)}</p>}
            </div>

            <div className="grid gap-1.5">
              <Label>{t('scheduledJobs.fields.jobType')}</Label>
              <Controller
                control={form.control}
                name="jobType"
                render={({ field }) => (
                  <Select value={field.value} onValueChange={field.onChange}>
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="script_job">{t('scheduledJobs.typeScriptJob')}</SelectItem>
                      <SelectItem value="container_exec">{t('scheduledJobs.typeContainerExec')}</SelectItem>
                    </SelectContent>
                  </Select>
                )}
              />
            </div>
          </div>

          <div className="grid gap-1.5">
            <Label htmlFor="sjob-desc">{t('scheduledJobs.fields.description')}</Label>
            <Input
              aria-invalid={Boolean(errors.description)}
              id="sjob-desc"
              maxLength={500}
              placeholder={t('scheduledJobs.fields.descriptionPlaceholder')}
              {...form.register('description')}
            />
            {errors.description && <p className="text-xs text-destructive">{fieldErrorText(errors.description.message)}</p>}
          </div>

          <div className="grid gap-2 rounded-container border border-border p-3">
            <div className="flex flex-wrap items-center gap-1.5">
              {cronPresets.map(preset => (
                <Button
                  key={preset.value}
                  size="sm"
                  type="button"
                  variant={cronExpr === preset.value ? 'secondary' : 'outline'}
                  onClick={() => form.setValue('cronExpr', preset.value, { shouldValidate: true })}
                >
                  {preset.label}
                </Button>
              ))}
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <div className="grid gap-1.5">
                <Label htmlFor="sjob-cron">{t('scheduledJobs.fields.cronExpr')}</Label>
                <Input
                  aria-invalid={Boolean(errors.cronExpr)}
                  className="font-mono"
                  id="sjob-cron"
                  placeholder={t('scheduledJobs.fields.cronPlaceholder')}
                  {...form.register('cronExpr')}
                />
                {errors.cronExpr && <p className="text-xs text-destructive">{fieldErrorText(errors.cronExpr.message)}</p>}
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="sjob-tz">{t('scheduledJobs.fields.timezone')}</Label>
                <Input
                  aria-invalid={Boolean(errors.timezone)}
                  id="sjob-tz"
                  placeholder="Asia/Shanghai"
                  {...form.register('timezone')}
                />
                {errors.timezone && <p className="text-xs text-destructive">{fieldErrorText(errors.timezone.message)}</p>}
              </div>
            </div>

            <div className="text-xs text-muted-foreground">
              {cronPreviewQuery.isError
                ? <span className="text-destructive">{t('scheduledJobs.fields.invalidCron')}</span>
                : cronPreviewQuery.data?.nextRuns?.length
                  ? (
                      <span>
                        {`${t('scheduledJobs.fields.nextRunsPreview')}: `}
                        {cronPreviewQuery.data.nextRuns.map(ts => formatSmartDateTime(ts, t)).join(' · ')}
                      </span>
                    )
                  : null}
            </div>
          </div>

          <div className="grid gap-3 sm:grid-cols-3">
            <div className="grid gap-1.5 sm:col-span-2">
              <Label>{t('scheduledJobs.fields.concurrencyPolicy')}</Label>
              <Controller
                control={form.control}
                name="concurrencyPolicy"
                render={({ field }) => (
                  <Select value={field.value} onValueChange={field.onChange}>
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="forbid">{t('scheduledJobs.fields.concurrencyForbid')}</SelectItem>
                      <SelectItem value="allow">{t('scheduledJobs.fields.concurrencyAllow')}</SelectItem>
                    </SelectContent>
                  </Select>
                )}
              />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="sjob-timeout">{t('scheduledJobs.fields.timeoutSeconds')}</Label>
              <Input
                aria-invalid={Boolean(errors.timeoutSeconds)}
                id="sjob-timeout"
                max={3600}
                min={10}
                type="number"
                {...form.register('timeoutSeconds', { valueAsNumber: true })}
              />
              {errors.timeoutSeconds && <p className="text-xs text-destructive">{fieldErrorText(errors.timeoutSeconds.message)}</p>}
            </div>
          </div>

          <div className="grid gap-3 sm:grid-cols-2">
            <div className="grid gap-1.5">
              <Label>{t('scheduledJobs.fields.deploymentTarget')}</Label>
              <Controller
                control={form.control}
                name="deploymentTargetId"
                render={({ field }) => (
                  <Select
                    value={jobType === 'script_job' ? (field.value || NONE_VALUE) : field.value}
                    onValueChange={(val) => {
                      const nextTargetId = val === NONE_VALUE ? '' : val
                      field.onChange(nextTargetId)
                      if (!nextTargetId && form.getValues('imageSource') === 'target') {
                        form.setValue('imageSource', 'custom', { shouldValidate: true })
                      }
                    }}
                  >
                    <SelectTrigger aria-invalid={Boolean(errors.deploymentTargetId)}>
                      <SelectValue
                        placeholder={t(
                          jobType === 'container_exec'
                            ? 'scheduledJobs.fields.deploymentTargetRequired'
                            : 'scheduledJobs.fields.deploymentTargetOptional',
                        )}
                      />
                    </SelectTrigger>
                    <SelectContent>
                      {jobType === 'script_job' && (
                        <SelectItem value={NONE_VALUE}>{t('scheduledJobs.fields.deploymentTargetOptional')}</SelectItem>
                      )}
                      {(targetsQuery.data ?? []).map(item => (
                        <SelectItem key={item.id} value={item.id}>{item.label}</SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                )}
              />
              {errors.deploymentTargetId && <p className="text-xs text-destructive">{fieldErrorText(errors.deploymentTargetId.message)}</p>}
            </div>

            {jobType === 'script_job' && !deploymentTargetId && (
              <div className="grid gap-1.5">
                <Label>{t('scheduledJobs.fields.cluster')}</Label>
                <Controller
                  control={form.control}
                  name="clusterId"
                  render={({ field }) => (
                    <Select
                      value={field.value || NONE_VALUE}
                      onValueChange={val => field.onChange(val === NONE_VALUE ? '' : val)}
                    >
                      <SelectTrigger>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value={NONE_VALUE}>{t('scheduledJobs.fields.clusterDefault')}</SelectItem>
                        {(clustersQuery.data ?? []).map(cluster => (
                          <SelectItem key={cluster.id} value={cluster.id}>{cluster.name}</SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  )}
                />
              </div>
            )}

            {jobType === 'container_exec' && (
              <div className="grid gap-1.5">
                <Label htmlFor="sjob-container">{t('scheduledJobs.fields.containerName')}</Label>
                <Input
                  id="sjob-container"
                  placeholder={t('scheduledJobs.fields.containerNamePlaceholder')}
                  {...form.register('containerName')}
                />
              </div>
            )}
          </div>

          {jobType === 'container_exec'
            ? (
                <div className="grid gap-1.5">
                  <Label htmlFor="sjob-command">{t('scheduledJobs.fields.command')}</Label>
                  <Input
                    aria-invalid={Boolean(errors.command)}
                    className="font-mono"
                    id="sjob-command"
                    maxLength={2000}
                    placeholder={t('scheduledJobs.fields.commandPlaceholder')}
                    {...form.register('command')}
                  />
                  {errors.command && <p className="text-xs text-destructive">{fieldErrorText(errors.command.message)}</p>}
                </div>
              )
            : (
                <>
                  <div className="grid gap-3 sm:grid-cols-2">
                    <div className="grid gap-1.5">
                      <Label>{t('scheduledJobs.fields.imageSource')}</Label>
                      <Controller
                        control={form.control}
                        name="imageSource"
                        render={({ field }) => (
                          <Select value={field.value} onValueChange={field.onChange}>
                            <SelectTrigger>
                              <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                              <SelectItem value="custom">{t('scheduledJobs.fields.imageSourceCustom')}</SelectItem>
                              <SelectItem disabled={!deploymentTargetId} value="target">
                                {t('scheduledJobs.fields.imageSourceTarget')}
                              </SelectItem>
                            </SelectContent>
                          </Select>
                        )}
                      />
                    </div>
                    {imageSource === 'custom' && (
                      <div className="grid gap-1.5">
                        <Label htmlFor="sjob-image">{t('scheduledJobs.fields.imageRef')}</Label>
                        <Input
                          aria-invalid={Boolean(errors.imageRef)}
                          className="font-mono"
                          id="sjob-image"
                          placeholder={t('scheduledJobs.fields.imageRefPlaceholder')}
                          {...form.register('imageRef')}
                        />
                        {errors.imageRef && <p className="text-xs text-destructive">{fieldErrorText(errors.imageRef.message)}</p>}
                      </div>
                    )}
                  </div>

                  <div className="grid gap-3 sm:grid-cols-2">
                    <div className="grid gap-1.5">
                      <Label>{t('scheduledJobs.fields.scriptSource')}</Label>
                      <Controller
                        control={form.control}
                        name="scriptSource"
                        render={({ field }) => (
                          <Select value={field.value} onValueChange={field.onChange}>
                            <SelectTrigger>
                              <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                              <SelectItem value="inline">{t('scheduledJobs.fields.scriptSourceInline')}</SelectItem>
                              <SelectItem value="hook">{t('scheduledJobs.fields.scriptSourceHook')}</SelectItem>
                            </SelectContent>
                          </Select>
                        )}
                      />
                    </div>
                    {scriptSource === 'hook'
                      ? (
                          <div className="grid gap-1.5">
                            <Label>{t('scheduledJobs.fields.hookConfig')}</Label>
                            <Controller
                              control={form.control}
                              name="hookConfigId"
                              render={({ field }) => (
                                <Select value={field.value} onValueChange={field.onChange}>
                                  <SelectTrigger aria-invalid={Boolean(errors.hookConfigId)}>
                                    <SelectValue />
                                  </SelectTrigger>
                                  <SelectContent>
                                    {(hooksQuery.data ?? []).map(hook => (
                                      <SelectItem key={hook.id} value={hook.id}>{hook.name}</SelectItem>
                                    ))}
                                  </SelectContent>
                                </Select>
                              )}
                            />
                            {errors.hookConfigId && <p className="text-xs text-destructive">{fieldErrorText(errors.hookConfigId.message)}</p>}
                          </div>
                        )
                      : (
                          <div className="grid gap-1.5">
                            <Label>{t('scheduledJobs.fields.shell')}</Label>
                            <Controller
                              control={form.control}
                              name="shell"
                              render={({ field }) => (
                                <Select value={field.value} onValueChange={field.onChange}>
                                  <SelectTrigger>
                                    <SelectValue />
                                  </SelectTrigger>
                                  <SelectContent>
                                    <SelectItem value="sh">sh</SelectItem>
                                    <SelectItem value="bash">bash</SelectItem>
                                  </SelectContent>
                                </Select>
                              )}
                            />
                          </div>
                        )}
                  </div>

                  {scriptSource === 'inline' && (
                    <div className="grid gap-1.5">
                      <Label htmlFor="sjob-script">{t('scheduledJobs.fields.script')}</Label>
                      <Textarea
                        aria-invalid={Boolean(errors.script)}
                        className="min-h-28 font-mono text-xs"
                        id="sjob-script"
                        placeholder={t('scheduledJobs.fields.scriptPlaceholder')}
                        {...form.register('script')}
                      />
                      {errors.script && <p className="text-xs text-destructive">{fieldErrorText(errors.script.message)}</p>}
                    </div>
                  )}

                  <div className="grid gap-2">
                    <div className="grid gap-3 sm:grid-cols-2">
                      <div className="grid gap-1.5">
                        <Label htmlFor="sjob-cpu">{t('scheduledJobs.fields.cpuRequest')}</Label>
                        <Input id="sjob-cpu" placeholder="500m" {...form.register('cpuRequest')} />
                      </div>
                      <div className="grid gap-1.5">
                        <Label htmlFor="sjob-mem">{t('scheduledJobs.fields.memoryRequest')}</Label>
                        <Input id="sjob-mem" placeholder="512Mi" {...form.register('memoryRequest')} />
                      </div>
                    </div>
                    <p className="text-xs text-muted-foreground">{t('scheduledJobs.fields.resourceHint')}</p>
                  </div>

                  <div className="grid gap-2 rounded-container border border-border p-3">
                    <div className="flex items-center justify-between">
                      <Label>{t('scheduledJobs.fields.volumes')}</Label>
                      <Button
                        size="sm"
                        type="button"
                        variant="outline"
                        onClick={() => appendVolume({ name: '', projectVolumeId: availableVolumes[0]?.id ?? '', mountPath: '/backup', readOnly: false })}
                      >
                        <Plus size={14} />
                        {t('scheduledJobs.fields.addVolume')}
                      </Button>
                    </div>
                    {volumeFields.map((field, index) => {
                      const volError = errors.dataVolumes?.[index]
                      return (
                        <div key={field.id} className="grid gap-1">
                          <div className="grid items-center gap-2 sm:grid-cols-[1fr_1fr_auto_auto]">
                            <Controller
                              control={form.control}
                              name={`dataVolumes.${index}.projectVolumeId`}
                              render={({ field: volField }) => (
                                <Select value={volField.value} onValueChange={volField.onChange}>
                                  <SelectTrigger aria-invalid={Boolean(volError?.projectVolumeId)}>
                                    <SelectValue placeholder={t('scheduledJobs.fields.volumeSelect')} />
                                  </SelectTrigger>
                                  <SelectContent>
                                    {availableVolumes.map(vol => (
                                      <SelectItem key={vol.id} value={vol.id}>
                                        {`${vol.displayName} (${vol.capacity})`}
                                      </SelectItem>
                                    ))}
                                  </SelectContent>
                                </Select>
                              )}
                            />
                            <Input
                              aria-invalid={Boolean(volError?.mountPath)}
                              aria-label={t('scheduledJobs.fields.mountPath')}
                              className="font-mono text-xs"
                              placeholder="/backup"
                              {...form.register(`dataVolumes.${index}.mountPath`)}
                            />
                            <Controller
                              control={form.control}
                              name={`dataVolumes.${index}.readOnly`}
                              render={({ field: roField }) => (
                                <label className="flex items-center gap-1.5 text-xs">
                                  <Checkbox checked={roField.value} onCheckedChange={checked => roField.onChange(Boolean(checked))} />
                                  {t('scheduledJobs.fields.readOnly')}
                                </label>
                              )}
                            />
                            <Button
                              aria-label={t('scheduledJobs.deleteAction')}
                              size="icon"
                              type="button"
                              variant="ghost"
                              onClick={() => removeVolume(index)}
                            >
                              <Trash2 size={14} />
                            </Button>
                          </div>
                          {(volError?.projectVolumeId || volError?.mountPath) && (
                            <p className="text-xs text-destructive">
                              {fieldErrorText(volError?.projectVolumeId?.message || volError?.mountPath?.message)}
                            </p>
                          )}
                        </div>
                      )
                    })}
                    <p className="text-xs text-muted-foreground">{t('scheduledJobs.fields.volumeRwoHint')}</p>
                  </div>
                </>
              )}

          <div className="flex items-center justify-between rounded-container border border-border px-3 py-2">
            <Label className="cursor-pointer" htmlFor="sjob-enabled">{t('scheduledJobs.fields.enabled')}</Label>
            <Controller
              control={form.control}
              name="enabled"
              render={({ field }) => (
                <Switch checked={field.value} id="sjob-enabled" onCheckedChange={field.onChange} />
              )}
            />
          </div>

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              {t('common.cancel')}
            </Button>
            <Button disabled={saveMutation.isPending} type="submit">
              {t('common.save')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
