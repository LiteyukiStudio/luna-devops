import type { QueryClient } from '@tanstack/react-query'
import type { TFunction } from 'i18next'
import type { DiagnosisLike, RankedInsight } from './page-insights'
import type { AIAssistantWorkspaceLocation } from './runtime-context'
import type {
  Application,
  DashboardActivity,
  DashboardOverview,
  DashboardProjectShortcut,
  InboxMessage,
  PaginatedResponse,
  PlatformEvent,
} from '@/api'
import { stripInlineMarkdown } from '@/components/common/inbox/message-format'
import {
  appendAIDiagnosisContext,
  buildInsightAction,
  collectProjectDiagnosisRecords,
  findFreshQueries,
  findMatchingRuntimeTargetDiagnosis,
  findProjectDiagnosisRecord,
  formatInsightDescription,
  FRESH_RUNTIME_DIAGNOSIS_WINDOW_MS,
  isWithinWindow,
  readFreshestQueryData,
  toInsightActionId,
  truncateInline,
} from './page-insights'

const FRESH_INBOX_SELF_HEAL_WINDOW_MS = 48 * 60 * 60 * 1000
const RECENT_DASHBOARD_APP_LIMIT = 10

export function extractDashboardInsights(
  queryClient: QueryClient,
  t: TFunction,
  options: { isPlatformAdmin?: boolean } = {},
): RankedInsight[] {
  const overview = readFreshestQueryData<DashboardOverview>(queryClient, ['dashboard'])
  if (!overview)
    return []

  const insights: RankedInsight[] = []
  const coveredAppIds = new Set<string>()

  // 1. 顶部待处理告警（最多取前 2 条最紧急项）
  for (const [index, item] of (overview.attention ?? []).slice(0, 2).entries()) {
    const latest = item.latest
    if (!latest?.id)
      continue
    if (latest.application?.id)
      coveredAppIds.add(latest.application.id)

    const subject = [
      latest.project?.name,
      latest.application?.name,
      latest.deploymentTarget?.name,
    ].filter(Boolean).join(' / ')
    const metaParts = [
      latest.project?.id ? `projectId=${latest.project.id}` : '',
      latest.application?.id ? `applicationId=${latest.application.id}` : '',
      latest.deploymentTarget?.id ? `deploymentTargetId=${latest.deploymentTarget.id}` : '',
      latest.resourceType ? `resourceType=${latest.resourceType}` : '',
      latest.resourceId ? `resourceId=${latest.resourceId}` : '',
      item.severity ? `severity=${item.severity}` : '',
      item.occurrences > 1 ? `occurrences=${item.occurrences}` : '',
    ].filter(Boolean)

    const diagnosis = resolveDashboardActivityDiagnosis(queryClient, latest)
    const baseMessage = t('aiAssistant.options.insights.dashboard.attentionItem.message', {
      eventId: latest.id,
      meta: metaParts.length > 0 ? `, ${metaParts.join(', ')}` : '',
      type: latest.type,
    })

    insights.push({
      action: buildInsightAction({
        description: formatInsightDescription(
          diagnosis,
          t('aiAssistant.options.insights.dashboard.attentionItem.description', {
            count: Math.max(1, item.occurrences || 1),
          }),
          t,
        ),
        icon: 'wrench',
        id: toInsightActionId('dash-att', latest.id),
        label: subject
          ? t('aiAssistant.options.insights.dashboard.attentionItem.label', { subject: truncateInline(subject, 28) })
          : t('aiAssistant.options.insights.dashboard.attentionItem.labelGeneric', { type: truncateInline(latest.type, 28) }),
        message: appendAIDiagnosisContext(baseMessage, diagnosis, t),
      }, t),
      priority: (item.severity === 'error' || latest.status === 'failed' ? 8 : 12) + index,
    })
  }

  // 2. 首页常用项目下的实时异常应用（按 DashboardPage 最近应用排序规则对齐，排除 deleting/deleted 与已覆盖应用）
  const recentRows = collectDashboardRecentApplicationRows(queryClient, overview)
  const abnormalRow = recentRows.find(({ application }) =>
    !coveredAppIds.has(application.id)
    && (
      application.deleteStatus === 'delete_failed'
      || application.deploymentSummary?.status === 'degraded'
      || application.deploymentSummary?.status === 'unavailable'
    ),
  )
  if (abnormalRow) {
    const { application: abnormalApp, project } = abnormalRow
    coveredAppIds.add(abnormalApp.id)
    const status = abnormalApp.deleteStatus === 'delete_failed'
      ? 'delete_failed'
      : (abnormalApp.deploymentSummary?.status ?? 'degraded')
    const abnormalTarget = abnormalApp.deploymentSummary?.targets.find(
      target => target.enabled && (target.status === 'degraded' || target.status === 'unavailable'),
    )
    const metaParts = [
      `status=${status}`,
      abnormalTarget?.id ? `deploymentTargetId=${abnormalTarget.id}` : '',
      abnormalTarget?.observationCode ? `observationCode=${abnormalTarget.observationCode}` : '',
    ].filter(Boolean)

    insights.push({
      action: buildInsightAction({
        description: t('aiAssistant.options.insights.dashboard.appAbnormal.description'),
        icon: 'activity',
        id: toInsightActionId('dash-app', abnormalApp.id),
        label: t('aiAssistant.options.insights.dashboard.appAbnormal.label', {
          app: truncateInline(abnormalApp.name || abnormalApp.identifier, 28),
        }),
        message: t('aiAssistant.options.insights.dashboard.appAbnormal.message', {
          app: abnormalApp.name || abnormalApp.identifier,
          appId: abnormalApp.id,
          meta: metaParts.length > 0 ? `, ${metaParts.join(', ')}` : '',
          project: project.name || project.identifier,
          projectId: project.id,
        }),
      }, t),
      priority: 18,
    })
  }

  // 3. 平台基础设施就绪检查（仅平台管理员可见，且 UI 文案使用本地化状态名）
  if (options.isPlatformAdmin) {
    const clusters = overview.readiness?.clusters
    if (clusters && clusters.status && clusters.status !== 'ready') {
      const localizedStatus = localizeReadinessStatus(clusters.status, t)
      const meta = clusters.status === 'unavailable' || clusters.status === 'not-configured'
        ? ''
        : ` (available=${clusters.available}/${clusters.total})`
      insights.push({
        action: buildInsightAction({
          description: t('aiAssistant.options.insights.dashboard.clustersUnready.description', { status: localizedStatus }),
          icon: 'cloud',
          id: toInsightActionId('dash-clusters'),
          label: t('aiAssistant.options.insights.dashboard.clustersUnready.label'),
          message: t('aiAssistant.options.insights.dashboard.clustersUnready.message', {
            meta,
            status: clusters.status,
          }),
        }, t),
        priority: 24,
      })
    }

    const registries = overview.readiness?.registries
    if (registries && registries.status && registries.status !== 'ready') {
      const localizedStatus = localizeReadinessStatus(registries.status, t)
      const meta = registries.status === 'unavailable' || registries.status === 'not-configured'
        ? ''
        : ` (available=${registries.available}/${registries.total})`
      insights.push({
        action: buildInsightAction({
          description: t('aiAssistant.options.insights.dashboard.registriesUnready.description', { status: localizedStatus }),
          icon: 'package',
          id: toInsightActionId('dash-regs'),
          label: t('aiAssistant.options.insights.dashboard.registriesUnready.label'),
          message: t('aiAssistant.options.insights.dashboard.registriesUnready.message', {
            meta,
            status: registries.status,
          }),
        }, t),
        priority: 26,
      })
    }
  }

  return insights
}

export function extractInboxInsights(
  queryClient: QueryClient,
  location: Pick<AIAssistantWorkspaceLocation, 'search'>,
  t: TFunction,
): RankedInsight[] {
  const searchParams = new URLSearchParams(location.search)
  const selectedMessageId = searchParams.get('message')?.trim() ?? ''

  const detailQueryState = selectedMessageId
    ? queryClient.getQueryState(['inbox', 'detail', selectedMessageId])
    : undefined
  const detailErrored = detailQueryState?.status === 'error'
  const detailData = selectedMessageId && !detailErrored
    ? readFreshestQueryData<InboxMessage>(queryClient, ['inbox', 'detail', selectedMessageId])
    : undefined
  const selectedDetail = detailData?.id === selectedMessageId ? detailData : undefined

  const listItems = collectFreshInboxListMessages(queryClient)

  const candidates: Array<{ isSelected: boolean, message: InboxMessage }> = []
  const seenIds = new Set<string>()
  if (selectedDetail) {
    seenIds.add(selectedDetail.id)
    candidates.push({ isSelected: true, message: selectedDetail })
  }
  else if (selectedMessageId && !detailErrored) {
    const fromList = listItems.find(item => item.id === selectedMessageId)
    if (fromList) {
      seenIds.add(fromList.id)
      candidates.push({ isSelected: true, message: fromList })
    }
  }
  for (const item of listItems) {
    if (item?.id && !seenIds.has(item.id)) {
      seenIds.add(item.id)
      candidates.push({ isSelected: false, message: item })
    }
  }

  const insights: RankedInsight[] = []
  let genericUnreadAlertCount = 0

  for (const { isSelected, message } of candidates) {
    if (isExpiredIso(message.expiresAt))
      continue

    const actionReq = message.actionRequest
    // 已完成、处理中、已拒绝、已取消或已过期的动作请求不再提示为待处理故障
    if (
      actionReq
      && (
        actionReq.status === 'completed'
        || actionReq.status === 'processing'
        || actionReq.status === 'rejected'
        || actionReq.status === 'cancelled'
        || actionReq.status === 'expired'
        || (actionReq.status === 'pending' && isExpiredIso(actionReq.expiresAt))
      )
    ) {
      continue
    }

    const isSelfHeal = actionReq?.type === 'runtime.self_heal'
    const circuitBroken = message.params?.aiCircuitBreakerTripped === true
    const diagnosis = extractInboxMessageDiagnosis(message)
    const subject = extractInboxMessageSubject(message)
    const deepLinkAppId = extractApplicationIdFromDeepLink(message.deepLink)
    const effectiveAppId = actionReq?.proposal?.applicationId || deepLinkAppId

    const commonMeta = [
      message.projectId ? `projectId=${message.projectId}` : '',
      effectiveAppId ? `applicationId=${effectiveAppId}` : '',
      actionReq?.proposal?.deploymentTargetId ? `deploymentTargetId=${actionReq.proposal.deploymentTargetId}` : '',
      message.resourceType ? `resourceType=${message.resourceType}` : '',
      message.resourceId ? `resourceId=${message.resourceId}` : '',
    ].filter(Boolean)
    const metaSuffix = commonMeta.length > 0 ? `, ${commonMeta.join(', ')}` : ''

    // 1. 触发连续自愈熔断的通知（已选中，或未读且在新鲜时间窗内）
    if (circuitBroken && (isSelected || (!message.readAt && isWithinWindow(message.createdAt, FRESH_INBOX_SELF_HEAL_WINDOW_MS)))) {
      const baseMessage = t('aiAssistant.options.insights.inbox.selfHealCircuitBroken.message', {
        messageId: message.id,
        meta: metaSuffix,
      })
      insights.push({
        action: buildInsightAction({
          description: formatInsightDescription(
            diagnosis,
            t('aiAssistant.options.insights.inbox.selfHealCircuitBroken.description'),
            t,
          ),
          icon: 'wrench',
          id: toInsightActionId('inb-cb', message.id),
          label: subject
            ? t('aiAssistant.options.insights.inbox.selfHealCircuitBroken.labelSubject', { subject: truncateInline(subject, 24) })
            : t('aiAssistant.options.insights.inbox.selfHealCircuitBroken.label'),
          message: appendAIDiagnosisContext(baseMessage, diagnosis, t),
        }, t),
        priority: isSelected ? 5 : 9,
      })
      continue
    }

    // 2. 待决策的运行时自愈提案
    if (isSelfHeal && actionReq?.status === 'pending') {
      const baseMessage = t('aiAssistant.options.insights.inbox.selfHealPending.message', {
        messageId: message.id,
        meta: metaSuffix,
        requestId: actionReq.id,
      })
      insights.push({
        action: buildInsightAction({
          description: formatInsightDescription(
            diagnosis,
            t('aiAssistant.options.insights.inbox.selfHealPending.description'),
            t,
          ),
          icon: 'wrench',
          id: toInsightActionId('inb-sh', actionReq.id),
          label: subject
            ? t('aiAssistant.options.insights.inbox.selfHealPending.labelSubject', { subject: truncateInline(subject, 24) })
            : t('aiAssistant.options.insights.inbox.selfHealPending.label'),
          message: appendAIDiagnosisContext(baseMessage, diagnosis, t),
        }, t),
        priority: isSelected ? 6 : 10,
      })
      continue
    }

    // 3. 其他待决策的审批请求（如计费归属转移等）
    if (actionReq && actionReq.status === 'pending') {
      insights.push({
        action: buildInsightAction({
          description: t('aiAssistant.options.insights.inbox.actionPending.description'),
          icon: 'list-checks',
          id: toInsightActionId('inb-act', actionReq.id),
          label: subject
            ? t('aiAssistant.options.insights.inbox.actionPending.labelSubject', { subject: truncateInline(subject, 24) })
            : t('aiAssistant.options.insights.inbox.actionPending.label'),
          message: t('aiAssistant.options.insights.inbox.actionPending.message', {
            messageId: message.id,
            meta: metaSuffix,
            requestId: actionReq.id,
            requestType: actionReq.type,
          }),
        }, t),
        priority: isSelected ? 7 : 15,
      })
      continue
    }

    // 4. 未读（或当前抽屉正在查看）的真实交付/运行时故障告警（非选中态最多保留 1 条，防止多条相似通知刷屏）
    if ((isSelected || !message.readAt) && isFailureInboxMessage(message)) {
      if (!isSelected && genericUnreadAlertCount >= 1)
        continue
      if (!isSelected)
        genericUnreadAlertCount += 1

      const baseMessage = t('aiAssistant.options.insights.inbox.unreadHighPriority.message', {
        messageId: message.id,
        meta: metaSuffix,
        type: message.type,
      })
      insights.push({
        action: buildInsightAction({
          description: formatInsightDescription(
            diagnosis,
            t('aiAssistant.options.insights.inbox.unreadHighPriority.description'),
            t,
          ),
          icon: 'activity',
          id: toInsightActionId('inb-err', message.id),
          label: subject
            ? t('aiAssistant.options.insights.inbox.unreadHighPriority.labelSubject', { subject: truncateInline(subject, 24) })
            : t('aiAssistant.options.insights.inbox.unreadHighPriority.label'),
          message: appendAIDiagnosisContext(baseMessage, diagnosis, t),
        }, t),
        priority: isSelected ? 8 : 20,
      })
    }
  }

  return insights
}

export function extractEventsInsights(
  queryClient: QueryClient,
  location: Pick<AIAssistantWorkspaceLocation, 'search'>,
  t: TFunction,
): RankedInsight[] {
  const selectedEventId = new URLSearchParams(location.search).get('eventId')?.trim() ?? ''
  const pageData = readFreshestQueryData<PaginatedResponse<PlatformEvent>>(queryClient, ['platform-events'])
  const listItems = pageData?.items ?? []

  const detailQueryState = selectedEventId
    ? queryClient.getQueryState(['platform-event', selectedEventId])
    : undefined
  const detailErrored = detailQueryState?.status === 'error'
  const rawSelected = selectedEventId && !detailErrored
    ? readFreshestQueryData<PlatformEvent>(queryClient, ['platform-event', selectedEventId])
    : undefined
  const selectedEvent = (rawSelected?.id === selectedEventId ? rawSelected : undefined)
    ?? (selectedEventId && !detailErrored ? listItems.find(item => item.id === selectedEventId) : undefined)

  const insights: RankedInsight[] = []

  // 1. 当前抽屉选中的异常事件（优先结合项目诊断记录或事件自带 detail.aiDiagnosis）
  if (selectedEvent && isAbnormalPlatformEvent(selectedEvent)) {
    const diagnosis = resolvePlatformEventDiagnosis(queryClient, selectedEvent)
    const metaParts = [
      selectedEvent.projectId ? `projectId=${selectedEvent.projectId}` : '',
      selectedEvent.applicationId ? `applicationId=${selectedEvent.applicationId}` : '',
      selectedEvent.deploymentTargetId ? `deploymentTargetId=${selectedEvent.deploymentTargetId}` : '',
      selectedEvent.resourceType ? `resourceType=${selectedEvent.resourceType}` : '',
      selectedEvent.resourceId ? `resourceId=${selectedEvent.resourceId}` : '',
    ].filter(Boolean)
    const baseMessage = t('aiAssistant.options.insights.events.selectedAbnormal.message', {
      eventId: selectedEvent.id,
      eventType: selectedEvent.type,
      meta: metaParts.length > 0 ? `, ${metaParts.join(', ')}` : '',
      severity: selectedEvent.severity,
      status: selectedEvent.status,
    })

    insights.push({
      action: buildInsightAction({
        description: formatInsightDescription(
          diagnosis,
          t('aiAssistant.options.insights.events.selectedAbnormal.description'),
          t,
        ),
        icon: 'wrench',
        id: toInsightActionId('evt-sel', selectedEvent.id),
        label: t('aiAssistant.options.insights.events.selectedAbnormal.label', {
          eventType: truncateInline(selectedEvent.type, 28),
        }),
        message: appendAIDiagnosisContext(baseMessage, diagnosis, t),
      }, t),
      priority: 5,
    })
  }

  // 2. 当前页错误/失败事件聚合洞察（排除已单独置顶的选中事件）
  const errorItems = listItems.filter(event =>
    event?.id !== selectedEvent?.id && (event.severity === 'error' || event.status === 'failed'),
  )
  const latestError = errorItems[0]
  if (latestError) {
    const metaParts = [
      latestError.projectId ? `latestProjectId=${latestError.projectId}` : '',
      latestError.applicationId ? `latestApplicationId=${latestError.applicationId}` : '',
      latestError.resourceId ? `latestResourceId=${latestError.resourceId}` : '',
    ].filter(Boolean)
    insights.push({
      action: buildInsightAction({
        description: t('aiAssistant.options.insights.events.listErrors.description', {
          eventType: truncateInline(latestError.type, 36),
        }),
        icon: 'activity',
        id: toInsightActionId('evt-list', latestError.id),
        label: t('aiAssistant.options.insights.events.listErrors.label', {
          count: errorItems.length,
        }),
        message: t('aiAssistant.options.insights.events.listErrors.message', {
          count: errorItems.length,
          eventId: latestError.id,
          eventType: latestError.type,
          meta: metaParts.length > 0 ? `, ${metaParts.join(', ')}` : '',
        }),
      }, t),
      priority: 14,
    })
  }

  return insights
}

function collectDashboardRecentApplicationRows(
  queryClient: QueryClient,
  overview: DashboardOverview,
): Array<{ application: Application, project: DashboardProjectShortcut }> {
  const latestActivityByApp = new Map<string, DashboardActivity>()
  for (const activity of overview.applicationActivities ?? []) {
    const appId = activity.application?.id
    if (appId && !latestActivityByApp.has(appId))
      latestActivityByApp.set(appId, activity)
  }

  const recentProjects = (overview.projects ?? []).slice(0, 6)
  const rows: Array<{ application: Application, order: number, project: DashboardProjectShortcut }> = []
  let order = 0
  for (const project of recentProjects) {
    const page = readFreshestQueryData<PaginatedResponse<Application>>(queryClient, ['dashboard-applications', project.id])
    for (const app of page?.items ?? []) {
      if (app.projectId !== project.id || app.deleteStatus === 'deleting' || app.deleteStatus === 'deleted')
        continue
      rows.push({ application: app, order: order++, project })
    }
  }

  return rows
    .sort((left, right) => {
      const leftTime = latestActivityByApp.get(left.application.id)?.occurredAt ?? ''
      const rightTime = latestActivityByApp.get(right.application.id)?.occurredAt ?? ''
      if (leftTime !== rightTime)
        return rightTime.localeCompare(leftTime)
      return left.order - right.order
    })
    .slice(0, RECENT_DASHBOARD_APP_LIMIT)
    .map(({ application, project }) => ({ application, project }))
}

function collectFreshInboxListMessages(queryClient: QueryClient): InboxMessage[] {
  const queries = findFreshQueries(queryClient, ['inbox', 'list'])
    .filter(query => !query.state.isInvalidated)
  if (queries.length === 0)
    return []

  // 若当前有活跃挂载的 InboxPage 列表查询（如正在查看第 2 页或特定筛选），优先取活跃查询并合并未失效的第 1 页以防顶栏小窗(pageSize=10)截断。
  const hasActiveList = queries.some(query => query.getObserversCount() > 0)
  const eligibleQueries = queries.filter(query =>
    hasActiveList
      ? (query.getObserversCount() > 0 || query.queryKey[3] === 1)
      : query.queryKey[3] === 1,
  )
  const byId = new Map<string, InboxMessage>()
  for (const query of eligibleQueries) {
    const page = query.state.data as PaginatedResponse<InboxMessage> | undefined
    for (const item of page?.items ?? []) {
      if (item?.id && !byId.has(item.id))
        byId.set(item.id, item)
    }
  }
  return [...byId.values()]
}

function extractInboxMessageDiagnosis(message: InboxMessage): DiagnosisLike | undefined {
  const params = message.params ?? {}
  const rawRootCause = typeof params.aiRootCauseSummary === 'string' ? params.aiRootCauseSummary.trim() : ''
  const rootCause = rawRootCause ? stripInlineMarkdown(rawRootCause) : ''
  const suggestions = Array.isArray(params.aiSuggestions)
    ? [...new Set(params.aiSuggestions
        .filter((item): item is string => typeof item === 'string' && item.trim().length > 0)
        .map(item => stripInlineMarkdown(item)))]
    : []
  const actionReq = message.actionRequest
  const canAttachProposal = actionReq?.type === 'runtime.self_heal'
    && (actionReq.status === 'pending' || actionReq.status === 'failed')
  const proposal = canAttachProposal ? actionReq?.proposal : undefined
  const triggerCode = typeof params.failureCode === 'string' && params.failureCode.trim()
    ? params.failureCode.trim()
    : typeof params.triggerCode === 'string' && params.triggerCode.trim()
      ? params.triggerCode.trim()
      : message.type

  const effectiveSummary = rootCause || (proposal?.expectedSummary ? stripInlineMarkdown(proposal.expectedSummary.trim()) : '')
  if (!effectiveSummary)
    return undefined

  return {
    failureCode: triggerCode,
    proposedAction: proposal?.toolName
      ? {
          arguments: proposal.arguments ?? {},
          summary: stripInlineMarkdown(proposal.expectedSummary || proposal.toolName),
          toolName: proposal.toolName,
        }
      : undefined,
    rootCauseSummary: effectiveSummary,
    status: 'succeeded',
    suggestions,
  }
}

function extractInboxMessageSubject(message: InboxMessage): string {
  const params = message.params ?? {}
  const readClean = (key: string) => {
    const raw = params[key]
    if (typeof raw !== 'string')
      return ''
    const trimmed = raw.trim()
    return trimmed && trimmed !== '-' ? trimmed : ''
  }
  const appAndTarget = [readClean('applicationName'), readClean('targetName')].filter(Boolean).join(' / ')
  if (appAndTarget)
    return appAndTarget
  return readClean('domain') || readClean('hookName') || readClean('projectName')
}

function extractApplicationIdFromDeepLink(deepLink?: string): string {
  if (!deepLink)
    return ''
  const match = deepLink.match(/^\/projects\/[^/?#]+\/apps\/([^/?#]+)/)
  if (!match?.[1])
    return ''
  try {
    return decodeURIComponent(match[1])
  }
  catch {
    return match[1]
  }
}

function resolveDashboardActivityDiagnosis(queryClient: QueryClient, activity: DashboardActivity): DiagnosisLike | undefined {
  const projectId = activity.project?.id
  if (!projectId)
    return undefined
  if ((activity.type === 'build.failed' || activity.type === 'build.timeout') && activity.resourceId) {
    return findProjectDiagnosisRecord(queryClient, projectId, 'build_run', activity.resourceId)
  }
  if (activity.type.startsWith('release.') && activity.resourceId) {
    return findProjectDiagnosisRecord(queryClient, projectId, 'release', activity.resourceId)
  }
  if (activity.type.startsWith('runtime.') && isWithinWindow(activity.occurredAt, FRESH_RUNTIME_DIAGNOSIS_WINDOW_MS)) {
    const targetId = activity.deploymentTarget?.id || activity.resourceId
    if (targetId) {
      return findMatchingRuntimeTargetDiagnosis(queryClient, projectId, {
        id: targetId,
        observationCode: activity.type,
      })
    }
  }
  return undefined
}

function resolvePlatformEventDiagnosis(queryClient: QueryClient, event: PlatformEvent): DiagnosisLike | undefined {
  const projectId = event.projectId
  if (projectId) {
    if ((event.type === 'build.failed' || event.type === 'build.timeout') && event.resourceId) {
      const record = findProjectDiagnosisRecord(queryClient, projectId, 'build_run', event.resourceId)
      if (record)
        return record
    }
    else if (event.type.startsWith('release.') && event.resourceId) {
      const record = findProjectDiagnosisRecord(queryClient, projectId, 'release', event.resourceId)
      if (record)
        return record
    }
    else if (event.type.startsWith('runtime.') && isWithinWindow(event.occurredAt, FRESH_RUNTIME_DIAGNOSIS_WINDOW_MS)) {
      const runtimeIncidentId = typeof event.detail?.runtime?.incidentId === 'string' && event.detail.runtime.incidentId.trim()
        ? event.detail.runtime.incidentId.trim()
        : event.correlationId?.trim()
      if (runtimeIncidentId) {
        const byIncident = collectProjectDiagnosisRecords(queryClient, projectId).find(record =>
          record.subjectType === 'runtime_incident'
          && record.subjectId === runtimeIncidentId
          && record.status === 'succeeded'
          && (record.autoHealStatus !== 'succeeded' || record.circuitBreakerTripped)
          && isWithinWindow(record.createdAt, FRESH_RUNTIME_DIAGNOSIS_WINDOW_MS),
        )
        if (byIncident)
          return byIncident
      }
      const targetId = event.deploymentTargetId || event.resourceId
      if (targetId) {
        const byTarget = findMatchingRuntimeTargetDiagnosis(queryClient, projectId, {
          id: targetId,
          observationCode: event.type,
        })
        if (byTarget)
          return byTarget
      }
    }
  }

  // 回退读取事件自身快照中的 detail.aiDiagnosis（无需预先访问项目 AI 诊断页）
  const snapshotDiag = event.detail?.aiDiagnosis
  if (snapshotDiag?.rootCauseSummary?.trim()) {
    if (event.type.startsWith('runtime.')) {
      if (!isWithinWindow(event.occurredAt, FRESH_RUNTIME_DIAGNOSIS_WINDOW_MS))
        return undefined
      if (snapshotDiag.autoHealSummary?.trim() && !snapshotDiag.circuitBreakerTripped)
        return undefined
    }
    const cleanRootCause = stripInlineMarkdown(snapshotDiag.rootCauseSummary.trim())
    if (!cleanRootCause)
      return undefined
    const rawSuggestions = [
      ...(snapshotDiag.proposedActionSummary?.trim() ? [snapshotDiag.proposedActionSummary.trim()] : []),
      ...(snapshotDiag.suggestions ?? []),
    ]
    return {
      failureCode: event.type,
      rootCauseSummary: cleanRootCause,
      status: 'succeeded',
      suggestions: [...new Set(rawSuggestions
        .filter((item): item is string => typeof item === 'string' && item.trim().length > 0)
        .map(item => stripInlineMarkdown(item)))],
    }
  }

  return undefined
}

function localizeReadinessStatus(status: string, t: TFunction): string {
  switch (status) {
    case 'not-configured':
      return t('aiAssistant.options.insights.dashboard.readinessStatuses.notConfigured')
    case 'degraded':
      return t('aiAssistant.options.insights.dashboard.readinessStatuses.degraded')
    case 'unavailable':
      return t('aiAssistant.options.insights.dashboard.readinessStatuses.unavailable')
    default:
      return status
  }
}

function isAbnormalPlatformEvent(event: PlatformEvent): boolean {
  return event.severity === 'error' || event.severity === 'warning' || event.status === 'failed'
}

function isFailureInboxMessage(message: InboxMessage): boolean {
  if (message.type === 'runtime.recovered')
    return false
  if (message.category === 'project' || message.category === 'billing' || message.category === 'system')
    return false
  if (
    message.type === 'build.failed'
    || message.type === 'build.timeout'
    || message.type === 'build.webhook_rejected'
    || message.type === 'release.failed'
    || message.type === 'hook.failed'
    || message.type === 'gateway.apply_failed'
    || message.type === 'certificate.failed'
    || message.type === 'certificate.expired'
    || message.type === 'runtime.pod_oom_killed'
    || message.type === 'runtime.pod_crash_loop'
    || message.type === 'runtime.pod_start_failed'
    || message.type === 'runtime.workload_degraded'
  ) {
    return true
  }
  return message.category === 'delivery' && (message.priority === 'high' || message.priority === 'critical')
}

function isExpiredIso(isoTimestamp?: string | null): boolean {
  if (!isoTimestamp)
    return false
  const parsed = Date.parse(isoTimestamp)
  return Number.isFinite(parsed) && parsed <= Date.now()
}
