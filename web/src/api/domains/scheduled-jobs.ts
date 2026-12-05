import type { PaginatedResponse, PaginationParams } from '../types'
import { paginationQuery, request } from '../core'

export type ScheduledJobType = 'script_job' | 'container_exec'
export type ScheduledJobConcurrencyPolicy = 'forbid' | 'allow'
export type ScheduledJobImageSource = 'target' | 'custom'
export type ScheduledJobScriptSource = 'inline' | 'hook'
export type ScheduledJobRunStatus = 'queued' | 'running' | 'succeeded' | 'failed' | 'timed_out' | 'skipped'

export interface ScheduledJobVolumeMount {
  name: string
  mountPath: string
  projectVolumeId: string
  readOnly: boolean
}

export interface ScheduledJob {
  id: string
  projectId: string
  name: string
  description: string
  jobType: ScheduledJobType
  cronExpr: string
  timezone: string
  concurrencyPolicy: ScheduledJobConcurrencyPolicy
  timeoutSeconds: number
  enabled: boolean
  clusterId: string
  applicationId: string
  deploymentTargetId: string
  containerName: string
  command: string
  imageSource: ScheduledJobImageSource
  imageRef: string
  scriptSource: ScheduledJobScriptSource
  hookConfigId: string
  shell: 'sh' | 'bash'
  script: string
  runtimeConfigSetIds: string[]
  envVars: Record<string, string>
  cpuRequest: string
  memoryRequest: string
  dataVolumes: ScheduledJobVolumeMount[]
  nextRunAt?: string | null
  nextRuns?: string[]
  lastRunId: string
  lastRunAt?: string | null
  lastStatus: string
  createdBy: string
  updatedBy: string
  createdAt: string
  updatedAt: string
}

export interface ScheduledJobPayload {
  name: string
  description?: string
  jobType: ScheduledJobType
  cronExpr: string
  timezone: string
  concurrencyPolicy: ScheduledJobConcurrencyPolicy
  timeoutSeconds: number
  enabled?: boolean
  clusterId?: string
  applicationId?: string
  deploymentTargetId?: string
  containerName?: string
  command?: string
  imageSource?: ScheduledJobImageSource
  imageRef?: string
  scriptSource?: ScheduledJobScriptSource
  hookConfigId?: string
  shell?: 'sh' | 'bash'
  script?: string
  runtimeConfigSetIds?: string[]
  envVars?: Record<string, string>
  cpuRequest?: string
  memoryRequest?: string
  dataVolumes?: ScheduledJobVolumeMount[]
}

export interface ScheduledJobRun {
  id: string
  scheduledJobId: string
  projectId: string
  applicationId: string
  deploymentTargetId: string
  clusterId: string
  jobName: string
  jobType: ScheduledJobType
  triggerType: 'cron' | 'manual'
  triggeredBy: string
  status: ScheduledJobRunStatus
  imageRef: string
  commandSnapshot: string
  scriptSnapshot: string
  shell: string
  cpuRequest: string
  memoryRequest: string
  podName: string
  exitCode: number
  failureCode: string
  message: string
  durationMs: number
  scheduledFor?: string | null
  startedAt?: string | null
  finishedAt?: string | null
  createdAt: string
  updatedAt: string
}

export interface ScheduledJobRunLog {
  runId: string
  content: string
  truncated: boolean
  updatedAt?: string
}

export interface ScheduledJobCronPreview {
  cronExpr: string
  timezone: string
  nextRuns: string[]
}

export interface ScheduledJobListParams extends PaginationParams {
  q?: string
  enabled?: boolean
  jobType?: ScheduledJobType | ''
}

export const scheduledJobsApi = {
  listScheduledJobs: (projectId: string, params: Partial<ScheduledJobListParams> = {}, signal?: AbortSignal) => {
    const search = new URLSearchParams(paginationQuery({ page: 1, pageSize: 20, ...params }))
    if (params.q)
      search.set('q', params.q)
    if (params.enabled !== undefined)
      search.set('enabled', String(params.enabled))
    if (params.jobType)
      search.set('jobType', params.jobType)
    return request<PaginatedResponse<ScheduledJob>>(`/projects/${encodeURIComponent(projectId)}/scheduled-jobs?${search.toString()}`, { signal })
  },
  getScheduledJob: (projectId: string, jobId: string, signal?: AbortSignal) =>
    request<ScheduledJob>(`/projects/${encodeURIComponent(projectId)}/scheduled-jobs/${encodeURIComponent(jobId)}`, { signal }),
  createScheduledJob: (projectId: string, payload: ScheduledJobPayload) =>
    request<ScheduledJob>(`/projects/${encodeURIComponent(projectId)}/scheduled-jobs`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  updateScheduledJob: (projectId: string, jobId: string, payload: ScheduledJobPayload) =>
    request<ScheduledJob>(`/projects/${encodeURIComponent(projectId)}/scheduled-jobs/${encodeURIComponent(jobId)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  toggleScheduledJobEnabled: (projectId: string, jobId: string, enabled: boolean) =>
    request<ScheduledJob>(`/projects/${encodeURIComponent(projectId)}/scheduled-jobs/${encodeURIComponent(jobId)}/enabled`, {
      method: 'PATCH',
      body: JSON.stringify({ enabled }),
    }),
  deleteScheduledJob: (projectId: string, jobId: string) =>
    request<void>(`/projects/${encodeURIComponent(projectId)}/scheduled-jobs/${encodeURIComponent(jobId)}`, {
      method: 'DELETE',
    }),
  triggerScheduledJob: (projectId: string, jobId: string) =>
    request<ScheduledJobRun>(`/projects/${encodeURIComponent(projectId)}/scheduled-jobs/${encodeURIComponent(jobId)}/trigger`, {
      method: 'POST',
    }),
  listScheduledJobRuns: (projectId: string, jobId: string, params: Partial<PaginationParams> & { status?: string } = {}, signal?: AbortSignal) => {
    const search = new URLSearchParams(paginationQuery({ page: 1, pageSize: 20, ...params }))
    if (params.status)
      search.set('status', params.status)
    return request<PaginatedResponse<ScheduledJobRun>>(
      `/projects/${encodeURIComponent(projectId)}/scheduled-jobs/${encodeURIComponent(jobId)}/runs?${search.toString()}`,
      { signal },
    )
  },
  getScheduledJobRunLog: (projectId: string, jobId: string, runId: string, signal?: AbortSignal) =>
    request<ScheduledJobRunLog>(
      `/projects/${encodeURIComponent(projectId)}/scheduled-jobs/${encodeURIComponent(jobId)}/runs/${encodeURIComponent(runId)}/logs`,
      { signal },
    ),
  previewScheduledJobCron: (projectId: string, cronExpr: string, timezone: string, count = 3) =>
    request<ScheduledJobCronPreview>(`/projects/${encodeURIComponent(projectId)}/scheduled-jobs/preview-cron`, {
      method: 'POST',
      body: JSON.stringify({ cronExpr, timezone, count }),
    }),
}
