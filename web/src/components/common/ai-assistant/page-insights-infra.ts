import type { Query, QueryClient } from '@tanstack/react-query'
import type { TFunction } from 'i18next'
import type { RankedInsight } from './page-insights'
import type { AIAssistantWorkspaceLocation } from './runtime-context'
import type {
  AgentObservabilityOverview,
  AgentObservabilityToolSummary,
  AgentObservabilityTurn,
  ArtifactRegistry,
  AuthAdmissionPolicy,
  AuthProvider,
  BillingSummary,
  ClusterResource,
  GatewayTrafficStatus,
  GitAccount,
  MyNotificationChannel,
  NotificationChannel,
  NotificationDelivery,
  OIDCCallbackConfig,
  PaginatedResponse,
  RegistryCredential,
  RuntimeCluster,
  RuntimeClusterPressure,
} from '@/api'
import {
  buildInsightAction,
  findFreshQueries,
  readFreshestQueryData,
  toInsightActionId,
  truncateInline,
} from './page-insights'
import { toolDisplayName } from './tool-display-name'

export function extractClustersInsights(queryClient: QueryClient, t: TFunction): RankedInsight[] {
  const pageClusters = readFreshestQueryData<PaginatedResponse<RuntimeCluster>>(queryClient, ['runtime-clusters', 'page'])?.items
  const optionClusters = readFreshestQueryData<RuntimeCluster[]>(queryClient, ['runtime-clusters', 'options'])
  const clusters = pageClusters ?? optionClusters ?? []

  const pressureByClusterId = collectClusterPressureMap(queryClient)

  const insights: RankedInsight[] = []

  // 1. 当前活跃启用中的集群资源分页子页签异常（排除 enabled:false 的观察者以及应用详情非分页查询）
  const activeResourceQuery = findFreshQueries(queryClient, ['runtime-cluster-resources'])
    .find(query => query.isActive() && typeof query.queryKey[3] === 'number')
  if (activeResourceQuery) {
    const clusterId = typeof activeResourceQuery.queryKey[1] === 'string' ? activeResourceQuery.queryKey[1] : ''
    const page = activeResourceQuery.state.data as PaginatedResponse<ClusterResource> | undefined
    const abnormalResource = findFirstAbnormalClusterResource(page?.items ?? [])
    if (abnormalResource && clusterId) {
      const metaParts = [
        abnormalResource.projectId ? `projectId=${abnormalResource.projectId}` : '',
        abnormalResource.applicationId ? `applicationId=${abnormalResource.applicationId}` : '',
        abnormalResource.deploymentTargetId ? `deploymentTargetId=${abnormalResource.deploymentTargetId}` : '',
      ].filter(Boolean)
      insights.push({
        action: buildInsightAction({
          description: t('aiAssistant.options.insights.clusters.resourceAbnormal.description', {
            kind: abnormalResource.kind,
          }),
          icon: 'activity',
          id: toInsightActionId('clu-res', abnormalResource.id),
          label: t('aiAssistant.options.insights.clusters.resourceAbnormal.label', {
            name: truncateInline(abnormalResource.name, 26),
          }),
          message: t('aiAssistant.options.insights.clusters.resourceAbnormal.message', {
            clusterId,
            kind: abnormalResource.kind,
            meta: metaParts.length > 0 ? `, ${metaParts.join(', ')}` : '',
            name: abnormalResource.name,
            namespace: abnormalResource.namespace || 'default',
            status: abnormalResource.status,
          }),
        }, t),
        priority: 7,
      })
    }
  }

  for (const cluster of clusters) {
    if (!cluster?.id)
      continue
    const deleteStatus = cluster.deleteStatus ?? 'active'
    if (deleteStatus === 'deleting' || deleteStatus === 'deleted')
      continue

    if (deleteStatus === 'delete_failed') {
      const meta = cluster.deleteObservationCode ? `, observationCode=${cluster.deleteObservationCode}` : ''
      insights.push({
        action: buildInsightAction({
          description: t('aiAssistant.options.insights.clusters.deleteFailed.description'),
          icon: 'wrench',
          id: toInsightActionId('clu-del', cluster.id),
          label: t('aiAssistant.options.insights.clusters.deleteFailed.label', {
            cluster: truncateInline(cluster.name || cluster.id, 26),
          }),
          message: t('aiAssistant.options.insights.clusters.deleteFailed.message', {
            cluster: cluster.name || cluster.id,
            clusterId: cluster.id,
            meta,
          }),
        }, t),
        priority: 6,
      })
      continue
    }

    const pressure = pressureByClusterId.get(cluster.id)
    const effectiveStatus = pressure?.status ?? cluster.status
    if (effectiveStatus === 'unavailable' || effectiveStatus === 'degraded' || effectiveStatus === 'not-configured') {
      const obsCode = pressure?.observationCode || cluster.observationCode || ''
      const meta = obsCode ? `, observationCode=${obsCode}` : ''
      insights.push({
        action: buildInsightAction({
          description: t('aiAssistant.options.insights.clusters.unavailable.description'),
          icon: 'cloud',
          id: toInsightActionId('clu-unav', cluster.id),
          label: t('aiAssistant.options.insights.clusters.unavailable.label', {
            cluster: truncateInline(cluster.name || cluster.id, 26),
          }),
          message: t('aiAssistant.options.insights.clusters.unavailable.message', {
            cluster: cluster.name || cluster.id,
            clusterId: cluster.id,
            meta,
            status: effectiveStatus,
          }),
        }, t),
        priority: 10,
      })
      continue
    }

    if (pressure?.status === 'ready' && (pressure.pressureLevel === 'full' || pressure.pressureLevel === 'heavy')) {
      const meta = typeof pressure.pressureScore === 'number' ? `, score=${pressure.pressureScore}` : ''
      insights.push({
        action: buildInsightAction({
          description: t('aiAssistant.options.insights.clusters.highPressure.description'),
          icon: 'gauge',
          id: toInsightActionId('clu-load', cluster.id),
          label: t('aiAssistant.options.insights.clusters.highPressure.label', {
            cluster: truncateInline(cluster.name || cluster.id, 26),
          }),
          message: t('aiAssistant.options.insights.clusters.highPressure.message', {
            cluster: cluster.name || cluster.id,
            clusterId: cluster.id,
            level: pressure.pressureLevel,
            meta,
          }),
        }, t),
        priority: pressure.pressureLevel === 'full' ? 14 : 18,
      })
    }
  }

  return insights
}

export function extractCodeRepositoriesInsights(queryClient: QueryClient, t: TFunction): RankedInsight[] {
  const pagedQuery = findFreshQueries(queryClient, ['git-accounts'])
    .find(query => typeof query.queryKey[1] === 'number' && !isDisabledObservedQuery(query))
  const page = pagedQuery?.state.data as PaginatedResponse<GitAccount> | undefined
  const accounts = page?.items ?? []
  const abnormal = accounts.find(account =>
    account.status === 'unavailable'
    || account.status === 'degraded'
    || account.status === 'not-found'
    || account.status === 'not-configured'
    || (!account.accessTokenSet && account.canManage !== false),
  )
  if (!abnormal)
    return []

  const accountLabel = abnormal.username?.trim() || abnormal.id
  const effectiveStatus = !abnormal.accessTokenSet ? 'missing_token' : abnormal.status
  const metaParts = [
    abnormal.scope ? `scope=${abnormal.scope}` : '',
    abnormal.observationCode ? `observationCode=${abnormal.observationCode}` : '',
  ].filter(Boolean)

  return [{
    action: buildInsightAction({
      description: t('aiAssistant.options.insights.repositories.accountAbnormal.description'),
      icon: 'git-branch',
      id: toInsightActionId('git-acc', abnormal.id),
      label: t('aiAssistant.options.insights.repositories.accountAbnormal.label', {
        account: truncateInline(accountLabel, 26),
      }),
      message: t('aiAssistant.options.insights.repositories.accountAbnormal.message', {
        account: accountLabel,
        accountId: abnormal.id,
        meta: metaParts.length > 0 ? `, ${metaParts.join(', ')}` : '',
        status: effectiveStatus,
      }),
    }, t),
    priority: 10,
  }]
}

export function extractRegistriesInsights(
  queryClient: QueryClient,
  t: TFunction,
  options: { isPlatformAdmin?: boolean } = {},
): RankedInsight[] {
  const insights: RankedInsight[] = []

  const pagedRegistryQuery = findFreshQueries(queryClient, ['registries'])
    .filter(query => typeof query.queryKey[1] === 'number' && !isDisabledObservedQuery(query))
    .sort((left, right) => {
      if (left.isActive() !== right.isActive() || left.state.dataUpdatedAt !== right.state.dataUpdatedAt)
        return 0
      return (right.queryKey[3] === 'all' ? 1 : 0) - (left.queryKey[3] === 'all' ? 1 : 0)
    })[0]
  const registryPage = pagedRegistryQuery?.state.data as PaginatedResponse<ArtifactRegistry> | undefined

  // 1. 镜像站实时连通性异常（unavailable / degraded / not-configured）
  const unhealthyRegistry = (registryPage?.items ?? []).find(registry =>
    registry.status === 'unavailable'
    || registry.status === 'degraded'
    || registry.status === 'not-configured',
  )
  if (unhealthyRegistry) {
    const meta = unhealthyRegistry.observationCode ? `, observationCode=${unhealthyRegistry.observationCode}` : ''
    insights.push({
      action: buildInsightAction({
        description: t('aiAssistant.options.insights.registries.registryUnavailable.description'),
        icon: 'package',
        id: toInsightActionId('reg-unav', unhealthyRegistry.id),
        label: t('aiAssistant.options.insights.registries.registryUnavailable.label', {
          registry: truncateInline(unhealthyRegistry.name || unhealthyRegistry.id, 24),
        }),
        message: t('aiAssistant.options.insights.registries.registryUnavailable.message', {
          meta,
          provider: unhealthyRegistry.provider,
          registry: unhealthyRegistry.name || unhealthyRegistry.id,
          registryId: unhealthyRegistry.id,
          status: unhealthyRegistry.status || 'unavailable',
        }),
      }, t),
      priority: 8,
    })
  }

  // 2. 当前用户可管理的镜像凭据未设置密码或访问令牌
  const credentialQueries = findFreshQueries(queryClient, ['registry-credentials'])
    .filter(query => typeof query.queryKey[2] === 'number' && !isDisabledObservedQuery(query))
  for (const query of credentialQueries) {
    const page = query.state.data as PaginatedResponse<RegistryCredential> | undefined
    const missingSecretCred = (page?.items ?? []).find(
      item => !item.passwordSet && !item.tokenSet && item.canManage !== false,
    )
    if (missingSecretCred) {
      insights.push({
        action: buildInsightAction({
          description: t('aiAssistant.options.insights.registries.credentialMissingSecret.description'),
          icon: 'shield-check',
          id: toInsightActionId('reg-cred', missingSecretCred.id),
          label: t('aiAssistant.options.insights.registries.credentialMissingSecret.label', {
            name: truncateInline(missingSecretCred.name || missingSecretCred.id, 24),
          }),
          message: t('aiAssistant.options.insights.registries.credentialMissingSecret.message', {
            credentialId: missingSecretCred.id,
            name: missingSecretCred.name || missingSecretCred.id,
            registryId: missingSecretCred.registryId,
            usage: missingSecretCred.usage,
          }),
        }, t),
        priority: 10,
      })
      break
    }
  }

  // 3. 平台管理员全量视角下无任何已配置镜像站（排除 visibility='related' 导致的部分可见假空）
  const registryVisibility = pagedRegistryQuery?.queryKey[3]
  if (
    options.isPlatformAdmin
    && registryPage
    && registryPage.total === 0
    && (registryVisibility === 'all' || registryVisibility === undefined)
  ) {
    insights.push({
      action: buildInsightAction({
        description: t('aiAssistant.options.insights.registries.emptyAdmin.description'),
        icon: 'package',
        id: toInsightActionId('reg-empty'),
        label: t('aiAssistant.options.insights.registries.emptyAdmin.label'),
        message: t('aiAssistant.options.insights.registries.emptyAdmin.message'),
      }, t),
      priority: 16,
    })
  }

  return insights
}

export function extractBillingInsights(
  queryClient: QueryClient,
  t: TFunction,
  options: { isProjectMode?: boolean } = {},
): RankedInsight[] {
  const insights: RankedInsight[] = []

  // 1. 钱包余额不足或低余额预警（排除项目模式、platform_total 汇总及切换钱包筛选时的旧缓存闪现）
  if (!options.isProjectMode) {
    const accountQuery = pickAccountBillingSummaryQuery(queryClient)
    const accountSummary = accountQuery?.state.data as BillingSummary | undefined
    if (accountSummary && accountSummary.balanceScope !== 'platform_total') {
      const queriedUserId = typeof accountQuery?.queryKey[4] === 'string' ? accountQuery.queryKey[4].trim() : ''
      const userMeta = queriedUserId ? `, userId=${queriedUserId}` : ''
      if (accountSummary.balanceStatus === 'insufficient') {
        insights.push({
          action: buildInsightAction({
            description: t('aiAssistant.options.insights.billing.insufficientBalance.description'),
            icon: 'gauge',
            id: toInsightActionId('bill-insuf', queriedUserId || undefined),
            label: t('aiAssistant.options.insights.billing.insufficientBalance.label'),
            message: t('aiAssistant.options.insights.billing.insufficientBalance.message', {
              meta: userMeta,
              status: 'insufficient',
            }),
          }, t),
          priority: 6,
        })
      }
      else if (accountSummary.balanceStatus === 'low') {
        insights.push({
          action: buildInsightAction({
            description: t('aiAssistant.options.insights.billing.lowBalance.description'),
            icon: 'gauge',
            id: toInsightActionId('bill-low', queriedUserId || undefined),
            label: t('aiAssistant.options.insights.billing.lowBalance.label'),
            message: t('aiAssistant.options.insights.billing.lowBalance.message', {
              meta: userMeta,
              status: 'low',
            }),
          }, t),
          priority: 10,
        })
      }
    }
  }

  // 2. 已安装的网关流量计费探针组件故障（未安装及 status='ready' 等待无流量上报均属正常状态，不误报）
  const probeStatus = readFreshestQueryData<GatewayTrafficStatus>(queryClient, ['billing', 'gateway-traffic-status'])
  const isBrokenProbeStatus = probeStatus?.status === 'unavailable'
    || probeStatus?.status === 'degraded'
    || probeStatus?.status === 'not-found'
    || probeStatus?.status === 'not-configured'
  if (probeStatus?.installed && isBrokenProbeStatus) {
    const meta = probeStatus.observationCode ? `, observationCode=${probeStatus.observationCode}` : ''
    insights.push({
      action: buildInsightAction({
        description: t('aiAssistant.options.insights.billing.gatewayProbeAbnormal.description'),
        icon: 'activity',
        id: toInsightActionId('bill-probe'),
        label: t('aiAssistant.options.insights.billing.gatewayProbeAbnormal.label'),
        message: t('aiAssistant.options.insights.billing.gatewayProbeAbnormal.message', {
          meta,
          status: probeStatus.status || 'unavailable',
        }),
      }, t),
      priority: 16,
    })
  }

  return insights
}

export function extractNotificationInsights(
  queryClient: QueryClient,
  scope:
    | { kind: 'platform' }
    | { kind: 'scoped' }
    | { kind: 'account' }
    | { kind: 'project', projectId: string },
  t: TFunction,
): RankedInsight[] {
  const insights: RankedInsight[] = []

  const channelKeyPrefix = scope.kind === 'platform'
    ? ['notifications', 'channels']
    : scope.kind === 'scoped'
      ? ['scoped-notification-channels']
      : scope.kind === 'account'
        ? ['my-notification-channels']
        : ['project-notification-channels', scope.projectId]
  const channelPageKeyIndex = scope.kind === 'scoped' || scope.kind === 'account' ? 1 : 2

  const deliveryKeyPrefix = scope.kind === 'platform'
    ? ['notifications', 'deliveries']
    : scope.kind === 'account'
      ? ['my-notification-deliveries']
      : scope.kind === 'project'
        ? ['project-notification-deliveries', scope.projectId]
        : null

  // 汇总当前作用域已知渠道的最新投递状态，用于过滤已恢复渠道的旧失败记录
  const channelStatusById = collectChannelLatestStatusMap(queryClient, channelKeyPrefix)

  // 1. 启用中的通知渠道最近一次投递失败（仅读取分页表格查询，排除 'options' 与 'bindable' 碰撞；绝不携带 webhookUrl/config/error 原文）
  const channelQuery = findFreshQueries(queryClient, channelKeyPrefix)
    .find(query => typeof query.queryKey[channelPageKeyIndex] === 'number' && !isDisabledObservedQuery(query))
  const channelPage = channelQuery?.state.data as PaginatedResponse<NotificationChannel | MyNotificationChannel> | undefined
  const failedChannel = (channelPage?.items ?? []).find(
    channel => channel.enabled && channel.lastDeliveryStatus === 'failed',
  )
  if (failedChannel) {
    const projectMeta = scope.kind === 'project' ? `, projectId=${scope.projectId}` : ''
    insights.push({
      action: buildInsightAction({
        description: t('aiAssistant.options.insights.notifications.channelDeliveryFailed.description'),
        icon: 'message-circle',
        id: toInsightActionId('ntf-ch', failedChannel.id),
        label: t('aiAssistant.options.insights.notifications.channelDeliveryFailed.label', {
          channel: truncateInline(failedChannel.name || failedChannel.id, 24),
        }),
        message: t('aiAssistant.options.insights.notifications.channelDeliveryFailed.message', {
          channel: failedChannel.name || failedChannel.id,
          channelId: failedChannel.id,
          kind: failedChannel.adapterKind,
          meta: projectMeta,
        }),
      }, t),
      priority: 10,
    })
  }

  // 2. 最近投递记录中的未恢复失败项（排除 enabled:false 的旧筛选查询与后续已投递成功的渠道；绝不携带快照/错误正文）
  if (deliveryKeyPrefix) {
    const deliveryQuery = pickNotificationDeliveriesQuery(queryClient, deliveryKeyPrefix, scope.kind)
    const deliveryPage = deliveryQuery?.state.data as PaginatedResponse<NotificationDelivery> | undefined
    const failedDelivery = findUnresolvedFailedDelivery(deliveryPage?.items ?? [], channelStatusById)
    if (failedDelivery) {
      const metaParts = [
        failedDelivery.channelId ? `channelId=${failedDelivery.channelId}` : '',
        failedDelivery.attemptCount > 0 ? `attempts=${failedDelivery.attemptCount}` : '',
        scope.kind === 'project' ? `projectId=${scope.projectId}` : '',
      ].filter(Boolean)
      insights.push({
        action: buildInsightAction({
          description: t('aiAssistant.options.insights.notifications.recentDeliveryFailed.description'),
          icon: 'wrench',
          id: toInsightActionId('ntf-dlv', failedDelivery.id),
          label: t('aiAssistant.options.insights.notifications.recentDeliveryFailed.label', {
            eventType: truncateInline(failedDelivery.eventType, 26),
          }),
          message: t('aiAssistant.options.insights.notifications.recentDeliveryFailed.message', {
            channel: failedDelivery.channelName || failedDelivery.channelId || '-',
            deliveryId: failedDelivery.id,
            eventType: failedDelivery.eventType,
            meta: metaParts.length > 0 ? `, ${metaParts.join(', ')}` : '',
          }),
        }, t),
        priority: 14,
      })
    }
  }

  return insights
}

export function extractOperationsInsights(
  queryClient: QueryClient,
  t: TFunction,
  options: { isPlatformAdmin?: boolean } = {},
): RankedInsight[] {
  if (!options.isPlatformAdmin)
    return []

  const allOverviewQueries = queryClient.getQueryCache().findAll({ queryKey: ['agent-observability'] })
  const overviewQuery = findFreshQueries(queryClient, ['agent-observability'])
    .find(query => !isDisabledObservedQuery(query))
  // 当运营面板当前停留在非可观测子页签（所有 agent-observability 查询均为挂载但 disabled）时不跨页签串味
  if (!overviewQuery && allOverviewQueries.some(query => isDisabledObservedQuery(query)))
    return []

  const insights: RankedInsight[] = []
  const overview = overviewQuery?.state.data as AgentObservabilityOverview | undefined
  const activeRange = typeof overviewQuery?.queryKey[1] === 'string'
    ? overviewQuery.queryKey[1]
    : overview?.range

  // 1. Agent 遥测数据源部分不可达
  if (overview) {
    const unavailableSources = Object.entries(overview.sourceStatus ?? {})
      .filter(([, status]) => status === 'unavailable')
      .map(([source]) => source)
    if (unavailableSources.length > 0 || overview.observationCode === 'ai.observability.partial') {
      const sourcesLabel = unavailableSources.length > 0 ? unavailableSources.join(', ') : 'telemetry'
      const meta = overview.observationCode ? `, observationCode=${overview.observationCode}` : ''
      insights.push({
        action: buildInsightAction({
          description: t('aiAssistant.options.insights.operations.observabilityDegraded.description'),
          icon: 'activity',
          id: toInsightActionId('ops-obs'),
          label: t('aiAssistant.options.insights.operations.observabilityDegraded.label'),
          message: t('aiAssistant.options.insights.operations.observabilityDegraded.message', {
            meta,
            sources: sourcesLabel,
          }),
        }, t),
        priority: 8,
      })
    }
  }

  // 2. 失败的 Agent 执行轮次（严格对齐当前统计窗口 activeRange；严禁附带跨用户 userMessage / assistantMessage 原文）
  const turnsQuery = pickRangeScopedObservabilityQuery(queryClient, ['agent-observability-turns'], activeRange)
  const turnsPage = turnsQuery?.state.data as PaginatedResponse<AgentObservabilityTurn> | undefined
  const failedTurn = (turnsPage?.items ?? []).find(item => item.status === 'failed')
  if (failedTurn) {
    const metaParts = [
      failedTurn.conversationId ? `conversationId=${failedTurn.conversationId}` : '',
      failedTurn.traceId ? `traceId=${failedTurn.traceId}` : '',
    ].filter(Boolean)
    insights.push({
      action: buildInsightAction({
        description: t('aiAssistant.options.insights.operations.failedTurn.description'),
        icon: 'wrench',
        id: toInsightActionId('ops-turn', failedTurn.id),
        label: t('aiAssistant.options.insights.operations.failedTurn.label'),
        message: t('aiAssistant.options.insights.operations.failedTurn.message', {
          meta: metaParts.length > 0 ? `, ${metaParts.join(', ')}` : '',
          runId: failedTurn.runId || '-',
          turnId: failedTurn.id,
        }),
      }, t),
      priority: 12,
    })
  }

  // 3. 失败率偏高的工具调用（严格对齐当前统计窗口 activeRange）
  const toolsQuery = pickRangeScopedObservabilityQuery(queryClient, ['agent-observability-tools'], activeRange)
  const toolsPage = toolsQuery?.state.data as PaginatedResponse<AgentObservabilityToolSummary> | undefined
  const degradedTool = (toolsPage?.items ?? []).find(item => item.failedCalls > 0 && item.successRate < 90)
  if (degradedTool) {
    const displayLabel = toolDisplayName(t, degradedTool.operationId)
    insights.push({
      action: buildInsightAction({
        description: t('aiAssistant.options.insights.operations.degradedTool.description', {
          failed: degradedTool.failedCalls,
          total: degradedTool.totalCalls,
        }),
        icon: 'wrench',
        id: toInsightActionId('ops-tool', degradedTool.operationId),
        label: t('aiAssistant.options.insights.operations.degradedTool.label', {
          tool: truncateInline(displayLabel, 24),
        }),
        message: t('aiAssistant.options.insights.operations.degradedTool.message', {
          failed: degradedTool.failedCalls,
          operationId: degradedTool.operationId,
          rate: degradedTool.successRate.toFixed(1),
          tool: displayLabel,
          total: degradedTool.totalCalls,
        }),
      }, t),
      priority: 16,
    })
  }

  return insights
}

export function extractAuthProvidersInsights(
  queryClient: QueryClient,
  t: TFunction,
  options: { isPlatformAdmin?: boolean } = {},
): RankedInsight[] {
  if (!options.isPlatformAdmin)
    return []

  const insights: RankedInsight[] = []
  const providersData = readFreshestQueryData<AuthProvider[]>(queryClient, ['auth-providers', 'admin'])
  const enabledProviders = (providersData ?? []).filter(provider => provider.enabled)
  const policy = readFreshestQueryData<AuthAdmissionPolicy>(queryClient, ['auth-admission-policy'])
  const callbackConfig = readFreshestQueryData<OIDCCallbackConfig>(queryClient, ['auth-oidc-callback-config'])

  // 1. 准入策略锁死风险：关闭本地密码登录且 OIDC 被关闭，或身份源列表已成功加载但无任何启用项（避免 providers 仍在加载时误报）
  const isConfirmedLockout = Boolean(
    policy
    && !policy.allowLocalLogin
    && (!policy.allowOidcLogin || (providersData !== undefined && enabledProviders.length === 0)),
  )
  if (isConfirmedLockout) {
    insights.push({
      action: buildInsightAction({
        description: t('aiAssistant.options.insights.authProviders.lockoutRisk.description'),
        icon: 'shield-check',
        id: toInsightActionId('oidc-lockout'),
        label: t('aiAssistant.options.insights.authProviders.lockoutRisk.label'),
        message: t('aiAssistant.options.insights.authProviders.lockoutRisk.message'),
      }, t),
      priority: 5,
    })
  }

  // 2. OIDC 公开回调基础地址未配置
  if (callbackConfig && !callbackConfig.configured) {
    insights.push({
      action: buildInsightAction({
        description: t('aiAssistant.options.insights.authProviders.callbackUnconfigured.description'),
        icon: 'globe',
        id: toInsightActionId('oidc-cb'),
        label: t('aiAssistant.options.insights.authProviders.callbackUnconfigured.label'),
        message: t('aiAssistant.options.insights.authProviders.callbackUnconfigured.message'),
      }, t),
      priority: enabledProviders.length > 0 ? 8 : 18,
    })
  }

  // 3. 已启用的 OIDC 身份源未设置 Client Secret
  const missingSecretProvider = enabledProviders.find(provider => !provider.clientSecretSet)
  if (missingSecretProvider) {
    insights.push({
      action: buildInsightAction({
        description: t('aiAssistant.options.insights.authProviders.missingClientSecret.description'),
        icon: 'wrench',
        id: toInsightActionId('oidc-sec', missingSecretProvider.id),
        label: t('aiAssistant.options.insights.authProviders.missingClientSecret.label', {
          provider: truncateInline(missingSecretProvider.name || missingSecretProvider.id, 24),
        }),
        message: t('aiAssistant.options.insights.authProviders.missingClientSecret.message', {
          provider: missingSecretProvider.name || missingSecretProvider.id,
          providerId: missingSecretProvider.id,
        }),
      }, t),
      priority: 10,
    })
  }

  return insights
}

export function extractAccountSettingsInsights(
  queryClient: QueryClient,
  location: Pick<AIAssistantWorkspaceLocation, 'search' | 'hash'>,
  t: TFunction,
): RankedInsight[] {
  // AccountNotificationsPanel 仅在 activeTab === 'notifications' 时挂载，优先依据活跃 observer 实时响应 replaceState 页签切换
  const hasActiveAccountNotificationObserver = queryClient
    .getQueryCache()
    .findAll({ queryKey: ['my-notification-channels'] })
    .some(query => query.isActive())
    || queryClient
      .getQueryCache()
      .findAll({ queryKey: ['my-notification-deliveries'] })
      .some(query => query.isActive())

  if (hasActiveAccountNotificationObserver)
    return extractNotificationInsights(queryClient, { kind: 'account' }, t)

  const liveBrowserOnAccountPage = typeof window !== 'undefined'
    && (window.location.pathname.replace(/\/+$/u, '') === '/settings/account')
    && Boolean(window.location.hash || window.location.search)

  const effectiveHash = liveBrowserOnAccountPage ? window.location.hash : location.hash
  const effectiveSearch = liveBrowserOnAccountPage ? window.location.search : location.search
  const hashTab = new URLSearchParams(effectiveHash.replace(/^#/, '')).get('tab')
  const searchTab = new URLSearchParams(effectiveSearch).get('tab')
  const activeTab = hashTab ?? searchTab ?? 'profile'

  if (activeTab !== 'notifications')
    return []

  const hasActiveNonNotificationAccountTab = [
    ['auth-providers'],
    ['auth-registration-status'],
    ['oauth-applications'],
    ['oauth-grants'],
  ].some(queryKey =>
    queryClient.getQueryCache().findAll({ queryKey }).some(query => query.isActive()),
  )
  if (hasActiveNonNotificationAccountTab)
    return []

  return extractNotificationInsights(queryClient, { kind: 'account' }, t)
}

function isDisabledObservedQuery(query: Query): boolean {
  return query.getObserversCount() > 0 && !query.isActive()
}

function collectClusterPressureMap(queryClient: QueryClient): Map<string, RuntimeClusterPressure> {
  const pressureQueries = findFreshQueries(queryClient, ['runtime-cluster-pressure'])
    .filter(query => !isDisabledObservedQuery(query))
    .sort((left, right) => {
      const leftGlobal = left.queryKey[1] === '' ? 1 : 0
      const rightGlobal = right.queryKey[1] === '' ? 1 : 0
      if (leftGlobal !== rightGlobal)
        return rightGlobal - leftGlobal
      return 0
    })

  const map = new Map<string, RuntimeClusterPressure>()
  for (const query of pressureQueries) {
    const items = query.state.data as RuntimeClusterPressure[] | undefined
    if (!Array.isArray(items))
      continue
    for (const item of items) {
      if (item?.clusterId && !map.has(item.clusterId))
        map.set(item.clusterId, item)
    }
  }
  return map
}

function pickAccountBillingSummaryQuery(queryClient: QueryClient): Query | undefined {
  const allAccountQueries = queryClient
    .getQueryCache()
    .findAll({ queryKey: ['billing', 'summary', 'account'] })

  // 当页面正在活跃加载新选中的钱包范围（如从单用户切回全部钱包汇总）时，不回退读取已卸载用户的旧缓存
  if (allAccountQueries.some(query => query.isActive() && query.state.status === 'pending'))
    return undefined

  const freshQueries = findFreshQueries(queryClient, ['billing', 'summary', 'account'])
    .filter(query => !isDisabledObservedQuery(query))
  if (allAccountQueries.some(query => query.isActive()))
    return freshQueries.find(query => query.isActive())
  return freshQueries[0]
}

function collectChannelLatestStatusMap(
  queryClient: QueryClient,
  channelKeyPrefix: readonly unknown[],
): Map<string, string> {
  const map = new Map<string, string>()
  for (const query of findFreshQueries(queryClient, channelKeyPrefix)) {
    const data = query.state.data
    const items: Array<NotificationChannel | MyNotificationChannel> = Array.isArray(data)
      ? data
      : Array.isArray((data as PaginatedResponse<NotificationChannel | MyNotificationChannel> | undefined)?.items)
        ? (data as PaginatedResponse<NotificationChannel | MyNotificationChannel>).items
        : []
    for (const channel of items) {
      if (channel?.id && channel.lastDeliveryStatus && !map.has(channel.id))
        map.set(channel.id, channel.lastDeliveryStatus)
    }
  }
  return map
}

function pickNotificationDeliveriesQuery(
  queryClient: QueryClient,
  deliveryKeyPrefix: readonly unknown[],
  kind: 'platform' | 'scoped' | 'account' | 'project',
): Query | undefined {
  const candidates = findFreshQueries(queryClient, deliveryKeyPrefix)
    .filter(query => !isDisabledObservedQuery(query))
  const activeQuery = candidates.find(query => query.isActive())
  if (activeQuery)
    return activeQuery
  if (kind === 'platform' || kind === 'project') {
    const unfiltered = candidates.find(
      query => !query.queryKey[3] && !query.queryKey[4] && !query.queryKey[5] && !query.queryKey[6],
    )
    if (unfiltered)
      return unfiltered
  }
  return candidates[0]
}

function findUnresolvedFailedDelivery(
  items: readonly NotificationDelivery[],
  channelStatusById: ReadonlyMap<string, string>,
): NotificationDelivery | undefined {
  const seenNewerDeliveryChannels = new Set<string>()
  for (const item of items) {
    const channelId = item.channelId || ''
    if (channelId && seenNewerDeliveryChannels.has(channelId))
      continue
    if (channelId)
      seenNewerDeliveryChannels.add(channelId)
    if (item.status !== 'failed')
      continue
    if (channelId && channelStatusById.get(channelId) === 'succeeded')
      continue
    return item
  }
  return undefined
}

function pickRangeScopedObservabilityQuery(
  queryClient: QueryClient,
  queryKeyPrefix: readonly unknown[],
  activeRange: string | undefined,
): Query | undefined {
  const candidates = findFreshQueries(queryClient, queryKeyPrefix)
    .filter(query => !isDisabledObservedQuery(query) && (!activeRange || query.queryKey[1] === activeRange))
  const activeQuery = candidates.find(query => query.isActive())
  if (activeQuery)
    return activeQuery
  const unfiltered = candidates.find(query => !query.queryKey[4])
  return unfiltered ?? candidates[0]
}

function findFirstAbnormalClusterResource(items: readonly ClusterResource[]): ClusterResource | undefined {
  for (const item of items) {
    if (isAbnormalClusterResourceStatus(item.status))
      return item
    if (Array.isArray(item.children) && item.children.length > 0) {
      const child = findFirstAbnormalClusterResource(item.children)
      if (child)
        return child
    }
  }
  return undefined
}

function isAbnormalClusterResourceStatus(status: string): boolean {
  const normalized = status.trim().toLowerCase()
  return (
    normalized === 'failed'
    || normalized === 'degraded'
    || normalized === 'error'
    || normalized === 'unavailable'
    || normalized === 'crashloopbackoff'
    || normalized === 'oomkilled'
    || normalized === 'imagepullbackoff'
    || normalized === 'errimagepull'
    || normalized === 'createcontainerconfigerror'
  )
}
