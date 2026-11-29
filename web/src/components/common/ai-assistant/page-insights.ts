import type { AIOptionIconName } from '@luna-devops/ai-interaction-card-contract'
import type { Query, QueryClient } from '@tanstack/react-query'
import type { TFunction } from 'i18next'
import type { AIAssistantWorkspaceLocation } from './runtime-context'
import type {
  AIProposedAction,
  AIUIAction,
  Application,
  BuildRun,
  DeploymentTarget,
  GatewayRoute,
  PaginatedProjectVolumes,
  PaginatedResponse,
  PlatformEvent,
  Project,
  ProjectAIDiagnosisRecord,
  ProjectOverview,
  Release,
  RepositoryBinding,
} from '@/api'
import { useEffect, useState } from 'react'
import { normalizeProjectWorkspaceSection } from '@/pages/projects/overview/project-workspace-sections'
import { extractDashboardInsights, extractEventsInsights, extractInboxInsights } from './page-insights-global'
import {
  extractAccountSettingsInsights,
  extractAuthProvidersInsights,
  extractBillingInsights,
  extractClustersInsights,
  extractCodeRepositoriesInsights,
  extractNotificationInsights,
  extractOperationsInsights,
  extractRegistriesInsights,
} from './page-insights-infra'

export const MAX_PAGE_ERROR_INSIGHTS = 3

const MAX_ACTION_ID_LENGTH = 40
const MAX_LABEL_LENGTH = 80
const MAX_DESCRIPTION_LENGTH = 180
const MAX_MESSAGE_LENGTH = 1900
const MAX_ROOT_CAUSE_LENGTH = 420
const MAX_INLINE_SUMMARY_LENGTH = 96
export const FRESH_RUNTIME_DIAGNOSIS_WINDOW_MS = 24 * 60 * 60 * 1000

const INSIGHT_ROOT_QUERY_KEYS = new Set<string>([
  'agent-observability',
  'agent-observability-tools',
  'agent-observability-turns',
  'application-runtime',
  'applications',
  'auth-admission-policy',
  'auth-oidc-callback-config',
  'auth-providers',
  'billing',
  'build-runs',
  'build-runs-page',
  'dashboard',
  'dashboard-applications',
  'deployment-targets',
  'gateway-routes',
  'git-accounts',
  'inbox',
  'my-notification-channels',
  'my-notification-deliveries',
  'notifications',
  'platform-event',
  'platform-events',
  'project',
  'project-ai-diagnoses',
  'project-notification-channels',
  'project-notification-deliveries',
  'project-overview',
  'project-overview-build-runs',
  'project-overview-events',
  'project-volumes',
  'projects',
  'registries',
  'registry-credentials',
  'releases',
  'repository-bindings',
  'runtime-cluster-pressure',
  'runtime-cluster-resources',
  'runtime-clusters',
  'scoped-notification-channels',
])

const SAFE_PROPOSED_ARG_KEYS = new Set([
  'application',
  'applicationId',
  'buildContext',
  'buildCpuRequest',
  'buildDirectory',
  'buildMemoryRequest',
  'buildRunId',
  'buildTimeoutSeconds',
  'cpuLimit',
  'cpuRequest',
  'deploymentTargetId',
  'dockerfilePath',
  'forceImagePull',
  'imageRef',
  'memoryLimit',
  'memoryRequest',
  'project',
  'projectId',
  'releaseId',
  'replicas',
  'rollbackToReleaseId',
  'servicePort',
  'sourceBranch',
  'stage',
  'target',
  'targetId',
  'toReleaseId',
])

const SAFE_AUTOSCALING_SUBKEYS = [
  'enabled',
  'minReplicas',
  'maxReplicas',
  'cpuPercent',
  'memoryPercent',
] as const

export interface DiagnosisLike {
  confidence?: string
  failureCode?: string
  proposedAction?: AIProposedAction
  rootCauseSummary: string
  status: 'running' | 'succeeded' | 'failed'
  suggestions?: string[]
  triggerCode?: string
}

export interface RankedInsight {
  action: AIUIAction
  priority: number
}

export interface ExtractPageInsightsOptions {
  isPlatformAdmin?: boolean
}

/**
 * 仅在空会话欢迎页可见时订阅洞察相关 QueryCache 的完成/错误变更。
 * 通过 queueMicrotask 合并异步通知，避免子组件挂载 useQuery 触发同步 setState 跨组件渲染警告。
 */
export function useQueryCacheInsightRevision(queryClient: QueryClient, enabled: boolean): number {
  const [revision, setRevision] = useState(0)
  useEffect(() => {
    if (!enabled)
      return
    let disposed = false
    let scheduled = false
    const scheduleBump = () => {
      if (scheduled || disposed)
        return
      scheduled = true
      queueMicrotask(() => {
        scheduled = false
        if (!disposed)
          setRevision(current => current + 1)
      })
    }
    const unsubscribe = queryClient.getQueryCache().subscribe((event) => {
      const rootKey = event.query.queryKey[0]
      if (typeof rootKey !== 'string' || !INSIGHT_ROOT_QUERY_KEYS.has(rootKey))
        return
      if (event.type === 'added') {
        if (event.query.state.status === 'success')
          scheduleBump()
        return
      }
      if (event.type === 'removed' || event.type === 'observerAdded' || event.type === 'observerRemoved' || event.type === 'observerOptionsUpdated') {
        scheduleBump()
        return
      }
      if (event.type === 'updated' && (event.action.type === 'success' || event.action.type === 'error')) {
        scheduleBump()
      }
    })
    return () => {
      disposed = true
      unsubscribe()
    }
  }, [enabled, queryClient])
  return enabled ? revision : 0
}

export function extractAIPageErrorInsights(
  queryClient: QueryClient,
  location: Pick<AIAssistantWorkspaceLocation, 'pathname' | 'search' | 'hash'>,
  t: TFunction,
  options: ExtractPageInsightsOptions = {},
): AIUIAction[] {
  const normalized = location.pathname.replace(/\/+$/u, '') || '/'

  if (normalized === '/' || normalized === '/dashboard') {
    return finalizeInsights(extractDashboardInsights(queryClient, t, options))
  }

  if (normalized === '/inbox') {
    return finalizeInsights(extractInboxInsights(queryClient, location, t))
  }

  if (normalized === '/events') {
    return finalizeInsights(extractEventsInsights(queryClient, location, t))
  }

  const appEditMatch = normalized.match(/^\/projects\/([^/]+)\/apps\/([^/]+)\/deployments\/([^/]+)\/edit$/)
  if (appEditMatch?.[1] && appEditMatch[2] && appEditMatch[3]) {
    return finalizeInsights(extractApplicationInsights(queryClient, {
      applicationId: decodeSafeSegment(appEditMatch[2]),
      focusTargetId: decodeSafeSegment(appEditMatch[3]),
      hash: location.hash,
      projectId: decodeSafeSegment(appEditMatch[1]),
      search: location.search,
    }, t))
  }

  const appMatch = normalized.match(/^\/projects\/([^/]+)\/apps\/([^/]+)(?:\/deployments\/new)?$/)
  if (appMatch?.[1] && appMatch[2]) {
    return finalizeInsights(extractApplicationInsights(queryClient, {
      applicationId: decodeSafeSegment(appMatch[2]),
      hash: location.hash,
      projectId: decodeSafeSegment(appMatch[1]),
      search: location.search,
    }, t))
  }

  const projectMatch = normalized.match(/^\/projects\/([^/]+)$/)
  if (projectMatch?.[1]) {
    return finalizeInsights(extractProjectWorkspaceInsights(queryClient, {
      hash: location.hash,
      projectId: decodeSafeSegment(projectMatch[1]),
      search: location.search,
    }, t))
  }

  if (normalized === '/projects') {
    return finalizeInsights(extractProjectsListInsights(queryClient, t))
  }

  if (normalized === '/clusters') {
    return finalizeInsights(extractClustersInsights(queryClient, t))
  }

  if (normalized === '/code-repositories') {
    return finalizeInsights(extractCodeRepositoriesInsights(queryClient, t))
  }

  if (normalized === '/registries') {
    return finalizeInsights(extractRegistriesInsights(queryClient, t, options))
  }

  if (normalized === '/billing') {
    return finalizeInsights(extractBillingInsights(queryClient, t, { isProjectMode: false }))
  }

  if (normalized === '/settings/notifications') {
    return finalizeInsights(extractNotificationInsights(queryClient, { kind: 'platform' }, t))
  }

  if (normalized === '/notification-channels') {
    return finalizeInsights(extractNotificationInsights(queryClient, { kind: 'scoped' }, t))
  }

  if (normalized === '/settings/account') {
    return finalizeInsights(extractAccountSettingsInsights(queryClient, location, t))
  }

  if (normalized === '/settings/operations') {
    return finalizeInsights(extractOperationsInsights(queryClient, t, options))
  }

  if (normalized === '/settings/auth-providers') {
    return finalizeInsights(extractAuthProvidersInsights(queryClient, t, options))
  }

  return []
}

function finalizeInsights(candidates: RankedInsight[]): AIUIAction[] {
  const sorted = [...candidates].sort((left, right) => left.priority - right.priority)
  const seen = new Set<string>()
  const result: AIUIAction[] = []
  for (const item of sorted) {
    const dedupeKey = item.action.id ?? `${item.action.type}:${item.action.label ?? ''}`
    if (seen.has(dedupeKey))
      continue
    seen.add(dedupeKey)
    result.push(item.action)
    if (result.length >= MAX_PAGE_ERROR_INSIGHTS)
      break
  }
  return result
}

function extractApplicationInsights(
  queryClient: QueryClient,
  context: {
    applicationId: string
    focusTargetId?: string
    hash: string
    projectId: string
    search: string
  },
  t: TFunction,
): RankedInsight[] {
  const { applicationId, focusTargetId, projectId } = context
  const searchParams = new URLSearchParams(context.search)
  const hashParams = new URLSearchParams(context.hash.replace(/^#/, ''))
  const activeTab = searchParams.get('tab') ?? 'overview'
  const hashBuildRunId = hashParams.get('buildRunId')?.trim() ?? ''
  const hashReleaseId = hashParams.get('releaseId')?.trim() ?? ''
  const hashTargetId = focusTargetId ?? hashParams.get('targetId')?.trim() ?? ''

  const insights: RankedInsight[] = []

  // 1. 构建异常（最新无筛选构建，或 URL #buildRunId 显式聚焦的构建）
  const { allKnownRuns, unfilteredLatestRuns } = collectApplicationBuildRuns(queryClient, projectId, applicationId)
  const focusedFailedBuild = hashBuildRunId
    ? allKnownRuns.find(run => run.id === hashBuildRunId && isFailedBuildRun(run))
    : undefined
  const latestBuild = latestItemByDate(unfilteredLatestRuns, run => run.createdAt)
  const targetFailedBuild = focusedFailedBuild ?? (latestBuild && isFailedBuildRun(latestBuild) ? latestBuild : undefined)
  if (targetFailedBuild) {
    const branch = targetFailedBuild.sourceBranch?.trim() || targetFailedBuild.sourceTag?.trim()
    const rawCode = targetFailedBuild.failureCode || (targetFailedBuild.status === 'timeout' ? 'timeout' : '')
    const localizedCode = localizeWorkflowFailureCode(rawCode, t)
    const diagnosis = targetFailedBuild.aiDiagnosis ?? findProjectDiagnosisRecord(queryClient, projectId, 'build_run', targetFailedBuild.id)
    const label = branch
      ? t('aiAssistant.options.insights.application.buildFailed.labelBranch', { branch: truncateInline(branch, 28) })
      : t('aiAssistant.options.insights.application.buildFailed.label')
    const description = formatInsightDescription(
      diagnosis,
      localizedCode
        ? t('aiAssistant.options.insights.application.buildFailed.descriptionCode', { code: localizedCode })
        : t('aiAssistant.options.insights.application.buildFailed.description'),
      t,
    )
    const metaParts = [
      branch ? `branch=${branch}` : '',
      rawCode ? `failureCode=${rawCode}` : `status=${targetFailedBuild.status}`,
      targetFailedBuild.deploymentTargetId ? `deploymentTargetId=${targetFailedBuild.deploymentTargetId}` : '',
    ].filter(Boolean)
    const baseMessage = t('aiAssistant.options.insights.application.buildFailed.message', {
      meta: metaParts.length > 0 ? `, ${metaParts.join(', ')}` : '',
      runId: targetFailedBuild.id,
    })
    insights.push({
      action: buildInsightAction({
        description,
        icon: 'wrench',
        id: toInsightActionId('app-build', targetFailedBuild.id),
        label,
        message: appendAIDiagnosisContext(baseMessage, diagnosis, t),
      }, t),
      priority: activeTab === 'builds' || Boolean(focusedFailedBuild) ? 10 : 22,
    })
  }

  // 2. 发布异常（URL 指定发布或各部署目标最新一次发布为 failed）
  const releases = (readFreshestQueryData<Release[]>(queryClient, ['releases', projectId, applicationId]) ?? [])
    .filter(item => item.projectId === projectId && item.applicationId === applicationId)
  const deploymentTargets = (readFreshestQueryData<DeploymentTarget[]>(queryClient, ['deployment-targets', projectId, applicationId]) ?? [])
    .filter(item => item.projectId === projectId && item.applicationId === applicationId && item.deleteStatus !== 'deleted')
  const targetMap = new Map(deploymentTargets.map(target => [target.id, target]))

  const focusedFailedRelease = hashReleaseId
    ? releases.find(release => release.id === hashReleaseId && isActionableFailedRelease(release))
    : undefined
  const latestReleasesPerTarget = latestReleasesGroupedByTarget(releases)
  const candidateFailedRelease = focusedFailedRelease ?? selectMostRelevantFailedRelease(latestReleasesPerTarget, hashTargetId)
  if (candidateFailedRelease) {
    const target = targetMap.get(candidateFailedRelease.deploymentTargetId)
    const targetLabel = target?.name?.trim() || target?.stage?.trim() || ''
    const rawCode = candidateFailedRelease.failureCode || ''
    const localizedCode = localizeWorkflowFailureCode(rawCode, t)
    const diagnosis = candidateFailedRelease.aiDiagnosis ?? findProjectDiagnosisRecord(queryClient, projectId, 'release', candidateFailedRelease.id)
    const label = targetLabel
      ? t('aiAssistant.options.insights.application.releaseFailed.labelTarget', { target: truncateInline(targetLabel, 28) })
      : t('aiAssistant.options.insights.application.releaseFailed.label')
    const description = formatInsightDescription(
      diagnosis,
      localizedCode
        ? t('aiAssistant.options.insights.application.releaseFailed.descriptionCode', { code: localizedCode })
        : t('aiAssistant.options.insights.application.releaseFailed.description'),
      t,
    )
    const metaParts = [
      candidateFailedRelease.deploymentTargetId ? `deploymentTargetId=${candidateFailedRelease.deploymentTargetId}` : '',
      targetLabel ? `target=${targetLabel}` : '',
      rawCode ? `failureCode=${rawCode}` : '',
    ].filter(Boolean)
    const baseMessage = t('aiAssistant.options.insights.application.releaseFailed.message', {
      meta: metaParts.length > 0 ? `, ${metaParts.join(', ')}` : '',
      releaseId: candidateFailedRelease.id,
    })
    insights.push({
      action: buildInsightAction({
        description,
        icon: 'rocket',
        id: toInsightActionId('app-rel', candidateFailedRelease.id),
        label,
        message: appendAIDiagnosisContext(baseMessage, diagnosis, t),
      }, t),
      priority: activeTab === 'deployments' || Boolean(focusedFailedRelease) || Boolean(focusTargetId) ? 11 : 20,
    })
  }

  // 3. 运行时工作负载异常（degraded / unavailable / delete_failed）
  const rawRuntimeApp = readFreshestQueryData<Application>(queryClient, ['application-runtime', projectId, applicationId])
  const runtimeApp = rawRuntimeApp?.id === applicationId && rawRuntimeApp?.projectId === projectId
    ? rawRuntimeApp
    : undefined
  const abnormalRuntime = findAbnormalDeploymentTarget(runtimeApp, deploymentTargets, hashTargetId)
  if (abnormalRuntime) {
    const runtimeDiagnosis = abnormalRuntime.status === 'degraded'
      ? findMatchingRuntimeTargetDiagnosis(queryClient, projectId, abnormalRuntime)
      : undefined
    const label = abnormalRuntime.label
      ? t('aiAssistant.options.insights.application.runtimeAbnormal.labelTarget', { target: truncateInline(abnormalRuntime.label, 28) })
      : t('aiAssistant.options.insights.application.runtimeAbnormal.label')
    const fallbackDescription = abnormalRuntime.status === 'delete_failed'
      ? t('aiAssistant.options.insights.application.runtimeAbnormal.descriptionDeleteFailed')
      : abnormalRuntime.status === 'unavailable'
        ? t('aiAssistant.options.insights.application.runtimeAbnormal.descriptionUnavailable')
        : t('aiAssistant.options.insights.application.runtimeAbnormal.description', {
            desired: abnormalRuntime.desiredReplicas,
            ready: abnormalRuntime.readyReplicas,
          })
    const description = formatInsightDescription(runtimeDiagnosis, fallbackDescription, t)
    const metaParts = [
      abnormalRuntime.stage ? `stage=${abnormalRuntime.stage}` : '',
      `status=${abnormalRuntime.status}`,
      abnormalRuntime.observationCode ? `observationCode=${abnormalRuntime.observationCode}` : '',
    ].filter(Boolean)
    const metaSuffix = metaParts.length > 0 ? `, ${metaParts.join(', ')}` : ''
    const baseMessage = abnormalRuntime.status === 'delete_failed'
      ? t('aiAssistant.options.insights.application.runtimeAbnormal.messageDeleteFailed', {
          meta: metaSuffix,
          target: abnormalRuntime.label || abnormalRuntime.id,
          targetId: abnormalRuntime.id,
        })
      : abnormalRuntime.status === 'unavailable'
        ? t('aiAssistant.options.insights.application.runtimeAbnormal.messageUnavailable', {
            meta: metaSuffix,
            target: abnormalRuntime.label || abnormalRuntime.id,
            targetId: abnormalRuntime.id,
          })
        : t('aiAssistant.options.insights.application.runtimeAbnormal.message', {
            desired: abnormalRuntime.desiredReplicas,
            meta: metaSuffix,
            ready: abnormalRuntime.readyReplicas,
            target: abnormalRuntime.label || abnormalRuntime.id,
            targetId: abnormalRuntime.id,
          })
    insights.push({
      action: buildInsightAction({
        description,
        icon: 'activity',
        id: toInsightActionId('app-rt', abnormalRuntime.id),
        label,
        message: appendAIDiagnosisContext(baseMessage, runtimeDiagnosis, t),
      }, t),
      priority: activeTab === 'deployments' || activeTab === 'topology' || Boolean(focusTargetId) ? 12 : 18,
    })
  }

  // 4. 访问入口异常（包含已停用路由的删除失败，以及已启用路由的证书/网关/DNS 异常）
  const gatewayRoutes = (readFreshestQueryData<GatewayRoute[]>(queryClient, ['gateway-routes', projectId, applicationId]) ?? [])
    .filter(route => route.projectId === projectId && route.applicationId === applicationId && route.deleteStatus !== 'deleted')
  const certBrokenRoute = gatewayRoutes.find(route =>
    route.enabled && route.tlsMode !== 'http-only' && (route.certificateStatus === 'failed' || route.certificateStatus === 'expired'),
  )
  if (certBrokenRoute) {
    const host = certBrokenRoute.host?.trim()
    insights.push({
      action: buildInsightAction({
        description: t('aiAssistant.options.insights.application.gatewayCertFailed.description'),
        icon: 'shield-check',
        id: toInsightActionId('app-cert', certBrokenRoute.id),
        label: host
          ? t('aiAssistant.options.insights.application.gatewayCertFailed.labelHost', { host: truncateInline(host, 30) })
          : t('aiAssistant.options.insights.application.gatewayCertFailed.label'),
        message: t('aiAssistant.options.insights.application.gatewayCertFailed.message', {
          certStatus: certBrokenRoute.certificateStatus,
          host: host || certBrokenRoute.id,
          routeId: certBrokenRoute.id,
        }),
      }, t),
      priority: activeTab === 'gateway' ? 10 : 26,
    })
  }
  else {
    const brokenRoute = gatewayRoutes.find(route =>
      route.deleteStatus === 'delete_failed'
      || (route.enabled && (route.status === 'failed' || route.dnsStatus === 'failed')),
    )
    if (brokenRoute) {
      const host = brokenRoute.host?.trim()
      insights.push({
        action: buildInsightAction({
          description: t('aiAssistant.options.insights.application.gatewayRouteFailed.description'),
          icon: 'globe',
          id: toInsightActionId('app-gw', brokenRoute.id),
          label: host
            ? t('aiAssistant.options.insights.application.gatewayRouteFailed.labelHost', { host: truncateInline(host, 30) })
            : t('aiAssistant.options.insights.application.gatewayRouteFailed.label'),
          message: t('aiAssistant.options.insights.application.gatewayRouteFailed.message', {
            dnsStatus: brokenRoute.dnsStatus,
            host: host || brokenRoute.id,
            routeId: brokenRoute.id,
            status: brokenRoute.deleteStatus === 'delete_failed' ? 'delete_failed' : brokenRoute.status,
          }),
        }, t),
        priority: activeTab === 'gateway' ? 11 : 28,
      })
    }
  }

  // 5. 代码仓库绑定 Webhook 异常（同时兼容 overview/builds 的按应用查询与 settings 页签的 'all' 查询）
  const repoBindings = collectApplicationRepositoryBindings(queryClient, projectId, applicationId)
  const brokenBinding = repoBindings.find(binding =>
    binding.webhookEnabled && (binding.webhookStatus === 'degraded' || binding.webhookStatus === 'unavailable'),
  )
  if (brokenBinding) {
    const repoLabel = [brokenBinding.owner, brokenBinding.repo].filter(Boolean).join('/')
    const metaParts = [
      `webhookStatus=${brokenBinding.webhookStatus}`,
      brokenBinding.webhookObservationCode ? `observationCode=${brokenBinding.webhookObservationCode}` : '',
    ].filter(Boolean)
    insights.push({
      action: buildInsightAction({
        description: t('aiAssistant.options.insights.application.repoWebhookFailed.description'),
        icon: 'git-branch',
        id: toInsightActionId('app-repo', brokenBinding.id),
        label: repoLabel
          ? t('aiAssistant.options.insights.application.repoWebhookFailed.labelRepo', { repo: truncateInline(repoLabel, 30) })
          : t('aiAssistant.options.insights.application.repoWebhookFailed.label'),
        message: t('aiAssistant.options.insights.application.repoWebhookFailed.message', {
          bindingId: brokenBinding.id,
          meta: metaParts.length > 0 ? `, ${metaParts.join(', ')}` : '',
          repo: repoLabel || brokenBinding.id,
        }),
      }, t),
      priority: activeTab === 'builds' || activeTab === 'settings' ? 16 : 32,
    })
  }

  return insights
}

function extractProjectWorkspaceInsights(
  queryClient: QueryClient,
  context: {
    hash: string
    projectId: string
    search: string
  },
  t: TFunction,
): RankedInsight[] {
  const { projectId } = context
  const section = normalizeProjectWorkspaceSection(new URLSearchParams(context.search).get('tab'))
  const insights: RankedInsight[] = []
  const coveredSubjectIds = new Set<string>()
  const coveredAppIds = new Set<string>()
  const coveredTargetIds = new Set<string>()

  // 0. 项目本身删除失败
  const project = readFreshestQueryData<Project>(queryClient, ['project', projectId])
  if (project && project.id === projectId && project.deleteStatus === 'delete_failed') {
    coveredSubjectIds.add(project.id)
    insights.push({
      action: buildInsightAction({
        description: t('aiAssistant.options.insights.project.deleteFailed.description'),
        icon: 'wrench',
        id: toInsightActionId('prj-del', project.id),
        label: t('aiAssistant.options.insights.project.deleteFailed.label', { project: truncateInline(project.name || project.id, 28) }),
        message: t('aiAssistant.options.insights.project.deleteFailed.message', {
          meta: '',
          project: project.name || project.id,
          projectId: project.id,
        }),
      }, t),
      priority: 5,
    })
  }

  // 1. 项目内异常应用（实时运行态 degraded / unavailable / delete_failed），如存在新鲜匹配的运行时 AI 诊断则直接合并透传
  const applications = collectProjectApplications(queryClient, projectId)
  const abnormalApp = applications.find(app =>
    app.deleteStatus === 'delete_failed'
    || app.deploymentSummary?.status === 'degraded'
    || app.deploymentSummary?.status === 'unavailable',
  )
  let attachedDiagnosisRecordId = ''
  if (abnormalApp) {
    coveredAppIds.add(abnormalApp.id)
    coveredSubjectIds.add(abnormalApp.id)
    const status = abnormalApp.deleteStatus === 'delete_failed'
      ? 'delete_failed'
      : (abnormalApp.deploymentSummary?.status ?? 'degraded')
    const abnormalTarget = abnormalApp.deploymentSummary?.targets.find(
      target => target.enabled && (target.status === 'degraded' || target.status === 'unavailable'),
    )
    if (abnormalTarget?.id)
      coveredTargetIds.add(abnormalTarget.id)

    const matchingRuntimeDiag = status === 'degraded' && abnormalTarget
      ? findMatchingRuntimeTargetDiagnosis(queryClient, projectId, {
          currentReleaseDeployedAt: abnormalTarget.currentRelease?.deployedAt,
          id: abnormalTarget.id,
          observationCode: abnormalTarget.observationCode,
        })
      : undefined
    if (matchingRuntimeDiag)
      attachedDiagnosisRecordId = matchingRuntimeDiag.id

    const metaParts = [
      `status=${status}`,
      abnormalTarget?.id ? `deploymentTargetId=${abnormalTarget.id}` : '',
      abnormalTarget?.observationCode ? `observationCode=${abnormalTarget.observationCode}` : '',
    ].filter(Boolean)
    const baseMessage = t('aiAssistant.options.insights.project.appAbnormal.message', {
      app: abnormalApp.name || abnormalApp.identifier,
      appId: abnormalApp.id,
      meta: metaParts.length > 0 ? `, ${metaParts.join(', ')}` : '',
    })
    insights.push({
      action: buildInsightAction({
        description: formatInsightDescription(
          matchingRuntimeDiag,
          t('aiAssistant.options.insights.project.appAbnormal.description'),
          t,
        ),
        icon: 'activity',
        id: toInsightActionId('prj-app', abnormalApp.id),
        label: t('aiAssistant.options.insights.project.appAbnormal.label', {
          app: truncateInline(abnormalApp.name || abnormalApp.identifier, 28),
        }),
        message: appendAIDiagnosisContext(baseMessage, matchingRuntimeDiag, t),
      }, t),
      priority: section === 'apps' || section === 'overview' || section === 'topology' ? 12 : 24,
    })
  }

  // 2. 项目数据卷异常（unavailable / error / lastErrorCode）
  const volumes = collectProjectVolumes(queryClient, projectId)
  const abnormalVolume = volumes.find(volume =>
    volume.availability === 'unavailable'
    || volume.lifecycleState === 'error'
    || Boolean(volume.lastErrorCode),
  )
  if (abnormalVolume) {
    coveredSubjectIds.add(abnormalVolume.id)
    const volumeName = abnormalVolume.displayName || abnormalVolume.claimName || abnormalVolume.id
    const metaParts = [
      `availability=${abnormalVolume.availability}`,
      `lifecycleState=${abnormalVolume.lifecycleState}`,
      abnormalVolume.lastErrorCode ? `errorCode=${abnormalVolume.lastErrorCode}` : '',
    ].filter(Boolean)
    insights.push({
      action: buildInsightAction({
        description: t('aiAssistant.options.insights.project.volumeAbnormal.description'),
        icon: 'database',
        id: toInsightActionId('prj-vol', abnormalVolume.id),
        label: t('aiAssistant.options.insights.project.volumeAbnormal.label', {
          volume: truncateInline(volumeName, 26),
        }),
        message: t('aiAssistant.options.insights.project.volumeAbnormal.message', {
          meta: metaParts.length > 0 ? `, ${metaParts.join(', ')}` : '',
          volume: volumeName,
          volumeId: abnormalVolume.id,
        }),
      }, t),
      priority: section === 'volumes' ? 10 : 27,
    })
  }

  // 3. 项目概览最近构建失败（按部署目标/应用分组取最新一条，避免已被新构建修复的旧失败误报）
  const overviewBuilds = (readFreshestQueryData<PaginatedResponse<BuildRun>>(queryClient, ['project-overview-build-runs', projectId])?.items ?? [])
    .filter(run => run.projectId === projectId)
  const latestBuildsPerTarget = latestBuildsGroupedByScope(overviewBuilds)
  const failedProjectBuild = latestItemByDate(
    [...latestBuildsPerTarget.values()].filter(isFailedBuildRun),
    run => run.createdAt,
  )
  if (failedProjectBuild) {
    coveredSubjectIds.add(failedProjectBuild.id)
    const branch = failedProjectBuild.sourceBranch?.trim() || failedProjectBuild.sourceTag?.trim()
    const diagnosis = failedProjectBuild.aiDiagnosis ?? findProjectDiagnosisRecord(queryClient, projectId, 'build_run', failedProjectBuild.id)
    if (diagnosis && 'id' in diagnosis)
      attachedDiagnosisRecordId = diagnosis.id
    const metaParts = [
      failedProjectBuild.applicationId ? `applicationId=${failedProjectBuild.applicationId}` : '',
      branch ? `branch=${branch}` : '',
      failedProjectBuild.failureCode ? `failureCode=${failedProjectBuild.failureCode}` : `status=${failedProjectBuild.status}`,
    ].filter(Boolean)
    const baseMessage = t('aiAssistant.options.insights.project.buildFailed.message', {
      meta: metaParts.length > 0 ? `, ${metaParts.join(', ')}` : '',
      runId: failedProjectBuild.id,
    })
    insights.push({
      action: buildInsightAction({
        description: formatInsightDescription(
          diagnosis,
          t('aiAssistant.options.insights.project.buildFailed.description'),
          t,
        ),
        icon: 'wrench',
        id: toInsightActionId('prj-bld', failedProjectBuild.id),
        label: branch
          ? t('aiAssistant.options.insights.project.buildFailed.labelBranch', { branch: truncateInline(branch, 26) })
          : t('aiAssistant.options.insights.project.buildFailed.label'),
        message: appendAIDiagnosisContext(baseMessage, diagnosis, t),
      }, t),
      priority: 18,
    })
  }

  // 4. 项目 AI 诊断中心：仅在发生新鲜自愈熔断，或用户在 ai-diagnosis 分区查看尚未被上方卡片覆盖的新鲜未自愈记录时单独展示（不拿旧历史冒充实时故障）
  const firstPageDiagnoses = collectFirstPageProjectDiagnosisRecords(queryClient, projectId)
  const standaloneDiagnosis = firstPageDiagnoses.find((record) => {
    if (record.status !== 'succeeded' || record.id === attachedDiagnosisRecordId)
      return false
    if (!isWithinWindow(record.createdAt, FRESH_RUNTIME_DIAGNOSIS_WINDOW_MS))
      return false
    if (coveredSubjectIds.has(record.subjectId))
      return false
    if (record.subjectType === 'runtime_incident' && (coveredAppIds.has(record.applicationId) || coveredTargetIds.has(record.deploymentTargetId)))
      return false
    // 若缓存中该应用当前已确认全绿，则不把历史诊断当作待修故障。
    const cachedApp = applications.find(app => app.id === record.applicationId)
    if (record.subjectType === 'runtime_incident' && cachedApp?.deploymentSummary?.status === 'ready')
      return false
    if (record.subjectType === 'build_run') {
      const scopeKey = record.deploymentTargetId || record.applicationId
      const latestInScope = scopeKey ? latestBuildsPerTarget.get(scopeKey) : undefined
      if (latestInScope && latestInScope.id !== record.subjectId && latestInScope.status === 'succeeded')
        return false
    }
    if (record.circuitBreakerTripped)
      return true
    return section === 'ai-diagnosis' && record.autoHealStatus !== 'succeeded'
  })
  if (standaloneDiagnosis) {
    coveredSubjectIds.add(standaloneDiagnosis.subjectId)
    const subjectLabel = [standaloneDiagnosis.applicationName, standaloneDiagnosis.deploymentTargetName]
      .filter(Boolean)
      .join(' / ') || standaloneDiagnosis.subjectId
    const metaParts = [
      `subjectType=${standaloneDiagnosis.subjectType}`,
      `subjectId=${standaloneDiagnosis.subjectId}`,
      standaloneDiagnosis.applicationId ? `applicationId=${standaloneDiagnosis.applicationId}` : '',
      standaloneDiagnosis.deploymentTargetId ? `deploymentTargetId=${standaloneDiagnosis.deploymentTargetId}` : '',
      standaloneDiagnosis.circuitBreakerTripped ? 'circuitBreakerTripped=true' : '',
    ].filter(Boolean)
    const baseMessage = t('aiAssistant.options.insights.project.aiDiagnosisAction.message', {
      meta: metaParts.length > 0 ? `, ${metaParts.join(', ')}` : '',
      recordId: standaloneDiagnosis.id,
      subject: subjectLabel,
    })
    insights.push({
      action: buildInsightAction({
        description: formatInsightDescription(
          standaloneDiagnosis,
          t('aiAssistant.options.insights.project.aiDiagnosisAction.description'),
          t,
        ),
        icon: 'wrench',
        id: toInsightActionId('prj-diag', standaloneDiagnosis.id),
        label: t('aiAssistant.options.insights.project.aiDiagnosisAction.label', {
          subject: truncateInline(subjectLabel, 26),
        }),
        message: appendAIDiagnosisContext(baseMessage, standaloneDiagnosis, t),
      }, t),
      priority: section === 'ai-diagnosis' || standaloneDiagnosis.circuitBreakerTripped ? 8 : 25,
    })
  }

  // 5. 项目概览统计：近期失败发布 & 访问入口异常
  const overview = readFreshestQueryData<ProjectOverview>(queryClient, ['project-overview', projectId])
  if (overview && overview.failedReleases > 0) {
    insights.push({
      action: buildInsightAction({
        description: t('aiAssistant.options.insights.project.releaseFailed.description'),
        icon: 'rocket',
        id: toInsightActionId('prj-rel', projectId),
        label: t('aiAssistant.options.insights.project.releaseFailed.label', { count: overview.failedReleases }),
        message: t('aiAssistant.options.insights.project.releaseFailed.message', { count: overview.failedReleases }),
      }, t),
      priority: 21,
    })
  }
  if (overview && (overview.accessRoutes.status === 'degraded' || overview.accessRoutes.status === 'unavailable')) {
    const meta = overview.accessRoutes.observationCode ? ` (${overview.accessRoutes.observationCode})` : ''
    insights.push({
      action: buildInsightAction({
        description: t('aiAssistant.options.insights.project.gatewayNotReady.description'),
        icon: 'globe',
        id: toInsightActionId('prj-gw', projectId),
        label: t('aiAssistant.options.insights.project.gatewayNotReady.label'),
        message: t('aiAssistant.options.insights.project.gatewayNotReady.message', {
          meta,
          status: overview.accessRoutes.status,
        }),
      }, t),
      priority: 23,
    })
  }

  // 6. 项目近期错误事件（排除已被上方构建/应用/数据卷卡片覆盖的同一资源事件）
  const recentEvents = (readFreshestQueryData<PaginatedResponse<PlatformEvent>>(queryClient, ['project-overview-events', projectId])?.items ?? [])
    .filter(event => !event.projectId || event.projectId === projectId)
  const errorEvent = recentEvents.find((event) => {
    if (event.severity !== 'error' && event.status !== 'failed')
      return false
    if (event.resourceId && coveredSubjectIds.has(event.resourceId))
      return false
    if (event.applicationId && coveredAppIds.has(event.applicationId) && event.type.startsWith('runtime.'))
      return false
    if (event.type === 'build.failed' && event.deploymentTargetId) {
      const latestBuildInTarget = latestBuildsPerTarget.get(event.deploymentTargetId)
      if (latestBuildInTarget?.status === 'succeeded')
        return false
    }
    return true
  })
  if (errorEvent) {
    const isHookEvent = errorEvent.type.startsWith('hook.')
    insights.push({
      action: buildInsightAction({
        description: t('aiAssistant.options.insights.project.eventError.description', {
          eventType: truncateInline(errorEvent.type, 40),
        }),
        icon: 'activity',
        id: toInsightActionId('prj-evt', errorEvent.id),
        label: t('aiAssistant.options.insights.project.eventError.label'),
        message: t('aiAssistant.options.insights.project.eventError.message', {
          eventId: errorEvent.id,
          eventType: errorEvent.type,
        }),
      }, t),
      priority: section === 'shared-config' && isHookEvent ? 11 : 30,
    })
  }

  // 7. 项目通知或项目账单分区专属洞察
  if (section === 'notifications') {
    for (const item of extractNotificationInsights(queryClient, { kind: 'project', projectId }, t)) {
      insights.push({ ...item, priority: Math.min(item.priority, 10) })
    }
  }
  else if (section === 'billing') {
    for (const item of extractBillingInsights(queryClient, t, { isProjectMode: true })) {
      insights.push({ ...item, priority: Math.min(item.priority, 10) })
    }
  }

  return insights
}

function extractProjectsListInsights(queryClient: QueryClient, t: TFunction): RankedInsight[] {
  const activePageItems = readFreshestQueryData<PaginatedResponse<Project>>(queryClient, ['projects', 'page'])?.items
  const fallbackItems = queryClient.getQueryData<Project[]>(['projects'])
  const visibleProjects = activePageItems ?? (Array.isArray(fallbackItems) ? fallbackItems : [])
  const failedDeleteProject = visibleProjects.find(project => project.deleteStatus === 'delete_failed')
  if (!failedDeleteProject)
    return []
  return [{
    action: buildInsightAction({
      description: t('aiAssistant.options.insights.project.deleteFailed.description'),
      icon: 'wrench',
      id: toInsightActionId('prjs-del', failedDeleteProject.id),
      label: t('aiAssistant.options.insights.project.deleteFailed.label', {
        project: truncateInline(failedDeleteProject.name || failedDeleteProject.id, 28),
      }),
      message: t('aiAssistant.options.insights.project.deleteFailed.message', {
        meta: '',
        project: failedDeleteProject.name || failedDeleteProject.id,
        projectId: failedDeleteProject.id,
      }),
    }, t),
    priority: 10,
  }]
}

function collectApplicationBuildRuns(
  queryClient: QueryClient,
  projectId: string,
  applicationId: string,
): {
  allKnownRuns: BuildRun[]
  unfilteredLatestRuns: BuildRun[]
} {
  const direct = (readFreshestQueryData<BuildRun[]>(queryClient, ['build-runs', projectId, applicationId]) ?? [])
    .filter(run => run?.projectId === projectId && run.applicationId === applicationId)

  const pageQueries = findFreshQueries(queryClient, ['build-runs-page', projectId, applicationId])
  const unfilteredPageItems: BuildRun[] = []
  const allPageItems: BuildRun[] = []

  for (const query of pageQueries) {
    const page = query.state.data as PaginatedResponse<BuildRun> | undefined
    const items = Array.isArray(page?.items)
      ? page.items.filter(item => item?.projectId === projectId && item.applicationId === applicationId)
      : []
    allPageItems.push(...items)
    const key = query.queryKey
    // 仅第 1 页且无 search / trigger / status / branch / actor 过滤条件时，才代表全局最新构建序列。
    const isUnfilteredFirstPage = key[3] === 1 && !key[5] && !key[6] && !key[7] && !key[8] && !key[9]
    if (isUnfilteredFirstPage)
      unfilteredPageItems.push(...items)
  }

  return {
    allKnownRuns: mergeBuildRunsById([...direct, ...allPageItems]),
    unfilteredLatestRuns: mergeBuildRunsById([...direct, ...unfilteredPageItems]),
  }
}

function mergeBuildRunsById(runs: BuildRun[]): BuildRun[] {
  const merged = new Map<string, BuildRun>()
  for (const item of runs) {
    if (!item?.id)
      continue
    const existing = merged.get(item.id)
    if (!existing || (!existing.aiDiagnosis && item.aiDiagnosis))
      merged.set(item.id, item)
  }
  return [...merged.values()]
}

function collectApplicationRepositoryBindings(
  queryClient: QueryClient,
  projectId: string,
  applicationId: string,
): RepositoryBinding[] {
  const appScoped = readFreshestQueryData<RepositoryBinding[]>(queryClient, ['repository-bindings', projectId, applicationId]) ?? []
  const projectAll = readFreshestQueryData<RepositoryBinding[]>(queryClient, ['repository-bindings', projectId, 'all']) ?? []
  const byId = new Map<string, RepositoryBinding>()
  for (const binding of [...appScoped, ...projectAll]) {
    if (binding?.id && binding.projectId === projectId && binding.applicationId === applicationId && !byId.has(binding.id))
      byId.set(binding.id, binding)
  }
  return [...byId.values()]
}

function collectProjectApplications(queryClient: QueryClient, projectId: string): Application[] {
  const entries = readAllFreshQueryData<Application[] | PaginatedResponse<Application>>(queryClient, ['applications', projectId])
  const byId = new Map<string, Application>()
  for (const entry of entries) {
    const items = Array.isArray(entry) ? entry : (Array.isArray(entry?.items) ? entry.items : [])
    for (const app of items) {
      if (!app?.id || app.projectId !== projectId)
        continue
      const newer = byId.get(app.id)
      if (!newer) {
        byId.set(app.id, app)
      }
      else {
        byId.set(app.id, {
          ...app,
          ...newer,
          deploymentSummary: newer.deploymentSummary ?? app.deploymentSummary,
        })
      }
    }
  }
  return [...byId.values()]
}

function collectProjectVolumes(queryClient: QueryClient, projectId: string) {
  const pages = readAllFreshQueryData<PaginatedProjectVolumes>(queryClient, ['project-volumes', projectId])
  const byId = new Map<string, PaginatedProjectVolumes['items'][number]>()
  for (const page of pages) {
    for (const item of page?.items ?? []) {
      if (item?.id && item.projectId === projectId && !byId.has(item.id))
        byId.set(item.id, item)
    }
  }
  return [...byId.values()]
}

export function collectProjectDiagnosisRecords(queryClient: QueryClient, projectId: string): ProjectAIDiagnosisRecord[] {
  const pages = readAllFreshQueryData<PaginatedResponse<ProjectAIDiagnosisRecord>>(queryClient, ['project-ai-diagnoses', projectId])
  const byId = new Map<string, ProjectAIDiagnosisRecord>()
  for (const page of pages) {
    for (const item of page?.items ?? []) {
      if (item?.id && item.projectId === projectId && !byId.has(item.id))
        byId.set(item.id, item)
    }
  }
  return [...byId.values()].sort(
    (left, right) => Date.parse(right.createdAt) - Date.parse(left.createdAt),
  )
}

function collectFirstPageProjectDiagnosisRecords(queryClient: QueryClient, projectId: string): ProjectAIDiagnosisRecord[] {
  const queries = findFreshQueries(queryClient, ['project-ai-diagnoses', projectId])
    .filter(query => query.queryKey[2] === 1 || query.queryKey[2] === undefined)
  const byId = new Map<string, ProjectAIDiagnosisRecord>()
  for (const query of queries) {
    const page = query.state.data as PaginatedResponse<ProjectAIDiagnosisRecord> | undefined
    for (const item of page?.items ?? []) {
      if (item?.id && item.projectId === projectId && !byId.has(item.id))
        byId.set(item.id, item)
    }
  }
  return [...byId.values()].sort(
    (left, right) => Date.parse(right.createdAt) - Date.parse(left.createdAt),
  )
}

export function findProjectDiagnosisRecord(
  queryClient: QueryClient,
  projectId: string,
  subjectType: ProjectAIDiagnosisRecord['subjectType'],
  subjectId: string,
): ProjectAIDiagnosisRecord | undefined {
  return collectProjectDiagnosisRecords(queryClient, projectId).find(
    record => record.subjectType === subjectType && record.subjectId === subjectId && record.status === 'succeeded',
  )
}

export function findMatchingRuntimeTargetDiagnosis(
  queryClient: QueryClient,
  projectId: string,
  target: {
    currentReleaseDeployedAt?: string
    id: string
    observationCode?: string
  },
): ProjectAIDiagnosisRecord | undefined {
  return collectProjectDiagnosisRecords(queryClient, projectId).find((record) => {
    if (record.subjectType !== 'runtime_incident' || record.deploymentTargetId !== target.id || record.status !== 'succeeded')
      return false
    if (record.autoHealStatus === 'succeeded' && !record.circuitBreakerTripped)
      return false
    if (!isWithinWindow(record.createdAt, FRESH_RUNTIME_DIAGNOSIS_WINDOW_MS))
      return false
    if (target.currentReleaseDeployedAt) {
      const recordTime = Date.parse(record.createdAt)
      const releaseTime = Date.parse(target.currentReleaseDeployedAt)
      if (Number.isFinite(recordTime) && Number.isFinite(releaseTime) && recordTime < releaseTime)
        return false
    }
    if (target.observationCode && record.triggerCode && !runtimeObservationMatchesTrigger(target.observationCode, record.triggerCode))
      return false
    return true
  })
}

function runtimeObservationMatchesTrigger(observationCode: string, triggerCode: string): boolean {
  if (observationCode === triggerCode)
    return true
  const normalize = (code: string) => code.replace(/^runtime\.(?:pod_|workload_)?/, '')
  return normalize(observationCode) === normalize(triggerCode)
}

export function isWithinWindow(isoTimestamp: string, maxAgeMs: number): boolean {
  const parsed = Date.parse(isoTimestamp)
  if (!Number.isFinite(parsed))
    return false
  return Date.now() - parsed <= maxAgeMs
}

function findAbnormalDeploymentTarget(
  runtimeApp: Application | undefined,
  targets: DeploymentTarget[],
  preferredTargetId: string,
): {
  currentReleaseDeployedAt?: string
  desiredReplicas: number
  id: string
  label: string
  observationCode?: string
  readyReplicas: number
  stage: string
  status: string
} | null {
  const targetById = new Map(targets.map(target => [target.id, target]))
  const summaryTargets = runtimeApp?.deploymentSummary?.targets ?? []

  const candidates: Array<{
    currentReleaseDeployedAt?: string
    desiredReplicas: number
    id: string
    label: string
    observationCode?: string
    readyReplicas: number
    stage: string
    status: string
  }> = []

  for (const summary of summaryTargets) {
    if (!summary.enabled || !summary.deployed)
      continue
    if (summary.status === 'degraded' || summary.status === 'unavailable') {
      const fullTarget = targetById.get(summary.id)
      candidates.push({
        currentReleaseDeployedAt: summary.currentRelease?.deployedAt,
        desiredReplicas: summary.desiredReplicas,
        id: summary.id,
        label: fullTarget?.name?.trim() || summary.stage || summary.id,
        observationCode: summary.observationCode || fullTarget?.observationCode,
        readyReplicas: summary.readyReplicas,
        stage: summary.stage,
        status: summary.status,
      })
    }
  }

  for (const target of targets) {
    if (candidates.some(item => item.id === target.id))
      continue
    if (target.deleteStatus === 'delete_failed') {
      candidates.push({
        desiredReplicas: target.desiredReplicas,
        id: target.id,
        label: target.name?.trim() || target.stage || target.id,
        observationCode: target.deleteCode || target.observationCode,
        readyReplicas: target.readyReplicas,
        stage: target.stage,
        status: 'delete_failed',
      })
      continue
    }
    if (!target.enabled)
      continue
    if (target.status === 'degraded' || target.status === 'unavailable') {
      candidates.push({
        desiredReplicas: target.desiredReplicas,
        id: target.id,
        label: target.name?.trim() || target.stage || target.id,
        observationCode: target.observationCode,
        readyReplicas: target.readyReplicas,
        stage: target.stage,
        status: target.status,
      })
    }
  }

  if (candidates.length === 0)
    return null
  if (preferredTargetId) {
    const preferred = candidates.find(item => item.id === preferredTargetId)
    if (preferred)
      return preferred
  }
  return candidates[0] ?? null
}

function isFailedBuildRun(run: BuildRun): boolean {
  if (run.status !== 'failed' && run.status !== 'timeout')
    return false
  return run.failureCode !== 'canceled_by_user' && run.failureCode !== 'superseded'
}

function isActionableFailedRelease(release: Release): boolean {
  if (release.status !== 'failed')
    return false
  return release.failureCode !== 'canceled_by_user' && release.failureCode !== 'superseded'
}

function latestBuildsGroupedByScope(runs: BuildRun[]): Map<string, BuildRun> {
  const map = new Map<string, BuildRun>()
  for (const run of runs) {
    const key = run.deploymentTargetId || run.applicationId || run.id
    const current = map.get(key)
    if (!current || Date.parse(run.createdAt) > Date.parse(current.createdAt))
      map.set(key, run)
  }
  return map
}

function latestReleasesGroupedByTarget(releases: Release[]): Map<string, Release> {
  const map = new Map<string, Release>()
  for (const release of releases) {
    const key = release.deploymentTargetId || release.id
    const current = map.get(key)
    if (!current || Date.parse(release.createdAt) > Date.parse(current.createdAt))
      map.set(key, release)
  }
  return map
}

function selectMostRelevantFailedRelease(byTarget: Map<string, Release>, preferredTargetId: string): Release | undefined {
  if (preferredTargetId) {
    const preferred = byTarget.get(preferredTargetId)
    if (preferred && isActionableFailedRelease(preferred))
      return preferred
  }
  const failed = [...byTarget.values()].filter(isActionableFailedRelease)
  return latestItemByDate(failed, item => item.createdAt)
}

function latestItemByDate<T>(items: readonly T[], readDate: (item: T) => string): T | undefined {
  let latest: T | undefined
  let latestTime = Number.NEGATIVE_INFINITY
  for (const item of items) {
    const timestamp = Date.parse(readDate(item))
    const comparable = Number.isFinite(timestamp) ? timestamp : 0
    if (!latest || comparable > latestTime) {
      latest = item
      latestTime = comparable
    }
  }
  return latest
}

function localizeWorkflowFailureCode(code: string, t: TFunction): string {
  switch (code) {
    case 'timeout': return t('aiAssistant.cards.liveProgress.failureCodes.timeout')
    case 'queue_timeout': return t('aiAssistant.cards.liveProgress.failureCodes.queue_timeout')
    case 'dispatch_failed': return t('aiAssistant.cards.liveProgress.failureCodes.dispatch_failed')
    case 'project_unavailable': return t('aiAssistant.cards.liveProgress.failureCodes.project_unavailable')
    case 'application_unavailable': return t('aiAssistant.cards.liveProgress.failureCodes.application_unavailable')
    case 'deployment_target_unavailable': return t('aiAssistant.cards.liveProgress.failureCodes.deployment_target_unavailable')
    case 'cluster_unavailable': return t('aiAssistant.cards.liveProgress.failureCodes.cluster_unavailable')
    case 'capacity_check_failed': return t('aiAssistant.cards.liveProgress.failureCodes.capacity_check_failed')
    case 'namespace_failed': return t('aiAssistant.cards.liveProgress.failureCodes.namespace_failed')
    case 'service_binding_failed': return t('aiAssistant.cards.liveProgress.failureCodes.service_binding_failed')
    case 'preflight_failed': return t('aiAssistant.cards.liveProgress.failureCodes.preflight_failed')
    case 'volume_not_ready': return t('aiAssistant.cards.liveProgress.failureCodes.volume_not_ready')
    case 'runtime_config_failed': return t('aiAssistant.cards.liveProgress.failureCodes.runtime_config_failed')
    case 'task_resolve_failed': return t('aiAssistant.cards.liveProgress.failureCodes.task_resolve_failed')
    case 'pre_hook_failed': return t('aiAssistant.cards.liveProgress.failureCodes.pre_hook_failed')
    case 'dependencies_failed': return t('aiAssistant.cards.liveProgress.failureCodes.dependencies_failed')
    case 'job_start_failed': return t('aiAssistant.cards.liveProgress.failureCodes.job_start_failed')
    case 'job_failed': return t('aiAssistant.cards.liveProgress.failureCodes.job_failed')
    case 'apply_failed': return t('aiAssistant.cards.liveProgress.failureCodes.apply_failed')
    case 'rollout_failed': return t('aiAssistant.cards.liveProgress.failureCodes.rollout_failed')
    case 'rollout_timeout': return t('aiAssistant.cards.liveProgress.failureCodes.rollout_timeout')
    case 'volume_mount_failed': return t('aiAssistant.cards.liveProgress.failureCodes.volume_mount_failed')
    case 'post_hook_failed': return t('aiAssistant.cards.liveProgress.failureCodes.post_hook_failed')
    case 'observation_failed': return t('aiAssistant.cards.liveProgress.failureCodes.observation_failed')
    case 'internal_error': return t('aiAssistant.cards.liveProgress.failureCodes.internal_error')
    default: return code
  }
}

export function formatInsightDescription(
  diagnosis: DiagnosisLike | undefined,
  fallbackDescription: string,
  t: TFunction,
): string {
  if (diagnosis?.status === 'succeeded' && diagnosis.rootCauseSummary?.trim()) {
    return clampDescription(t('aiAssistant.options.insights.aiContext.diagnosedBadge', {
      summary: truncateInline(diagnosis.rootCauseSummary, MAX_INLINE_SUMMARY_LENGTH),
    }))
  }
  return clampDescription(fallbackDescription)
}

export function appendAIDiagnosisContext(
  baseMessage: string,
  diagnosis: DiagnosisLike | undefined,
  t: TFunction,
): string {
  if (!diagnosis || diagnosis.status !== 'succeeded' || !diagnosis.rootCauseSummary?.trim())
    return clampMessage(baseMessage, t)

  const lines: string[] = [
    baseMessage.trim(),
    '',
    t('aiAssistant.options.insights.aiContext.header'),
  ]
  const code = (diagnosis.failureCode ?? diagnosis.triggerCode ?? '').trim()
  if (code) {
    lines.push(t('aiAssistant.options.insights.aiContext.failureCode', { code }))
  }
  lines.push(t('aiAssistant.options.insights.aiContext.rootCause', {
    summary: truncateInline(diagnosis.rootCauseSummary, MAX_ROOT_CAUSE_LENGTH),
  }))

  const suggestions = (diagnosis.suggestions ?? [])
    .map(item => truncateInline(item, 140))
    .filter(Boolean)
    .slice(0, 3)
  if (suggestions.length > 0) {
    lines.push(t('aiAssistant.options.insights.aiContext.suggestions', {
      items: suggestions.join('; '),
    }))
  }

  if (diagnosis.proposedAction?.toolName) {
    lines.push(t('aiAssistant.options.insights.aiContext.proposedAction', {
      summary: truncateInline(diagnosis.proposedAction.summary || diagnosis.proposedAction.toolName, 160),
      tool: diagnosis.proposedAction.toolName,
    }))
    const safeArgs = sanitizeProposedArguments(diagnosis.proposedAction.arguments)
    if (safeArgs) {
      lines.push(t('aiAssistant.options.insights.aiContext.proposedArgs', { args: safeArgs }))
    }
  }

  lines.push(t('aiAssistant.options.insights.aiContext.instruction'))
  return clampMessage(lines.join('\n'), t)
}

function sanitizeProposedArguments(rawArgs: Record<string, unknown> | undefined): string {
  if (!rawArgs || typeof rawArgs !== 'object')
    return ''
  const pairs: string[] = []
  for (const [key, value] of Object.entries(rawArgs)) {
    if (key === 'autoScaling' && value && typeof value === 'object' && !Array.isArray(value)) {
      const record = value as Record<string, unknown>
      for (const subKey of SAFE_AUTOSCALING_SUBKEYS) {
        const subVal = record[subKey]
        if (typeof subVal === 'number' || typeof subVal === 'boolean')
          pairs.push(`autoScaling.${subKey}=${String(subVal)}`)
      }
      continue
    }
    if (!SAFE_PROPOSED_ARG_KEYS.has(key))
      continue
    if (typeof value === 'string' && value.trim()) {
      pairs.push(`${key}=${truncateInline(value, 64)}`)
    }
    else if (typeof value === 'number' || typeof value === 'boolean') {
      pairs.push(`${key}=${String(value)}`)
    }
  }
  return pairs.join(', ')
}

export function buildInsightAction(
  spec: {
    description: string
    icon: AIOptionIconName
    id: string
    label: string
    message: string
  },
  t: TFunction,
): AIUIAction {
  return {
    version: 1,
    id: spec.id,
    repeatable: false,
    type: 'send_message',
    label: clampLabel(spec.label, t),
    description: clampDescription(spec.description),
    tone: 'danger',
    visual: { type: 'icon', value: spec.icon },
    payload: { message: clampMessage(spec.message, t) },
  }
}

export function toInsightActionId(prefix: string, rawId?: string): string {
  const cleanPrefix = prefix.replace(/[^\w-]/g, '').slice(0, 16) || 'insight'
  const cleanRaw = (rawId ?? '').replace(/[^\w-]/g, '')
  if (!cleanRaw)
    return `ins-${cleanPrefix}`.slice(0, MAX_ACTION_ID_LENGTH)
  const budget = MAX_ACTION_ID_LENGTH - cleanPrefix.length - 5
  const suffix = cleanRaw.length <= budget ? cleanRaw : cleanRaw.slice(-Math.max(6, budget))
  return `ins-${cleanPrefix}-${suffix}`.slice(0, MAX_ACTION_ID_LENGTH)
}

export function findFreshQueries(queryClient: QueryClient, queryKey: readonly unknown[]): Query[] {
  return queryClient
    .getQueryCache()
    .findAll({ queryKey })
    .filter(query => query.state.status === 'success' && !query.state.error && query.state.data !== undefined)
    .sort((left, right) => {
      const leftActive = left.isActive() ? 1 : 0
      const rightActive = right.isActive() ? 1 : 0
      if (leftActive !== rightActive)
        return rightActive - leftActive
      const leftObserved = left.getObserversCount() > 0 ? 1 : 0
      const rightObserved = right.getObserversCount() > 0 ? 1 : 0
      if (leftObserved !== rightObserved)
        return rightObserved - leftObserved
      const leftValid = left.state.isInvalidated ? 0 : 1
      const rightValid = right.state.isInvalidated ? 0 : 1
      if (leftValid !== rightValid)
        return rightValid - leftValid
      return right.state.dataUpdatedAt - left.state.dataUpdatedAt
    })
}

export function readFreshestQueryData<T>(queryClient: QueryClient, queryKey: readonly unknown[]): T | undefined {
  return findFreshQueries(queryClient, queryKey)[0]?.state.data as T | undefined
}

function readAllFreshQueryData<T>(queryClient: QueryClient, queryKey: readonly unknown[]): T[] {
  return findFreshQueries(queryClient, queryKey).map(query => query.state.data as T)
}

function decodeSafeSegment(value: string): string {
  try {
    return decodeURIComponent(value)
  }
  catch {
    return value
  }
}

export function sliceUtf16Safe(value: string, maxUnits: number): string {
  if (maxUnits <= 0)
    return ''
  if (value.length <= maxUnits)
    return value
  let end = maxUnits
  const lastCode = value.charCodeAt(end - 1)
  if (lastCode >= 0xD800 && lastCode <= 0xDBFF)
    end -= 1
  return value.slice(0, end)
}

export function truncateInline(value: string, maxLength: number): string {
  const normalized = value.replace(/\s+/g, ' ').trim()
  if (normalized.length <= maxLength)
    return normalized
  const head = sliceUtf16Safe(normalized, Math.max(1, maxLength - 1)).trimEnd()
  return head ? `${head}…` : ''
}

function clampLabel(value: string, t: TFunction): string {
  return truncateInline(value, MAX_LABEL_LENGTH) || truncateInline(t('aiAssistant.options.presets.general.diagnose.label'), MAX_LABEL_LENGTH)
}

function clampDescription(value: string): string {
  return truncateInline(value, MAX_DESCRIPTION_LENGTH)
}

function clampMessage(value: string, t: TFunction): string {
  const trimmed = value.trim()
  if (!trimmed)
    return truncateInline(t('aiAssistant.options.presets.general.diagnose.message'), MAX_MESSAGE_LENGTH)
  if (trimmed.length <= MAX_MESSAGE_LENGTH)
    return trimmed
  return `${sliceUtf16Safe(trimmed, MAX_MESSAGE_LENGTH - 1).trimEnd()}…`
}
