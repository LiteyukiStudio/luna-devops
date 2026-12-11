import type { PlatformRoleValue, ProjectRoleValue } from '@/lib/roles'

// Domain DTOs shared by the API client and UI pages.

export type LiveObservationStatus
  = | 'ready'
    | 'scaled-to-zero'
    | 'degraded'
    | 'progressing'
    | 'not-found'
    | 'not-configured'
    | 'unavailable'
    | 'unknown'
    | 'declared'

export type AgentObservabilitySource = 'prometheus' | 'loki' | 'tempo'
export type AgentObservabilityRange = '1h' | '6h' | '24h' | '7d' | '30d' | '1y'

export interface APIMeta {
  serverVersion: string
}

export interface AgentObservabilityTestResult {
  source: AgentObservabilitySource
  reachable: boolean
  dataAvailable: boolean
  latencyMs: number
  code: string
}

export interface AgentObservabilityTraceSpanEvent {
  name: string
  timeUnixNano: string
  attributes: Record<string, string>
}
export interface AgentObservabilityTraceSpan {
  spanId: string
  parentSpanId: string
  name: string
  serviceName: string
  kind: string
  status: string
  startTimeUnixNano: string
  startOffsetMs: number
  durationMs: number
  attributes: Record<string, string>
  events: AgentObservabilityTraceSpanEvent[]
  raw: Record<string, unknown>
}
export interface AgentObservabilityUsage {
  inputTokens: number
  outputTokens: number
  cacheReadInputTokens: number | null
  cacheWriteInputTokens: number | null
  reasoningOutputTokens: number | null
  cacheHitRate: number | null
}
export interface AgentObservabilityFlowToolCall {
  id?: string
  name: string
  arguments: Record<string, unknown>
}
export interface AgentObservabilityFlowMessage {
  role: 'system' | 'user' | 'assistant' | 'tool'
  text?: string
  reasoning?: string
  toolCalls?: AgentObservabilityFlowToolCall[]
  toolCallId?: string
  toolName?: string
  toolResult?: unknown
  turnIndex?: number
}
export interface AgentObservabilityFlowKVPreview {
  key: string
  value: string
}
export interface AgentObservabilityFlowIOPreview {
  role?: string
  text?: string
  reasoning?: string
  toolNames?: string[]
  kvItems?: AgentObservabilityFlowKVPreview[]
  errorCode?: string
  itemCount?: number
}
export interface AgentObservabilityExecutionInitialContext {
  systemInstructions?: string
  pageContext?: Record<string, unknown>
  historyTurnCount: number
  compactedSummary?: string
  historyMessages: AgentObservabilityFlowMessage[]
  initialTools: string[]
  compressionOutcome?: string
}
export interface AgentObservabilityPayloadBreakdown {
  systemBytes: number
  toolSchemaBytes: number
  historyBytes: number
  userInputBytes: number
  toolResultBytes: number
  modelOutputBytes: number
}
export interface AgentObservabilityFlowNode {
  spanId: string
  parentNodeId: string
  depth: number
  kind: 'agent' | 'llm' | 'tool'
  stepIndex?: number
  purpose?: string
  name: string
  spanName: string
  status: string
  startTimeUnixNano: string
  startOffsetMs: number
  durationMs: number
  inputTokens?: number
  outputTokens?: number
  cacheReadInputTokens?: number
  reasoningOutputTokens?: number
  compacted?: boolean
  finishReason?: string
  inputPreview: AgentObservabilityFlowIOPreview
  outputPreview: AgentObservabilityFlowIOPreview
  omittedPrefixCount?: number
  deltaMessages?: AgentObservabilityFlowMessage[]
  outputMessage?: AgentObservabilityFlowMessage
  toolNames?: string[]
  addedTools?: string[]
  removedTools?: string[]
  toolCallId?: string
  toolArguments?: Record<string, unknown>
  toolResult?: unknown
  payloadBytes?: number
}
export interface AgentObservabilityExecutionFlow {
  contentCaptured: boolean
  initialContext?: AgentObservabilityExecutionInitialContext
  payloadBreakdown?: AgentObservabilityPayloadBreakdown
  nodes: AgentObservabilityFlowNode[]
}
export interface AgentObservabilityTraceDetail {
  traceId: string
  durationMs: number
  spanCount: number
  errorCount: number
  usage: AgentObservabilityUsage | null
  spans: AgentObservabilityTraceSpan[]
  context?: AgentObservabilityTraceContext
  flow?: AgentObservabilityExecutionFlow
}
export interface AgentObservabilityConversationUser {
  id: string
  name: string
  email: string
  avatarUrl: string
}
export interface AgentObservabilityConversation {
  id: string
  title: string
  user: AgentObservabilityConversationUser
  turnCount: number
  traceCount: number
  createdAt: string
  updatedAt: string
}
export interface AgentObservabilityConversationTurn {
  id: string
  turnIndex: number
  status: string
  userMessage: string
  assistantMessage: string
  runId: string
  traceId: string
  inputTokens: number
  outputTokens: number
  cacheReadInputTokens: number | null
  cacheWriteInputTokens: number | null
  reasoningOutputTokens: number | null
  durationMs: number
  createdAt: string
  loops: AgentObservabilityConversationLoop[]
}
export interface AgentObservabilityTurn {
  id: string
  conversationId: string
  conversationTitle: string
  user: AgentObservabilityConversationUser
  turnIndex: number
  status: string
  userMessage: string
  assistantMessage: string
  runId: string
  traceId: string
  inputTokens: number
  outputTokens: number
  cacheReadInputTokens: number | null
  cacheWriteInputTokens: number | null
  reasoningOutputTokens: number | null
  toolCallCount: number
  durationMs: number
  createdAt: string
}
export interface AgentObservabilityToolSummary {
  operationId: string
  totalCalls: number
  succeededCalls: number
  failedCalls: number
  otherCalls: number
  successRate: number
  lastCalledAt: string
}
export interface AgentObservabilityToolCall extends AgentObservabilityConversationToolCall {
  durationMs: number
  runId: string
  turnId: string
  turnIndex: number
  conversationId: string
  conversationTitle: string
  user: AgentObservabilityConversationUser
  createdAt: string
}
export interface AgentObservabilityConversationLoop {
  loopIndex: number
  items: AgentObservabilityConversationRunItem[]
}
export interface AgentObservabilityConversationRunItem {
  id: string
  timelineIndex: number
  type: 'reasoning_summary' | 'progress' | 'assistant_message' | 'tool_call'
  status: string
  text: string
  toolCall?: AgentObservabilityConversationToolCall
  createdAt: string
}
export interface AgentObservabilityConversationToolCall {
  id: string
  operationId: string
  status: string
  arguments: Record<string, unknown>
  result?: unknown
  errorCode?: string
  durationMs?: number
  traceId?: string
}
export interface AgentObservabilityTraceContext {
  conversation: AgentObservabilityConversation
  turn: AgentObservabilityConversationTurn
}
export interface AgentObservabilityOverview {
  generatedAt: string
  range: AgentObservabilityRange
  summary: AgentObservabilityUsage & {
    toolCalls: number
    toolSuccessRate: number
    turnCount: number
    turnSuccessRate: number
    runDurationP95: number
  }
  sourceStatus: Partial<Record<AgentObservabilitySource, 'ready' | 'unavailable'>>
  observationCode: string
}

export interface Project {
  id: string
  identifier: string
  kubernetesNamespace: string
  name: string
  description: string
  maxConcurrentBuilds: number
  webConsoleEnabled: boolean
  currentUserRole?: ProjectRoleValue
  /** 仅 getProject 返回：后端按 internal/authz 实时计算的当前用户可执行 Action。 */
  currentUserActions?: string[]
  /** 仅 getProject 返回：部署是否配置了数据卷直传。 */
  volumeTransferEnabled?: boolean
  billingOwnerUserId: string
  billingOwner?: ProjectBillingOwner
  systemKey: string
  deleteStatus: 'active' | 'deleting' | 'delete_failed' | 'deleted' | string
  deleteMessage: string
  deleteStartedAt?: string | null
  deleteFinishedAt?: string | null
  dashboardOrder: number
  lastUsedAt?: string | null
  useCount: number
  createdAt: string
  updatedAt: string
}

export interface ProjectBillingOwner {
  id: string
  email: string
  name: string
  avatarUrl: string
}

export interface ProjectPin extends Project {
  pinnedAt: string
}

export interface ProjectMember {
  id: string
  projectId: string
  userId: string
  role: ProjectRoleValue
  email: string
  name: string
}

export interface ProjectMemberCandidate {
  id: string
  email: string
  name: string
  avatarUrl: string
}

export interface Application {
  id: string
  projectId: string
  identifier: string
  name: string
  icon: string
  deleteStatus: 'active' | 'deleting' | 'delete_failed' | 'deleted' | string
  deleteMessage: string
  /** 删除失败的稳定原因码；前端据此显示本地化文案，deleteMessage 只是诊断原文。 */
  deleteCode: ApplicationDeleteCode
  deleteStartedAt?: string | null
  deleteFinishedAt?: string | null
  deploymentSummary?: ApplicationDeploymentSummary
  /** 仅 includeRuntime=true 且存在启用路由时返回；来自网关配置，不代表连通性。 */
  primaryAccessUrl?: string
  /** 仅 includeRuntime=true 且存在成功发布时返回；是工作流结果，不是实时镜像。 */
  currentRelease?: ApplicationCurrentRelease
  createdAt: string
  updatedAt: string
}

export type ApplicationDeleteCode = '' | 'service_binding_in_use' | 'application.delete_cleanup_failed' | 'application.delete_finalize_failed' | 'application.delete_enqueue_failed'

export interface ApplicationCurrentRelease {
  id: string
  deploymentTargetId: string
  imageRef: string
  deployedAt: string
}

/**
 * 后端统一给出的应用运行结论：只统计已启用且有成功发布的部署配置，停用配置不参与健康判定。
 * 前端只展示，不再自行聚合。
 */
export interface ApplicationDeploymentSummary {
  targetCount: number
  desiredReplicas: number
  readyReplicas: number
  status: LiveObservationStatus | 'not-deployed'
  targets: ApplicationDeploymentTargetSummary[]
}

export interface ApplicationDeploymentTargetSummary {
  id: string
  stage: string
  enabled: boolean
  /** 是否存在成功发布。 */
  deployed: boolean
  desiredReplicas: number
  readyReplicas: number
  status: LiveObservationStatus | 'disabled' | 'not-deployed'
  observationCode?: string
  currentRelease?: ApplicationCurrentRelease
}

export interface ProjectOverview {
  applications: number
  activeReleases: number
  failedReleases: number
  failedReleaseWindowDays: number
  accessRoutes: ProjectOverviewAccessRoutes
}

/** 启用访问入口的网关实时就绪汇总；status 为 unavailable 时不返回 ready，前端不得当作 0。 */
export interface ProjectOverviewAccessRoutes {
  status: 'ready' | 'degraded' | 'not-configured' | 'unavailable'
  ready?: number
  total: number
  observationCode?: 'project_overview.access_routes_not_configured' | 'project_overview.access_routes_not_ready' | 'project_overview.access_routes_unavailable'
  observedAt: string
}

export interface ApplicationTopologyTarget {
  id: string
  name: string
  stage: string
  clusterId: string
  clusterName: string
  namespace: string
}

export interface ApplicationTopologyNode {
  id: string
  kind: string
  name: string
  namespace: string
  status: string
  summary: string
  clusterId: string
  clusterName: string
  deploymentTargetId: string
}

export interface ApplicationTopologyEdge {
  id: string
  source: string
  target: string
  type: string
}

export interface ApplicationTopologyWarning {
  code: string
  deploymentTargetId: string
  deploymentTargetName: string
  clusterId: string
  clusterName: string
}

export interface ApplicationTopology {
  generatedAt: string
  targets: ApplicationTopologyTarget[]
  nodes: ApplicationTopologyNode[]
  edges: ApplicationTopologyEdge[]
  warnings: ApplicationTopologyWarning[]
}

export interface AppTemplateValueDefinition {
  key: string
  label: string
  description: string
  default: string
  required: boolean
  secret: boolean
  autoGenerate: boolean
}

export interface AppTemplateConfigFile {
  path: string
  content: string
}

export type AppTemplateSource = 'builtin' | 'platform'

export type AppTemplateDataVolume
  = | {
    logicalName: string
    sourceType: 'projectVolume'
    mountPath?: string
    devicePath?: string
    readOnly?: boolean
  }
  | {
    logicalName: string
    sourceType: 'emptyDir'
    mountPath: string
    emptyDir?: {
      medium?: '' | 'Memory'
      sizeLimit?: string
    }
  }

/** 多组件模板中的一个组件；安装后各自成为一个应用，应用标识为 `<applicationIdentifier>-<key>`。 */
export interface AppTemplateComponent {
  key: string
  name: string
  image: string
  servicePort: number
  defaultReplicas: number
  defaultCPU: string
  defaultMemory: string
  dataVolumes: AppTemplateDataVolume[]
  dependencies?: string[]
}

export interface AppTemplate {
  id: string
  slug: string
  name: string
  description: string
  category: string
  kind?: 'application' | 'system_component' | string
  systemComponent?: string
  source?: AppTemplateSource
  icon: string
  officialWebsite: string
  officialRepository: string
  popularityWeight: number
  featured: boolean
  image: string
  version: string
  servicePort: number
  defaultReplicas: number
  defaultCPU: string
  defaultMemory: string
  dataVolumes: AppTemplateDataVolume[]
  components: AppTemplateComponent[]
  values: AppTemplateValueDefinition[]
}

export type AppTemplateSummary = Omit<AppTemplate, 'values'> & {
  valueCount: number
  requiredValueCount: number
}

export interface PlatformAppTemplateComponentInput {
  key: string
  name: string
  image: string
  servicePort: number
  defaultReplicas?: number
  defaultCPU?: string
  defaultMemory?: string
  containerCommand?: string
  containerArgs?: string
  fsGroup?: string
  dataVolumes?: AppTemplateDataVolume[]
  env?: Record<string, string>
  secretEnv?: Record<string, string>
  configFiles?: AppTemplateConfigFile[]
  secretFiles?: AppTemplateConfigFile[]
}

export interface PlatformAppTemplateComponent {
  key: string
  name: string
  image: string
  servicePort: number
  defaultReplicas: number
  defaultCPU: string
  defaultMemory: string
  containerCommand: string
  containerArgs: string
  fsGroup: string
  dataVolumes: AppTemplateDataVolume[]
  env: Record<string, string>
  secretEnv: Record<string, string>
  configFiles: AppTemplateConfigFile[]
  secretFiles: AppTemplateConfigFile[]
  dependencies: string[]
}

export interface PlatformAppTemplateWritePayload {
  slug: string
  name: string
  description?: string
  category: string
  icon?: string
  version?: string
  enabled?: boolean
  featured?: boolean
  popularityWeight?: number
  officialWebsite?: string
  officialRepository?: string
  image?: string
  servicePort?: number
  defaultReplicas?: number
  defaultCPU?: string
  defaultMemory?: string
  containerCommand?: string
  containerArgs?: string
  fsGroup?: string
  dataVolumes?: AppTemplateDataVolume[]
  env?: Record<string, string>
  secretEnv?: Record<string, string>
  configFiles?: AppTemplateConfigFile[]
  secretFiles?: AppTemplateConfigFile[]
  components?: PlatformAppTemplateComponentInput[]
  values?: AppTemplateValueDefinition[]
}

export interface PlatformAppTemplateBundle extends PlatformAppTemplateWritePayload {
  schemaVersion?: string
}

export interface PlatformAppTemplateImportPayload {
  overwrite?: boolean
  bundle: PlatformAppTemplateBundle
}

export interface PlatformAppTemplate {
  id: string
  slug: string
  name: string
  description: string
  category: string
  icon: string
  version: string
  isMultiComponent: boolean
  enabled: boolean
  featured: boolean
  popularityWeight: number
  officialWebsite: string
  officialRepository: string
  image: string
  servicePort: number
  defaultReplicas: number
  defaultCPU: string
  defaultMemory: string
  containerCommand: string
  containerArgs: string
  fsGroup: string
  dataVolumes: AppTemplateDataVolume[]
  env: Record<string, string>
  secretEnv: Record<string, string>
  configFiles: AppTemplateConfigFile[]
  secretFiles: AppTemplateConfigFile[]
  components: PlatformAppTemplateComponent[]
  values: AppTemplateValueDefinition[]
  createdBy: string
  createdAt: string
  updatedAt: string
}

export interface AppTemplateInstallation {
  id: string
  templateId: string
  templateVersion: string
  projectId: string
  applicationId: string
  deploymentTargetId: string
  releaseId: string
  valuesSnapshot: string
  createdBy: string
  createdAt: string
  updatedAt: string
}

export interface AppTemplateInstallPayload {
  applicationName: string
  applicationIdentifier: string
  deploymentName: string
  stage: string
  clusterId: string
  imageRef: string
  replicas: number
  cpuRequest: string
  memoryRequest: string
  projectVolumeId?: string
  componentProjectVolumeIds?: Record<string, string>
  installNow: boolean
  provisionAccess?: boolean
  values: Record<string, string>
}

export interface AppTemplateInstalledComponent {
  key: string
  application: Application
  deploymentTarget: DeploymentTarget
  release?: Release
}

export interface AppTemplateInstallResponse {
  installation: AppTemplateInstallation
  application: Application
  deploymentTarget: DeploymentTarget
  release?: Release
  components?: AppTemplateInstalledComponent[]
}

export interface ApplicationDeletionPreview {
  hasPersistentData: boolean
  targets: Array<{
    deploymentTargetId: string
    deploymentTargetName: string
    volumes: Array<{
      bindingId: string
      projectVolumeId: string
      displayName: string
      logicalName: string
      mountPath?: string
      devicePath?: string
      activationState: string
    }>
  }>
}

export interface SystemComponentInstallation {
  id: string
  componentId: string
  componentVersion: string
  runtimeClusterId: string
  projectId: string
  applicationId: string
  deploymentTargetId: string
  releaseId: string
  namespace: string
  status: string
  message: string
  controllerType: string
  mode: string
  config: string
  lastError: string
  runtimeStatus: string
  observationCode?: string
  observedAt?: string | null
  installedBy: string
  createdAt: string
  updatedAt: string
}

export interface SystemComponentInstallPayload {
  clusterId: string
  namespace?: string
  mode?: string
  image?: string
  provisionAccess?: boolean
  apiBaseUrl: string
  traefikMetricsUrl?: string
}

export interface SystemComponentInstallResponse {
  installation: SystemComponentInstallation
  application?: Application
  deploymentTarget?: DeploymentTarget
  release?: Release
}

export interface GatewayTrafficStatus {
  available: boolean
  installed: boolean
  status: string
  componentId: string
  installableTemplateId: string
  observationCode: string
  observedAt?: string | null
  lastReportedAt?: string | null
  lastWindowStart?: string | null
  lastWindowEnd?: string | null
  lastError: string
}

export interface NotificationChannel {
  id: string
  scope?: 'global' | 'project' | 'user' | string
  ownerRef?: string
  projectId: string
  projectIds?: string[]
  ownerUserId: string
  presetId?: string
  name: string
  adapterKind: 'webhook' | 'smtp' | string
  configJson: string
  config?: unknown
  secretSet?: Record<string, boolean>
  canManage?: boolean
  enabled: boolean
  lastDeliveryStatus: string
  lastDeliveryError: string
  lastDeliveredAt?: string | null
  createdBy: string
  createdAt: string
  updatedAt: string
}

export interface NotificationChannelTargetOverride {
  to?: string[]
  cc?: string[]
}

export interface NotificationTemplate {
  id: string
  projectId: string
  name: string
  eventType: string
  adapterKind: 'webhook' | 'smtp' | string
  locale: string
  subjectTemplate: string
  bodyTemplate: string
  jsonBodyTemplate: string
  enabled: boolean
  createdBy: string
  createdAt: string
  updatedAt: string
}

export interface NotificationRuleAdvancedFilter {
  severities?: string[]
  applicationIds?: string[]
  deploymentTargetIds?: string[]
}

export type NotificationRuleFilter = NotificationRuleAdvancedFilter & (
  | { scope: 'projects', projectIds: string[] }
  | { scope: 'all', projectIds?: never }
)

export interface NotificationRule {
  id: string
  projectId: string
  name: string
  eventTypesJson: string
  filterJson: string
  channelIdsJson: string
  channelTargetsJson?: string
  templateId: string
  locale: string
  timeZone?: string
  remindIntervalMinutes?: number
  maxReminders?: number
  notifyOnRecovery?: boolean
  enabled: boolean
  createdBy: string
  createdAt: string
  updatedAt: string
}

export interface NotificationDelivery {
  id: string
  projectId: string
  recipientUserId: string
  eventId: string
  eventType: string
  severity: string
  channelId: string
  channelName?: string
  recipientSummary?: string
  adapterKind: string
  ruleId: string
  ruleName?: string
  templateId: string
  targetOverrideJson?: string
  timeZone?: string
  eventJson?: string
  status: string
  attemptCount: number
  durationMillis: number
  errorMessage: string
  requestSnapshot: string
  responseSnippet: string
  queuedAt: string
  startedAt?: string | null
  finishedAt?: string | null
  createdAt: string
  updatedAt: string
}

export interface NotificationPreset {
  id: string
  name: string
  description: string
  adapterKind: string
  configTemplate: string
  jsonBodyTemplate: string
  secretFields: string[]
  optionalSecretFields?: string[]
}

export interface MailSettings {
  host: string
  port: number
  security: 'none' | 'starttls' | 'tls'
  username: string
  passwordSet: boolean
  fromAddress: string
  fromName: string
  personalEmailCooldownSeconds: number
}

export interface MyNotificationPreferences {
  emailEnabled: boolean
  eventTypes: string[]
}

export type MyNotificationPreset = Pick<NotificationPreset, 'id' | 'name' | 'description' | 'secretFields' | 'optionalSecretFields'>

export interface MyNotificationChannelCreatePayload {
  name: string
  presetId: string
  secrets: Record<string, string>
  enabled: boolean
}

export interface MyNotificationChannelUpdatePayload {
  name: string
  secrets: Record<string, string>
  enabled: boolean
}

export interface MyNotificationChannel {
  id: string
  ownerUserId: string
  presetId?: string
  name: string
  adapterKind: 'webhook'
  config: Record<string, unknown>
  enabled: boolean
  secretSet: Record<string, boolean>
  lastDeliveryStatus: string
  lastDeliveryError: string
  lastDeliveredAt?: string | null
  createdAt: string
  updatedAt: string
}

export interface PlatformEventEntityRef {
  id: string
  name: string
  identifier: string
}

export interface PlatformEventSnapshot {
  id?: string
  type?: string
  severity?: string
  message?: string
  occurredAt?: string
  project?: PlatformEventEntityRef
  application?: PlatformEventEntityRef
  deploymentTarget?: PlatformEventEntityRef
  actor?: { id: string, name: string, email: string }
  build?: Record<string, unknown>
  release?: Record<string, unknown>
  runtime?: Record<string, unknown>
  hook?: Record<string, unknown>
  gateway?: Record<string, unknown>
  certificate?: Record<string, unknown>
  aiDiagnosis?: {
    rootCauseSummary?: string
    confidence?: string
    autoHealSummary?: string
    proposedActionSummary?: string
    suggestions?: string[]
    circuitBreakerTripped?: boolean
  }
}

export interface PlatformEvent {
  id: string
  type: string
  category: string
  severity: 'info' | 'warning' | 'error' | string
  status: 'in_progress' | 'succeeded' | 'failed' | 'canceled' | string
  projectId: string
  applicationId: string
  deploymentTargetId: string
  resourceType: string
  resourceId: string
  /** Current display name resolved by the server; empty when unavailable, so callers fall back to resourceId. */
  resourceName: string
  actorId: string
  resourceOwnerUserId: string
  summaryKey: string
  message: string
  correlationId: string
  traceId: string
  occurredAt: string
  createdAt: string
  detail: PlatformEventSnapshot
  links: Record<string, string>
  deliveryCount: number
}

export interface PlatformEventCatalogEntry {
  type: string
  category: string
  defaultSeverity: string
  recommendedNotify: boolean
}

export interface DashboardEntityRef {
  id: string
  name: string
  identifier: string
}

export interface DashboardActivity {
  id: string
  type: string
  category: string
  severity: string
  status: string
  message: string
  project?: DashboardEntityRef
  application?: DashboardEntityRef
  deploymentTarget?: DashboardEntityRef
  resourceType: string
  resourceId: string
  links: Record<string, string>
  occurredAt: string
}

export interface DashboardProjectShortcut {
  id: string
  name: string
  identifier: string
  description: string
  pinned: boolean
  applicationCount: number
  latestActivity?: DashboardActivity | null
}

export interface DashboardAttentionItem {
  key: string
  category: string
  severity: string
  occurrences: number
  latest: DashboardActivity
}

export interface DashboardReadinessItem {
  status: string
  available: number
  total: number
}

export interface DashboardReadiness {
  clusters: DashboardReadinessItem
  registries: DashboardReadinessItem
}

export interface DashboardOverview {
  generatedAt: string
  summary: {
    projects: number
    applications: number
    activeBuilds: number
    activeReleases: number
    attentionItems: number
    healthyClusters: number
    totalClusters: number
  }
  projects: DashboardProjectShortcut[]
  attention: DashboardAttentionItem[]
  activities: DashboardActivity[]
  /** 快捷项目空间内每个应用各自的最近事件，不受全局最近活动条数限制。 */
  applicationActivities: DashboardActivity[]
  readiness: DashboardReadiness
}

export interface PlatformEventListParams extends PaginationParams {
  visibility?: ResultVisibility
  projectId?: string
  projectIds?: string[]
  applicationId?: string
  applicationIds?: string[]
  deploymentTargetId?: string
  deploymentTargetIds?: string[]
  category?: string
  categories?: string[]
  type?: string
  types?: string[]
  severity?: string
  severities?: string[]
  status?: string
  statuses?: string[]
  dateFrom?: string
  dateTo?: string
}

export interface NotificationChannelListParams extends PaginationParams {
  projectId?: string
  scope?: 'global' | 'project' | string
}

export interface NotificationDeliveryListParams extends PaginationParams {
  status?: string
  eventType?: string
  channelId?: string
  ruleId?: string
  eventId?: string
  projectId?: string
}

export interface NotificationChannelPayload {
  name: string
  scope?: 'global' | 'project'
  projectIds?: string[]
  presetId?: string
  adapterKind: string
  config?: unknown
  secrets?: Record<string, string>
  enabled: boolean
}

export interface NotificationChannelDraftTestPayload {
  channelId?: string
  scope?: 'global' | 'project'
  presetId?: string
  adapterKind: string
  config?: unknown
  secrets?: Record<string, string>
  testRecipient?: string
}

export interface NotificationTemplatePayload {
  name: string
  eventType: string
  adapterKind: string
  locale: string
  subjectTemplate: string
  bodyTemplate: string
  jsonBodyTemplate: string
  enabled: boolean
}

export interface NotificationRulePayload {
  name: string
  eventTypes: string[]
  filter: NotificationRuleFilter
  channelIds: string[]
  channelTargets?: Record<string, NotificationChannelTargetOverride>
  templateId?: string
  locale?: string
  timeZone?: string
  remindIntervalMinutes?: number
  maxReminders?: number
  notifyOnRecovery?: boolean
  enabled: boolean
}

export interface GitProvider {
  id: string
  type: 'github' | 'gitea' | 'gitlab'
  name: string
  baseUrl: string
  scope: 'global' | 'project' | 'user'
  ownerRef: string
  projectIds: string[]
  authType: 'oauth' | 'github-app' | 'pat'
  clientId: string
  clientSecretSet: boolean
  oauthReady?: boolean
  enabled: boolean
  createdAt: string
}

export interface GitAccount {
  id: string
  userId: string
  providerId: string
  scope: 'global' | 'project' | 'user'
  ownerRef: string
  projectIds: string[]
  externalUserId: string
  username: string
  avatarUrl: string
  scopes: string
  accessTokenSet: boolean
  refreshTokenSet: boolean
  status: LiveObservationStatus
  observationCode?: string
  observedAt?: string | null
  canManage?: boolean
  createdAt: string
}

export interface RepositoryBinding {
  id: string
  projectId: string
  applicationId: string
  gitProviderId: string
  gitAccountId: string
  owner: string
  repo: string
  cloneUrl: string
  defaultBranch: string
  webhookEnabled: boolean
  webhookStatus: LiveObservationStatus
  webhookObservationCode?: string
  webhookObservedAt?: string | null
  webhookId: string
  webhookCallbackUrl: string
  lastEvent: string
  lastCommitSha: string
  lastWebhookAt?: string
  providerName?: string
  providerType?: GitProvider['type']
  accountUsername?: string
  accountOwnerEmail?: string
  accountOwnerName?: string
  applicationName?: string
  createdAt: string
}

export type RepositoryBindingPayload = Pick<RepositoryBinding, 'applicationId' | 'gitAccountId' | 'owner' | 'repo' | 'cloneUrl' | 'defaultBranch'> & {
  autoConfigureWebhook?: boolean
}

export interface GitRepository {
  owner: string
  name: string
  fullName: string
  cloneUrl: string
  defaultBranch: string
  private: boolean
  source: 'accessible' | 'public'
}

export interface GitBranch {
  name: string
  sha: string
}

export interface GitRepositoryBuildOptions {
  dockerfiles: string[]
  directories: string[]
  detectedFiles: string[]
  recommendedTemplateIds: string[]
  exposedPorts?: Record<string, number[]>
  strategy: string
  truncated: boolean
  durationMs: number
}

export interface BuildTemplateParameter {
  key: string
  type: 'select' | 'command' | 'path' | 'identifier' | 'port' | string
  required: boolean
  defaultValue: string
  options?: string[]
}

export interface BuildTemplate {
  id: string
  version: string
  runtime: string
  category: string
  defaultServicePort: number
  parameters: BuildTemplateParameter[]
}

export interface BuildTemplatePreview {
  templateId: string
  version: string
  values: Record<string, string>
  dockerfile: string
  checksum: string
}

export interface ArtifactRegistry {
  id: string
  name: string
  provider: 'harbor' | 'dockerhub' | 'gitea-registry' | 'generic-oci'
  endpoint: string
  namespace: string
  scope: 'global' | 'project' | 'user'
  ownerRef: string
  projectIds: string[]
  defaultProjectIds: string[]
  credentialSet: boolean
  isDefault: boolean
  capabilities: string[]
  status?: LiveObservationStatus
  observationCode?: string
  lastCheckedAt?: string | null
  canManage?: boolean
  createdBy: string
  createdAt: string
}

export type ArtifactRegistryPayload = Omit<ArtifactRegistry, 'id' | 'namespace' | 'credentialSet' | 'defaultProjectIds' | 'status' | 'observationCode' | 'lastCheckedAt' | 'canManage' | 'createdBy' | 'createdAt'>

export interface RegistryCredential {
  id: string
  registryId: string
  name: string
  username: string
  usage: 'push-pull' | 'push' | 'pull'
  scope: 'global' | 'project' | 'user'
  ownerRef: string
  projectIds: string[]
  repositoryTemplate: string
  tagTemplate: string
  passwordSet: boolean
  tokenSet: boolean
  canManage?: boolean
  createdAt: string
}

export interface RegistryImageTemplateDefault {
  targetImageRef: string
  targetRepository: string
  targetTag: string
}

export interface RegistryTestResult {
  success: boolean
  statusCode: number
  message: string
  endpoint: string
}

export interface ContainerImage {
  id: string
  projectId: string
  applicationId: string
  registryId: string
  repository: string
  tag: string
  digest: string
  imageRef: string
  sourceCommit: string
  buildRunId: string
  sourceType: 'build' | 'manual-image'
  scanStatus: 'unknown' | 'pending' | 'scanning' | 'passed' | 'failed'
  createdBy: string
  createdAt: string
}

export interface RegistryRepositoryItem {
  name: string
  description: string
  private: boolean
}

export interface RegistryTagItem {
  name: string
  digest: string
}

export interface ReleaseImageCandidate {
  key: string
  source: 'registry' | 'build' | 'target' | string
  label: string
  imageRef: string
  buildRunId: string
  tag: string
  digest: string
  sourceCommit: string
  createdAt: string
}

export interface ReleaseImageCandidates {
  items: ReleaseImageCandidate[]
  registryAvailable: boolean
  registryError: string
  fallbackUsed: boolean
}

export interface BuildVariableSet {
  id: string
  name: string
  scope: 'global' | 'project' | 'user'
  ownerRef: string
  projectIds: string[]
  variables: string | Record<string, string>
  variableCount: number
  canInspectVariables?: boolean
  secrets: Record<string, boolean>
  enabled: boolean
  createdBy: string
  createdAt: string
}

export type BuildVariableSetPayload = Omit<BuildVariableSet, 'id' | 'createdBy' | 'createdAt' | 'secrets' | 'variableCount' | 'canInspectVariables'> & {
  secrets: Record<string, string>
}

export type BuildEnvironmentScope = 'global' | 'application' | 'deployment'

export interface BuildEnvironmentConfig {
  scope: BuildEnvironmentScope
  scopeRef: string
  variables: Record<string, string>
  secrets: Record<string, boolean>
}

export interface BuildEnvironmentConfigParams {
  scope: BuildEnvironmentScope
  projectId?: string
  applicationId?: string
  deploymentTargetId?: string
}

export interface BuildEnvironmentConfigPayload {
  variables: Record<string, string>
  secrets: Record<string, string>
}

export interface RuntimeEnvironmentVariableInput {
  key: string
  valueMode: 'public'
  value: string
}

/** 部署配置统一键值表的一行：public 是完整期望集合；secret 只携带显式操作，未列出的已有密钥保持不变。 */
export interface DeploymentRuntimeEnvironmentVariableInput {
  key: string
  valueMode: 'public' | 'secret'
  value?: string
  secretOperation?: 'set' | 'generate' | 'clear'
  generation?: { length?: number, encoding?: 'base64' | 'hex' | 'alphanumeric' | 'numeric' }
}

export interface RuntimeEnvironmentVariable {
  key: string
  valueMode: 'public' | 'secret'
  value?: string
  configured: boolean
}

export interface ProjectRuntimeConfigSet {
  id: string
  projectId: string
  name: string
  environmentVariables: RuntimeEnvironmentVariable[]
  configFiles: string
  secretFilesSet: boolean
  enabled: boolean
  deleteStatus: 'active' | 'deleting' | 'delete_failed' | 'deleted' | string
  deleteMessage: string
  createdBy: string
  createdAt: string
  affectedDeploymentTargetCount?: number
}

export type RuntimeConfigRefMode = 'live' | 'snapshot'

export interface DeploymentRuntimeConfigRef {
  setId: string
  mode: RuntimeConfigRefMode
}

export type ProjectRuntimeConfigSetPayload = Omit<ProjectRuntimeConfigSet, 'id' | 'projectId' | 'createdBy' | 'createdAt' | 'environmentVariables' | 'secretFilesSet' | 'deleteStatus' | 'deleteMessage'> & {
  environmentVariables: RuntimeEnvironmentVariableInput[]
  secretFiles?: string
}

export type HookPhase = 'prePull' | 'postPull' | 'preBuild' | 'postBuild' | 'prePush' | 'postPush' | 'preDeployment' | 'postDeployment'

export interface ProjectHookConfig {
  id: string
  projectId: string
  name: string
  script: string
  shell: 'sh' | 'bash'
  timeoutSeconds: number
  failurePolicy: 'fail' | 'ignore'
  createdBy: string
  createdAt: string
  updatedAt: string
}

export type ProjectHookConfigPayload = Omit<ProjectHookConfig, 'id' | 'projectId' | 'createdBy' | 'createdAt' | 'updatedAt'>

/** 构建失败、超时或取消时后端写入的稳定原因码；前端按码映射本地化文案。 */
export type BuildFailureCode
  = | 'canceled_by_user'
    | 'superseded'
    | 'timeout'
    | 'queue_timeout'
    | 'dispatch_failed'
    | 'project_unavailable'
    | 'deployment_target_unavailable'
    | 'cluster_unavailable'
    | 'capacity_check_failed'
    | 'namespace_failed'
    | 'task_resolve_failed'
    | 'job_start_failed'
    | 'job_failed'
    | 'observation_failed'
    | 'internal_error'

/** 发布失败或取消时后端写入的稳定原因码。 */
export type ReleaseFailureCode
  = | 'canceled_by_user'
    | 'timeout'
    | 'dispatch_failed'
    | 'project_unavailable'
    | 'application_unavailable'
    | 'deployment_target_unavailable'
    | 'namespace_failed'
    | 'service_binding_failed'
    | 'preflight_failed'
    | 'volume_not_ready'
    | 'runtime_config_failed'
    | 'pre_hook_failed'
    | 'dependencies_failed'
    | 'apply_failed'
    | 'rollout_failed'
    | 'rollout_timeout'
    | 'volume_mount_failed'
    | 'post_hook_failed'
    | 'superseded'
    | 'internal_error'

export interface BuildRun {
  id: string
  projectId: string
  applicationId: string
  deploymentTargetId: string
  buildVariableSetIds: string | string[]
  status: 'queued' | 'running' | 'succeeded' | 'failed' | 'canceled' | 'timeout'
  failureCode: '' | BuildFailureCode
  triggerType: 'manual' | 'webhook' | 'push' | 'tag' | 'api' | 'retry'
  sourceBranch: string
  sourceTag: string
  sourceCommit: string
  buildDefinitionMode: 'repository_dockerfile' | 'template'
  buildTemplateId: string
  buildTemplateVersion: string
  buildTemplateValues: string
  buildTemplateChecksum: string
  dockerfilePath: string
  buildContext: string
  buildDirectory: string
  buildArgs: string
  buildEnvironmentId: string
  buildCpuRequest: string
  buildMemoryRequest: string
  buildTimeoutSeconds: number
  targetRegistryId: string
  targetImageRef?: string
  targetRepository: string
  targetTag: string
  imageRef: string
  imageDigest: string
  startedAt?: string
  finishedAt?: string
  createdBy: string
  triggeredByName: string
  triggeredByEmail: string
  sourceAuthorName: string
  /** 来源提交的完整消息；旧构建或尚未检出时为空。 */
  sourceCommitMessage: string
  sourceAuthorEmail: string
  aiDiagnosis?: AIDeliveryDiagnosisView
  createdAt: string
}

export interface DeploymentTargetHookBinding {
  id?: string
  projectId?: string
  applicationId?: string
  deploymentTargetId?: string
  hookConfigId: string
  phase: HookPhase
  runOrder: number
  createdAt?: string
  updatedAt?: string
}

export interface DeploymentDataVolumeInput {
  logicalName: string
  sourceType: 'projectVolume' | 'emptyDir'
  projectVolumeId?: string
  mountPath?: string
  devicePath?: string
  readOnly?: boolean
  emptyDir?: {
    medium?: '' | 'Memory'
    sizeLimit?: string
  }
}

export interface DeploymentDataVolume extends DeploymentDataVolumeInput {
  bindingId: string
  activationState: 'reserved' | 'active' | 'release_pending' | 'error' | string
  readOnly: boolean
}

/** 同一部署配置有多个构建待执行时的处理方式：按顺序排队、取消进行中的旧构建或并行执行。 */
export type BuildConcurrencyPolicy = 'queue' | 'cancel_in_progress' | 'parallel'

export interface DeploymentTarget {
  id: string
  projectId: string
  applicationId: string
  name: string
  stage: string
  kubernetesName: string
  clusterId: string
  /** 后端统一解析出的本次生效集群；空串表示没有可用集群。前端不得自行推断默认集群。 */
  effectiveClusterId: string
  workloadType: 'Deployment' | 'StatefulSet' | string
  replicas: number
  previousReplicas?: number
  cpuRequest: string
  memoryRequest: string
  imagePullPolicy: '' | 'IfNotPresent' | 'Always' | 'Never' | string
  containerCommand: string
  containerArgs: string
  lifecycle: string
  initContainers: string
  sidecarContainers: string
  readinessProbe: string
  livenessProbe: string
  startupProbe: string
  runAsUser: string
  runAsGroup: string
  fsGroup: string
  fsGroupChangePolicy: '' | 'OnRootMismatch' | 'Always' | string
  readOnlyRootFilesystem: boolean
  internalOnly?: boolean
  capabilityDrop: string
  nodeSelector: string
  tolerations: string
  affinity: string
  topologySpreadConstraints: string
  priorityClassName: string
  serviceAnnotations: string
  serviceSessionAffinity: '' | 'None' | 'ClientIP' | string
  autoScalingEnabled: boolean
  autoScalingMinReplicas: number
  autoScalingMaxReplicas: number
  autoScalingCpuPercent: number
  autoScalingMemoryPercent: number
  autoScalingBehavior: string
  servicePorts: DeploymentServicePort[]
  sourceType: 'repository' | 'image'
  repositoryBindingId: string
  buildDefinitionMode: 'repository_dockerfile' | 'template'
  buildTemplateId: string
  buildTemplateVersion: string
  buildTemplateValues: string
  dockerfilePath: string
  buildContext: string
  buildDirectory: string
  buildArgs: string
  buildEnvironmentId: string
  buildCpuRequest: string
  buildMemoryRequest: string
  buildTimeoutSeconds: number
  targetRegistryId: string
  targetRepository: string
  targetTag: string
  targetImageRef?: string
  imageRef: string
  buildVariableSetIds: string[]
  buildHooksEnabled: boolean
  buildHookBindings: DeploymentTargetHookBinding[]
  autoDeploy: boolean
  buildConcurrencyPolicy: BuildConcurrencyPolicy
  branchPattern: string
  tagPattern: string
  runtimeConfigRefs: DeploymentRuntimeConfigRef[]
  environmentVariables: RuntimeEnvironmentVariable[]
  configFiles: string
  secretFilesSet: boolean
  dataVolumes: DeploymentDataVolume[]
  requireApproval: boolean
  webConsoleEnabled: boolean | null
  enabled: boolean
  status: string
  observationCode?: string
  lastCheckedAt?: string | null
  desiredReplicas: number
  updatedReplicas: number
  readyReplicas: number
  availableReplicas: number
  deleteStatus: 'active' | 'deleting' | 'delete_failed' | 'deleted' | string
  deleteMessage: string
  /** 删除失败的稳定原因码；前端据此显示本地化文案，deleteMessage 只是诊断原文。 */
  deleteCode: DeploymentTargetDeleteCode
  deleteStartedAt?: string | null
  deleteFinishedAt?: string | null
  createdBy: string
  createdAt: string
}

export type DeploymentTargetDeleteCode = '' | 'service_binding_in_use' | 'deployment_target.delete_cleanup_failed' | 'deployment_target.delete_finalize_failed' | 'deployment_target.delete_enqueue_failed'

export interface DeploymentServicePort {
  name: string
  port: number
  appProtocol?: string
}

export interface DeploymentTargetPodMetrics {
  podName: string
  cpuUsageMilli: number
  /** Omitted when replicaCpuLimitMilli is 0. */
  cpuUsagePercent?: number
  memoryUsageBytes: number
  /** Omitted when replicaMemoryLimitBytes is 0. */
  memoryUsagePercent?: number
}

export interface DeploymentTargetMetrics {
  available: boolean
  status: 'ready' | 'unavailable'
  reason?: string
  configuredReplicas: number
  desiredReplicas: number
  readyReplicas: number
  availableReplicas: number
  podCount: number
  containerCount: number
  /** Usage, request floor and limit are summed over every container of every desired replica. */
  cpuUsageMilli: number
  cpuRequestMilli: number
  /** 0 when any container has no CPU limit. */
  cpuLimitMilli: number
  /** Omitted when cpuLimitMilli is 0. */
  cpuUsagePercent?: number
  memoryUsageBytes: number
  memoryRequestBytes: number
  /** 0 when any container has no memory limit. */
  memoryLimitBytes: number
  /** Omitted when memoryLimitBytes is 0. */
  memoryUsagePercent?: number
  replicaCpuRequestMilli: number
  replicaCpuLimitMilli: number
  replicaMemoryRequestBytes: number
  replicaMemoryLimitBytes: number
  pods?: DeploymentTargetPodMetrics[]
  updatedAt: string
}

export interface DeploymentTargetRuntimeSecretsPayload {
  items: Array<{
    key: string
    valueMode: 'secret'
    operation: 'set' | 'generate' | 'clear'
    value?: string
    generation?: { length?: number, encoding?: 'base64' | 'hex' | 'alphanumeric' | 'numeric' }
  }>
}

export interface RuntimeSecretMutationResponse {
  configuredKeys: string[]
  generatedKeys: string[]
  clearedKeys: string[]
  environmentVariables: RuntimeEnvironmentVariable[]
}

export type DeploymentTargetPayload = Omit<DeploymentTarget, 'id' | 'projectId' | 'applicationId' | 'kubernetesName' | 'effectiveClusterId' | 'createdBy' | 'createdAt' | 'buildVariableSetIds' | 'runtimeConfigRefs' | 'environmentVariables' | 'secretFilesSet' | 'dataVolumes' | 'status' | 'observationCode' | 'lastCheckedAt' | 'desiredReplicas' | 'updatedReplicas' | 'readyReplicas' | 'availableReplicas' | 'deleteStatus' | 'deleteMessage' | 'deleteCode' | 'deleteStartedAt' | 'deleteFinishedAt'> & {
  buildVariableSetIds: string[]
  buildVariables?: Record<string, string>
  buildSecrets?: Record<string, string>
  runtimeConfigRefs: DeploymentRuntimeConfigRef[]
  environmentVariables: DeploymentRuntimeEnvironmentVariableInput[]
  secretFiles?: string
  dataVolumes: DeploymentDataVolumeInput[]
}

export interface DeploymentBundleReferenceDescriptor {
  name?: string
  type?: string
  scope?: string
  owner?: string
  repository?: string
  namespace?: string
  mode?: string
  phase?: string
  runOrder?: number
  logicalName?: string
  mountPath?: string
  devicePath?: string
  readOnly?: boolean
  accessMode?: string
  volumeMode?: string
  storageClassName?: string
  clusterName?: string
}

export interface DeploymentBundleReference {
  key: string
  kind: 'repositoryBinding' | 'runtimeCluster' | 'artifactRegistry' | 'buildVariableSet' | 'runtimeConfigSet' | 'hookConfig' | 'projectVolume'
  required: boolean
  usage: string
  source: DeploymentBundleReferenceDescriptor
}

export interface DeploymentBundleSecretRequirement {
  key: string
  target: 'build' | 'runtimeEnv' | 'runtimeFile'
  name?: string
  path?: string
}

export interface DeploymentTargetBundle {
  schemaVersion: 1
  kind: 'luna-devops.deployment-target'
  exportedAt: string
  configuration: DeploymentTargetPayload
  references: DeploymentBundleReference[]
  secretRequirements: DeploymentBundleSecretRequirement[]
  omissions: string[]
}

export interface DeploymentBundleReferenceCandidate {
  id: string
  name: string
  description?: string
  matched: boolean
  compatible: boolean
}

export interface DeploymentBundleReferenceCandidatePage extends PaginatedResponse<DeploymentBundleReferenceCandidate> {}

export interface DeploymentBundleReferenceCandidateListRequest {
  reference: DeploymentBundleReference
}

export interface DeploymentBundleReferenceResolution extends DeploymentBundleReference {
  status: 'resolved' | 'missing' | 'ambiguous' | 'forbidden' | 'incompatible'
  resolvedId?: string
  candidates: DeploymentBundleReferenceCandidate[]
  candidateCount: number
  truncated: boolean
  code?: string
}

export interface DeploymentTargetBundlePreviewRequest {
  bundle: DeploymentTargetBundle
  mappings?: Record<string, string>
  overrides?: { name?: string, stage?: string }
}

export interface DeploymentTargetBundleImportRequest extends DeploymentTargetBundlePreviewRequest {
  digest: string
  secretValues?: Record<string, string>
}

export interface DeploymentTargetBundlePreview {
  digest: string
  status: 'ready' | 'requires_mapping' | 'invalid'
  summary: { name: string, stage: string, sourceType: 'repository' | 'image' }
  references: DeploymentBundleReferenceResolution[]
  secretRequirements: DeploymentBundleSecretRequirement[]
  warnings: string[]
}

export interface DeploymentTargetConfigInferenceInput {
  repositoryBindingId: string
  ref?: string
  subpath?: string
  stage?: string
}

export interface InferredBuildArg {
  key: string
  value: string
}

export interface InferredServicePort {
  name: string
  port: number
  appProtocol: string
}

export interface InferredEnvironmentVariable {
  key: string
  secret: boolean
  placeholder: string
}

export interface DeploymentTargetConfigInferenceOutput {
  summary: string
  confidence: 'high' | 'medium' | 'low'
  buildDefinitionMode: 'repository_dockerfile' | 'template'
  dockerfilePath: string
  buildContext: string
  buildDirectory: string
  buildTemplateId: string
  buildTemplateVersion: string
  buildTemplateValues: Record<string, string>
  buildArgs: InferredBuildArg[]
  servicePorts: InferredServicePort[]
  environmentVariables: InferredEnvironmentVariable[]
  cpuRequest: string
  memoryRequest: string
  containerCommand: string[]
  containerArgs: string[]
  notes: string[]
  inspectedFiles: string[]
}

export type ApplicationPayload = Pick<Application, 'name' | 'identifier' | 'icon'>

export interface BuildJob {
  id: string
  buildRunId: string
  projectId: string
  status: string
  failureCode: '' | BuildFailureCode
  message: string
  /** 执行中已完成的 Dockerfile 指令步骤数；多阶段构建的总数会随新阶段开始而增加。 */
  stepsCompleted: number
  stepsTotal: number
  /** 最近开始的 Dockerfile 指令，例如 `[runner 5/8] RUN pnpm build`；已脱敏，超长时以省略号截断。 */
  currentStep: string
  logRef: string
  attempts: number
  executorId?: string
  executorName?: string
  startedAt?: string
  finishedAt?: string
  createdAt: string
}

export interface RuntimeCluster {
  id: string
  name: string
  endpoint: string
  scope: 'global' | 'project' | 'user'
  ownerRef: string
  projectIds: string[]
  kubeconfig?: string
  kubeconfigSet: boolean
  isDefault: boolean
  maxConcurrentBuilds: number
  cpuRequestPercent: number
  memoryRequestPercent: number
  cpuLimitPercent: number
  memoryLimitPercent: number
  gatewayDomainSuffixes: string[]
  gatewayPublicScheme: 'http' | 'https'
  gatewayPublicPort: number
  gatewayControllerType: 'traefik' | 'generic'
  gatewayClassName: string
  gatewayName: string
  gatewayNamespace: string
  gatewayHttpListenerName: string
  gatewayHttpListenerPort: number
  gatewayHttpsListenerName: string
  gatewayHttpsListenerPort: number
  gatewayTlsSecretName: string
  gatewayTlsSecretNamespace: string
  gatewayCertIssuerKind: 'ClusterIssuer' | 'Issuer'
  gatewayCertIssuerName: string
  gatewayCertificateNamespace: string
  gatewayWildcardCertEnabled: boolean
  gatewayWildcardCertDomain: string
  gatewayWildcardCertSecretName: string
  gatewayExternalTLSMode: 'none' | 'gateway' | 'upstream'
  gatewayExternalCertScope?: 'platform' | 'cluster' | 'disabled'
  gatewayExternalCertBaseUrl?: string
  gatewayExternalCertSecretSet?: boolean
  gatewayExternalCertTimeoutSeconds?: number
  gatewayForwardAuthBaseUrl?: string
  gatewayForwardedHeadersMode: 'preserve' | 'overwrite' | 'none'
  gatewayTrustedProxyCIDRs: string
  networkBlockedCIDRs: string
  networkGatewayNamespace: string
  buildEgressMode: 'restricted' | 'permissive'
  buildPrivateEgressCIDRs: string
  buildPrivateEgressPorts: string
  networkPolicyEnforcement?: RuntimeClusterNetworkPolicyEnforcement
  networkPolicyProbeCode?: string
  networkPolicyProbedAt?: string | null
  gatewayDefaultRequestHeaders: string
  gatewayDefaultResponseHeaders: string
  status: string
  observationCode?: string
  deleteStatus?: 'active' | 'deleting' | 'delete_failed' | 'deleted' | string
  deleteStartedAt?: string | null
  deleteFinishedAt?: string | null
  deleteObservationCode?: string
  lastCheckedAt?: string | null
  createdBy: string
  createdAt: string
}

export type ProjectNetworkIngressMode = 'isolated' | 'dependencies'
export type ProjectNetworkEgressMode = 'internet' | 'allowlist' | 'none'

export type EgressExceptionProtocol = 'tcp' | 'udp' | 'any'

export interface EgressExceptionGrant {
  projectId: string
  deploymentTargetIds: string[]
  includeBuilds: boolean
}

export interface EgressExceptionPayload {
  name: string
  cidr: string
  ports: string
  protocol: EgressExceptionProtocol
  reason: string
  grants: EgressExceptionGrant[]
}

export interface EgressException extends Omit<EgressExceptionPayload, 'grants'> {
  /** providedShares 是该项目空间对外提供的跨项目共享数，大于 0 时例外可能被共享服务当作跳板。 */
  grants: Array<EgressExceptionGrant & { projectName: string, providedShares: number }>
  id: string
  runtimeClusterId: string
  createdBy: string
  createdAt: string
  updatedAt: string
}

export interface ProjectEgressException {
  id: string
  runtimeClusterId: string
  name: string
  cidr: string
  ports: string
  protocol: EgressExceptionProtocol
  reason: string
  deploymentTargetIds: string[]
  includeBuilds: boolean
}

export interface ProjectNetworkPolicyPayload {
  ingressMode: ProjectNetworkIngressMode
  egressMode: ProjectNetworkEgressMode
  egressAllowlist: string
}

export interface ProjectNetworkPolicy extends ProjectNetworkPolicyPayload {
  egressExceptions: ProjectEgressException[]
}

export type NetworkServiceShareDirection = 'provided' | 'consumed'
export type NetworkServiceShareStatus = 'pending_acceptance' | 'pending_approval' | 'active'

export interface NetworkServiceSharePayload {
  deploymentTargetId: string
  consumerProjectIdentifier: string
}

/** 跨项目共享：提供方把一个部署配置开放给使用方项目空间，只打通网络，不注入凭据。 */
export interface NetworkServiceShare {
  id: string
  providerProjectId: string
  providerProjectName: string
  deploymentTargetId: string
  deploymentTargetName: string
  applicationName: string
  /** 提供方部署配置当前所在集群；双方都部署在这个集群时共享才可达。 */
  runtimeClusterId: string
  runtimeClusterName: string
  consumerProjectId: string
  consumerProjectName: string
  address: string
  status: NetworkServiceShareStatus
  approvalRequired: boolean
  acceptedAt: string | null
  approvedAt: string | null
  createdAt: string
}

export type RuntimeClusterNetworkPolicyEnforcement = 'verified' | 'unsupported' | 'unknown'

export interface RuntimeClusterNetworkPolicyObservation {
  clusterId: string
  status: 'ready' | 'degraded' | 'unavailable'
  observationCode?: string
  observedAt: string
  namespaceCount: number
  syncedCount: number
  driftedCount: number
  enforcement: RuntimeClusterNetworkPolicyEnforcement
  enforcementCode?: string
  probedAt?: string
}

export type RuntimeClusterPressureLevel = 'idle' | 'light' | 'moderate' | 'heavy' | 'full' | 'unavailable'

export interface RuntimeClusterPressureResource {
  requests: number
  allocatable: number
  usage?: number
  requestPercent: number
  usagePercent?: number
}

export interface RuntimeClusterPressure {
  clusterId: string
  status: 'ready' | 'unavailable'
  pressureLevel: RuntimeClusterPressureLevel
  pressureScore?: number
  observationCode?: string
  observedAt: string
  details?: {
    cpu: RuntimeClusterPressureResource
    memory: RuntimeClusterPressureResource
    nodeCount: number
    podCount: number
    metricsAvailable: boolean
  }
}

export type RuntimeClusterResourceCategory = 'namespaces' | 'workloads' | 'services' | 'configs' | 'storage'

export type RuntimeClusterResourceKind
  = | 'Namespace'
    | 'Deployment'
    | 'StatefulSet'
    | 'Pod'
    | 'HorizontalPodAutoscaler'
    | 'Service'
    | 'HTTPRoute'
    | 'Gateway'
    | 'ConfigMap'
    | 'Secret'
    | 'PersistentVolumeClaim'

export interface ClusterResource {
  id: string
  kind: RuntimeClusterResourceKind
  name: string
  namespace: string
  status: string
  summary: string
  projectId: string
  applicationId: string
  deploymentTargetId: string
  releaseId: string
  routeId: string
  projectName: string
  applicationName: string
  deploymentTargetName: string
  labels: Record<string, string>
  createdAt: string
  updatedAt: string
  children?: ClusterResource[]
}

export interface ClusterResourceEvent {
  id: string
  type: string
  reason: string
  message: string
  source: string
  count: number
  firstSeen: string
  lastSeen: string
}

export interface ClusterResourceYAML {
  yaml: string
}

export interface RuntimeClusterResourceListParams extends PaginationParams {
  resourceCategory: RuntimeClusterResourceCategory
  namespace?: string
  projectId?: string
  visibility?: ResultVisibility
  applicationId?: string
  deploymentTargetId?: string
}

export interface Release {
  id: string
  projectId: string
  applicationId: string
  deploymentTargetId: string
  buildRunId: string
  imageRef: string
  forceImagePull: boolean
  type: 'deploy' | 'rollback'
  status: 'pending' | 'running' | 'succeeded' | 'failed' | 'canceled'
  failureCode: '' | ReleaseFailureCode
  revision: number
  rollbackFromId: string
  message: string
  startedAt?: string
  finishedAt?: string
  createdBy: string
  aiDiagnosis?: AIDeliveryDiagnosisView
  createdAt: string
}

export interface AIProposedAction {
  toolName: string
  arguments: Record<string, unknown>
  summary: string
}

export interface AIDeliveryDiagnosisView {
  id: string
  subjectType: 'build_run' | 'release'
  subjectId: string
  status: 'running' | 'succeeded' | 'failed'
  failureCode: string
  rootCauseSummary: string
  confidence: 'high' | 'medium' | 'low'
  suggestions: string[]
  proposedAction?: AIProposedAction
  errorCode?: string
  createdAt: string
  finishedAt?: string | null
  billedUserId?: string
  deploymentTargetId?: string
}

export type AISelfHealMode = 'suggest_only' | 'auto_l1' | 'auto_l2'

export interface ProjectAIAutomationConfig {
  projectId: string
  deliveryDiagnosisEnabled: boolean
  deliveryBillingUserId: string
  deliveryBillingUserName: string
  deliveryCooldownSeconds: number
  deliveryDailyLimit: number
  runtimeDiagnosisEnabled: boolean
  runtimeBillingUserId: string
  runtimeBillingUserName: string
  runtimeCooldownSeconds: number
  runtimeDailyLimit: number
  selfHealMode: AISelfHealMode
  stageSelfHealModes: Record<string, AISelfHealMode>
  allowedAutoHealTools: string[]
  maxConsecutiveAutoHeals: number
  circuitBreakerWindowSeconds: number
  updatedBy: string
  updatedAt: string
}

export interface UpdateProjectAIAutomationConfigInput {
  deliveryDiagnosisEnabled?: boolean
  deliveryBillingUserId?: string
  deliveryCooldownSeconds?: number
  deliveryDailyLimit?: number
  runtimeDiagnosisEnabled?: boolean
  runtimeBillingUserId?: string
  runtimeCooldownSeconds?: number
  runtimeDailyLimit?: number
  selfHealMode?: AISelfHealMode
  stageSelfHealModes?: Record<string, AISelfHealMode>
  allowedAutoHealTools?: string[]
  maxConsecutiveAutoHeals?: number
  circuitBreakerWindowSeconds?: number
}

export type ProjectAIDiagnosisCategory = 'delivery' | 'runtime'
export type ProjectAIDiagnosisSubjectType = 'build_run' | 'release' | 'runtime_incident'
export type ProjectAIDiagnosisStatus = 'running' | 'succeeded' | 'failed'
export type ProjectAIAutoHealStatus = 'none' | 'succeeded' | 'failed' | 'circuit_broken'

export interface ProjectAIDiagnosisRecord {
  id: string
  projectId: string
  applicationId: string
  applicationName: string
  deploymentTargetId: string
  deploymentTargetName: string
  category: ProjectAIDiagnosisCategory
  subjectType: ProjectAIDiagnosisSubjectType
  subjectId: string
  status: ProjectAIDiagnosisStatus
  triggerCode: string
  rootCauseSummary: string
  confidence: 'high' | 'medium' | 'low'
  suggestions: string[]
  proposedAction?: AIProposedAction
  autoHealMode?: AISelfHealMode
  autoHealStatus?: ProjectAIAutoHealStatus
  autoHealSummary?: string
  circuitBreakerTripped?: boolean
  errorCode?: string
  deepLink: string
  createdAt: string
  finishedAt?: string | null
}

export interface ProjectAIDiagnosisListParams extends PaginationParams {
  category?: 'all' | ProjectAIDiagnosisCategory
  status?: ProjectAIDiagnosisStatus
}

export interface AIActionProposalPreviewOutput {
  toolName: string
  approvalTier: 'L0' | 'L1' | 'L2'
  approvalPreview: {
    summary?: string
    targetResource?: string
    warnings?: string[]
    changes?: Array<{ field: string, before?: unknown, after?: unknown }>
  } & Record<string, unknown>
  previewLock: string
}

export interface AIActionProposalExecuteOutput {
  toolName: string
  result: unknown
}

export interface ReleaseLog {
  id: string
  releaseId: string
  projectId: string
  content: string
  createdAt: string
  updatedAt: string
}

export interface ReleaseRuntimeLog {
  pod: string
  container: string
  previous?: boolean
  content: string
}

export interface RuntimeContainerStateSnapshot {
  state: 'running' | 'waiting' | 'terminated' | 'unknown'
  reason?: string
  message?: string
  exitCode?: number
  signal?: number
  startedAt?: string
  finishedAt?: string
}

export interface RuntimeContainerTerminationSnapshot {
  reason?: string
  message?: string
  exitCode: number
  signal?: number
  startedAt?: string
  finishedAt?: string
}

export interface RuntimeContainerStatusSnapshot {
  name: string
  image: string
  init: boolean
  ready: boolean
  restartCount: number
  currentState: RuntimeContainerStateSnapshot
  lastTermination?: RuntimeContainerTerminationSnapshot
}

export interface RuntimePodConditionSnapshot {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

/** 部署配置运行副本的实时观测，按平台默认选择顺序返回。 */
export interface DeploymentTargetRuntimePod {
  name: string
  phase: string
  status?: string
  ready: boolean
  readyContainers?: number
  totalContainers?: number
  terminating: boolean
  restartCount: number
  releaseId: string
  nodeName?: string
  reason?: string
  message?: string
  containers: string[]
  initContainers?: string[]
  containerStatuses?: RuntimeContainerStatusSnapshot[]
  conditions?: RuntimePodConditionSnapshot[]
  createdAt: string
}

export interface DeploymentTargetRuntimePodPage extends PaginatedResponse<DeploymentTargetRuntimePod> {
  status: 'ready' | 'unavailable'
  observationCode: string
  observedAt: string
}

export interface DeploymentTargetEvent {
  id: string
  type: string
  reason: string
  message: string
  source: string
  count: number
  firstSeen: string
  lastSeen: string
  involvedKind: string
  involvedName: string
}

export interface DeploymentTargetEventPage extends PaginatedResponse<DeploymentTargetEvent> {
  status: 'ready' | 'unavailable'
  observationCode: string
  observedAt: string
}

export type GatewayRouteAuthMode = 'none' | 'basic' | 'bearer' | 'platform_sso' | 'external_oidc'

export type GatewayRouteSSOScope = 'project_members' | 'project_admins' | 'platform_users'

export interface GatewayRouteExternalOIDCConfig {
  issuerUrl?: string
  clientId?: string
  clientSecret?: string
  clearClientSecret?: boolean
  clientSecretSet?: boolean
  scopes?: string[]
  groupClaim?: string
  allowedGroups?: string[]
}

export type GatewayRouteRateLimitPeriod = '1s' | '10s' | '1m' | '1h'

export interface GatewayRouteRateLimit {
  average: number
  burst?: number
  period?: GatewayRouteRateLimitPeriod
}

export interface GatewayRouteAuthConfig {
  ssoScope?: GatewayRouteSSOScope
  bypassPaths?: string[]
  passUserHeaders?: boolean
  allowPlatformPAT?: boolean
  allowBearerBypass?: boolean
  allowAnonymous?: boolean
  externalOidc?: GatewayRouteExternalOIDCConfig
}

export type GatewayRouteAuthCredentialKind = 'basic_user' | 'bearer_token'

export interface GatewayRouteAuthCredential {
  id: string
  routeId: string
  projectId: string
  kind: GatewayRouteAuthCredentialKind
  name: string
  tokenPrefix: string
  token?: string
  expiresAt?: string | null
  lastUsedAt?: string | null
  revokedAt?: string | null
  createdBy: string
  createdAt: string
  updatedAt: string
}

export interface GatewayRouteAuthCredentialInput {
  kind?: GatewayRouteAuthCredentialKind
  name: string
  password?: string
  expiresInDays?: number
}

export interface GatewayRouteSSOAuthorizeResponse {
  callbackUrl: string
  routeHost: string
  expiresInSeconds: number
}

export interface GatewayRouteSSOLogoutTargetResponse {
  valid: boolean
  redirectUrl?: string
  targetHost?: string
}

export interface GatewayRoute {
  id: string
  projectId: string
  applicationId: string
  deploymentTargetId: string
  host: string
  domainSuffix: string
  path: string
  servicePort: number
  tlsMode: 'http-only' | 'http-challenge' | 'manual-cert' | 'external'
  authMode?: GatewayRouteAuthMode
  authConfig?: GatewayRouteAuthConfig
  rateLimit?: GatewayRouteRateLimit | null
  authCredentialCount?: number
  certificateStatus: 'disabled' | 'pending' | 'issued' | 'ready' | 'degraded' | 'failed' | 'expired' | 'not-configured' | 'unavailable'
  certificateMessage?: string
  certificateNotAfter?: string | null
  certificateIssuerKind?: string
  certificateIssuerName?: string
  cnameName: string
  cnameTarget: string
  accessUrl: string
  dnsStatus: 'pending' | 'verified' | 'failed'
  status: 'pending' | 'ready' | 'active' | 'disabled' | 'failed'
  enabled: boolean
  parentGatewayName: string
  parentGatewayNamespace: string
  sectionName: string
  pathMatchType: 'PathPrefix' | 'Exact' | 'RegularExpression'
  requestHeaders: string
  responseHeaders: string
  urlRewrite: string
  requestRedirect: string
  backendWeight: number
  hostnameAliases: string
  routeSummary: string
  conditions: Array<{ type: string, status: string, reason: string, message: string, observedGeneration: number }>
  deleteStatus: 'active' | 'deleting' | 'delete_failed' | 'deleted' | string
  deleteMessage: string
  deleteStartedAt?: string | null
  deleteFinishedAt?: string | null
  isDefault: boolean
  createdBy: string
  createdAt: string
}

export interface PlatformExternalCertSettings {
  enabled: boolean
  baseUrl: string
  signingSecretSet: boolean
  timeoutSeconds: number
  cooldownSeconds: number
  forceCooldownSeconds: number
}

export interface PlatformExternalCertSettingsPayload {
  enabled: boolean
  baseUrl: string
  signingSecret?: string
  clearSigningSecret?: boolean
  timeoutSeconds?: number
  cooldownSeconds?: number
  forceCooldownSeconds?: number
}

export interface ExternalCertTriggerResult {
  action: string
  code?: string
  domains?: Array<{
    domain: string
    status: string
    coveredBy?: string
    expiresAt?: string | null
    messageCode?: string
    reasonCode?: string
    expected?: string
    observed?: string
  }>
}

export interface GatewayDomainCheckResult {
  available: boolean
  host: string
  status: 'available' | 'current' | 'conflict'
}

export interface AccessToken {
  id: string
  name: string
  scope: string
  expiresAt?: string
  revokedAt?: string
  createdAt: string
}

export interface AccessTokenScopeDefinition {
  value: string
  group: string
  recommended: boolean
  creatableByUser: boolean
  requiresAdminRole: boolean
}

export interface AccessTokenScopeCatalog {
  items: AccessTokenScopeDefinition[]
}

export interface OAuthApplication {
  id: string
  ownerUserId?: string
  name: string
  description: string
  homepageUrl: string
  logoUrl: string
  clientId: string
  registrationSource: 'manual' | 'dynamic'
  redirectUris: string[]
  allowedScopes: string
  accessTokenLifetimeDays: number
  revokedAt: string | null
  createdAt: string
  updatedAt: string
}

export interface OAuthApplicationInput {
  name: string
  description?: string
  homepageUrl?: string
  logoUrl?: string
  redirectUris: string[]
  allowedScopes: string
  accessTokenLifetimeDays?: number
}

export interface OAuthApplicationSecretResponse {
  application: OAuthApplication
  clientSecret: string
}

export interface OAuthGrantScopeInput {
  scope: string
}

export interface OAuthGrant {
  id: string
  application: OAuthApplication
  scope: string
  createdAt: string
  updatedAt: string
}

export interface OAuthAuthorizationRequest {
  application: OAuthApplication
  scope: string
  accessTokenLifetimeDays: number
  previouslyAuthorized: boolean
}

export interface OAuthAuthorizationDecision {
  approved?: boolean
  clientId: string
  redirectUri: string
  scope: string
  state?: string
  codeChallenge: string
  codeChallengeMethod: string
}

export interface OAuthAuthorizationDecisionResponse {
  redirectUrl: string
}

export type BillingScopeMode = 'wallet' | 'project'

export interface BillingSummary {
  /** platform_total sums every wallet; project aggregates project spend without wallet balances. */
  balanceScope: 'account' | 'platform_total' | 'project'
  balanceCredits: string
  todaySpend: string
  monthSpend: string
  periodSpend: string
  pendingSpend: string
  availableCredits: string
  lowBalanceLimit: string
  balanceStatus?: 'ok' | 'low' | 'insufficient'
  monthlyCategories: BillingSpendCategory[]
  periodCategories: BillingSpendCategory[]
}

export type BillingSpendCategoryKey = 'build' | 'runtime' | 'storage' | 'gateway' | 'ai' | 'adjustment' | 'other'

export interface BillingSpendCategory {
  category: BillingSpendCategoryKey
  amountCredits: string
}

export type BillingSpendGranularity = 'hour' | 'day' | 'month'

export interface BillingSpendTimeseriesBucket {
  bucketStart: string
  periodStart: string
  periodEnd: string
  totalCredits: string
  categories: BillingSpendCategory[]
}

export interface BillingSpendTimeseries {
  granularity: BillingSpendGranularity
  timeZone: string
  periodStart: string
  periodEnd: string
  totalCredits: string
  categories: BillingSpendCategory[]
  buckets: BillingSpendTimeseriesBucket[]
}

export interface BillingDeploymentSpend {
  projectId: string
  projectName: string
  projectIdentifier: string
  applicationId: string
  applicationName: string
  applicationIdentifier: string
  spendGroup: 'deployment_target' | 'project_storage' | 'unassigned'
  deploymentTargetId: string
  deploymentTargetName: string
  deploymentTargetStage: string
  amountCredits: string
  buildCredits: string
  runtimeCredits: string
  storageCredits: string
  gatewayCredits: string
  otherCredits: string
}

export interface BillingRateRule {
  id: string
  meter: string
  unit: string
  creditsPerUnit: string
  enabled: boolean
  description: string
  createdAt: string
  updatedAt: string
}

export interface BillingRateRulePayload {
  meter: string
  creditsPerUnit: string
  enabled: boolean
}

export interface BillingWalletTransactionPayload {
  amountCredits: string
  type: 'credit' | 'adjustment'
  description: string
  userId: string
}

export interface BillingLedgerEntry {
  id: string
  userId: string
  projectId: string
  applicationId: string
  applicationName: string
  applicationIdentifier: string
  type: 'debit' | 'credit' | 'adjustment' | string
  amountCredits: string
  balanceAfterCredits: string
  reason: string
  meter: string
  usageRecordId: string
  usageQuantity?: string
  usageUnit?: string
  resourceType: string
  resourceId: string
  description: string
  createdBy: string
  createdAt: string
  /** Billing occurrence time: the usage period start, or createdAt for adjustments. */
  occurredAt: string
}

export interface BillingUsageRecord {
  id: string
  projectId: string
  billedUserId: string
  applicationId: string
  applicationName: string
  applicationIdentifier: string
  meter: string
  quantity: string
  unit: string
  amountCredits: string
  resourceType: string
  resourceId: string
  periodStart: string
  periodEnd: string
  status: 'pending' | 'settled' | 'failed' | string
  metadata: string
  settledAt?: string | null
  createdAt: string
  updatedAt: string
}

export interface PaginationParams {
  page: number
  pageSize: number
  search?: string
  sortBy?: string
  sortOrder?: 'asc' | 'desc'
}

export interface ApplicationListParams extends PaginationParams {
  includeRuntime?: boolean
}

export type ResultVisibility = 'related' | 'all'

export interface ProjectListParams extends PaginationParams {
  visibility?: ResultVisibility
}

export interface BuildRunListParams extends PaginationParams {
  applicationId?: string
  deploymentTargetId?: string
  status?: BuildRun['status']
  triggerType?: BuildRun['triggerType']
  sourceBranch?: string
  createdBy?: string
}

export interface BillingListParams extends PaginationParams {
  scopeMode?: BillingScopeMode
  projectIds?: string[]
  applicationId?: string
  stage?: string
  type?: string
  category?: string
  meter?: string
  periodStart?: string
  periodEnd?: string
  userId?: string
}

export interface BillingPeriodParams {
  scopeMode?: BillingScopeMode
  periodStart?: string
  periodEnd?: string
  accountScope?: 'current'
  userId?: string
  /** IANA time zone that defines today and this month. */
  timeZone?: string
}

export interface BillingSpendTimeseriesParams {
  scopeMode?: BillingScopeMode
  periodStart?: string
  periodEnd?: string
  granularity?: BillingSpendGranularity
  userId?: string
  timeZone?: string
}

export interface PaginatedResponse<T> {
  items: T[]
  page: number
  pageSize: number
  sortBy: string
  sortOrder: 'asc' | 'desc'
  total: number
  totalPages: number
}

export type InboxCategory = 'action' | 'project' | 'billing' | 'security' | 'delivery' | 'system'
export type InboxPriority = 'low' | 'normal' | 'high' | 'critical'
export type InboxFilter = 'all' | 'unread' | 'action'
export type InboxActionRequestStatus = 'pending' | 'processing' | 'completed' | 'rejected' | 'cancelled' | 'expired' | 'failed'
export type InboxDecision = 'accept' | 'reject'

export interface InboxSelfHealProposal {
  incidentId?: string
  applicationId?: string
  deploymentTargetId?: string
  toolName: string
  arguments: Record<string, unknown>
  expectedSummary: string
  createdAt?: string
}

export interface InboxSelfHealPreviewOutput {
  toolName: string
  approvalTier: 'L0' | 'L1' | 'L2'
  approvalPreview: {
    summary?: string
    targetResource?: string
    warnings?: string[]
    changes?: Array<{ field: string, before?: unknown, after?: unknown }>
  } & Record<string, unknown>
  previewLock: string
  stateDrifted: boolean
  driftReason?: string
}

export interface InboxActionRequestSummary {
  id: string
  type: string
  status: InboxActionRequestStatus
  rowVersion: number
  expiresAt?: string | null
  allowedDecisions: InboxDecision[]
  proposal?: InboxSelfHealProposal
}

export interface InboxActionRequest {
  id: string
  type: string
  requesterUserId: string
  recipientUserId: string
  projectId: string
  resourceType: string
  resourceId: string
  status: InboxActionRequestStatus
  rowVersion: number
  expiresAt?: string | null
  respondedAt?: string | null
  createdAt: string
  updatedAt: string
}

export interface InboxMessage {
  id: string
  type: string
  category: InboxCategory
  priority: InboxPriority
  actorId: string
  projectId: string
  resourceType: string
  resourceId: string
  titleKey: string
  contentKey: string
  params: Record<string, unknown>
  actionRequestId: string
  actionRequest?: InboxActionRequestSummary | null
  deepLink: string
  groupKey: string
  readAt?: string | null
  expiresAt?: string | null
  createdAt: string
  updatedAt: string
}

export interface InboxListParams extends PaginationParams {
  filter: InboxFilter
  category?: InboxCategory
}

export interface InboxUnreadCount {
  unreadCount: number
}

export interface CurrentUser {
  id: string
  email: string
  name: string
  avatarUrl: string
  passwordSet: boolean
  role: PlatformRoleValue
  language: 'zh-CN' | 'zh-TW' | 'en-US' | 'ja-JP' | 'ko-KR'
  brandColorPreset: '' | 'blue' | 'violet' | 'teal' | 'green' | 'orange' | 'pink'
  permissions: string[]
}

export interface User {
  id: string
  email: string
  name: string
  avatarUrl: string
  passwordSet: boolean
  role: PlatformRoleValue
  language: 'zh-CN' | 'zh-TW' | 'en-US' | 'ja-JP' | 'ko-KR'
  disabled: boolean
  balanceCredits: string
  createdAt: string
}

export interface AuthRegistrationStatus {
  emailRegistrationEnabled: boolean
  oidcRegistrationEnabled: boolean
  externalIdentityPasswordEnabled: boolean
}

export interface AuthRegistrationSettings {
  allowEmailRegistration: boolean
  allowOidcRegistration: boolean
  allowExternalIdentityPassword: boolean
}

export interface AuthProvider {
  id: string
  type: 'oidc'
  name: string
  enabled: boolean
  issuerUrl: string
  clientId: string
  clientSecretSet: boolean
  scopes: string
  groupClaim: string
  emailClaim: string
  usernameClaim: string
  isDefault: boolean
  createdAt: string
}

export interface OIDCCallbackConfig {
  publicBaseUrl: string
  callbackUrl: string
  configured: boolean
}

export interface ExternalIdentity {
  id: string
  userId: string
  providerId: string
  providerName: string
  subject: string
  email: string
  emailVerified: boolean
  username: string
  lastLoginAt?: string
  createdAt: string
}

export interface AuthAdmissionPolicy {
  id: string
  allowLocalLogin: boolean
  allowOidcLogin: boolean
  requireVerifiedOidcEmail: boolean
  allowedEmailDomains: string[]
  allowedOidcGroups: string[]
  invitedEmails: string[]
  defaultRole: PlatformRoleValue
}

export interface ConfigDefinition {
  key: string
  label?: string
  description?: string
  labelKey?: string
  descriptionKey?: string
  type: 'string' | 'textarea' | 'select' | 'boolean' | 'number'
  public: boolean
  default: string
  options?: string[]
}

export interface DataRetentionDataset {
  key: string
  configKey: string
  defaultDays: number
}

export interface DataRetentionCatalogResponse {
  items: DataRetentionDataset[]
}

export interface DataRetentionPayload {
  datasets: string[]
  startAt: string
  endAt: string
}

export interface DataRetentionResult {
  dataset: string
  matched: number
  deleted: number
}

export interface DataRetentionResultResponse {
  items: DataRetentionResult[]
}

export type SearchResourceType
  = | 'project'
    | 'application'
    | 'deployment_target'
    | 'gateway_route'
    | 'repository_binding'
    | 'project_volume'
    | 'runtime_config_set'
    | 'build_variable_set'
    | 'notification_channel'
    | 'runtime_cluster'
    | 'artifact_registry'
    | 'build_run'
    | 'release'
    | 'user'

export interface SearchResultItem {
  type: SearchResourceType
  id: string
  title: string
  subtitle?: string
  identifier?: string
  scope?: string
  status?: string
  related: boolean
  projectId?: string
  projectName?: string
  projectIdentifier?: string
  applicationId?: string
  applicationName?: string
  updatedAt: string
}

export interface SearchResponse {
  query: string
  visibility: ResultVisibility
  items: SearchResultItem[]
}

export interface SearchQueryParams {
  q: string
  types?: SearchResourceType[]
  limitPerType?: number
  visibility?: ResultVisibility
}

export type AnnouncementTone = 'info' | 'warning' | 'danger' | 'promo'
export type AnnouncementStatus = 'draft' | 'published' | 'archived'
export type AnnouncementAudienceType = 'all_users' | 'selected_users' | 'channels_only'

export interface Announcement {
  id: string
  title: string
  summary: string
  contentMarkdown: string
  tone: AnnouncementTone
  status: AnnouncementStatus
  pinned: boolean
  bannerEnabled: boolean
  bannerText: string
  bannerDismissible: boolean
  bannerLinkUrl: string
  startsAt?: string | null
  endsAt?: string | null
  publishedAt?: string | null
  createdBy: string
  updatedBy: string
  createdAt: string
  updatedAt: string
}

export interface AnnouncementListParams extends PaginationParams {
  status?: AnnouncementStatus | 'all'
  tone?: AnnouncementTone | 'all'
}

export interface AnnouncementPayload {
  title: string
  summary?: string
  contentMarkdown?: string
  tone?: AnnouncementTone
  status?: AnnouncementStatus
  pinned?: boolean
  bannerEnabled?: boolean
  bannerText?: string
  bannerDismissible?: boolean
  bannerLinkUrl?: string
  startsAt?: string | null
  endsAt?: string | null
  clearStartsAt?: boolean
  clearEndsAt?: boolean
}

export interface AnnouncementDeliverPayload {
  deliverInbox?: boolean
  audienceType?: AnnouncementAudienceType
  userIds?: string[]
  channelIds?: string[]
}

export interface AnnouncementDelivery {
  id: string
  announcementId: string
  audienceType: AnnouncementAudienceType
  targetUserIdsJson: string
  deliverInbox: boolean
  channelIdsJson: string
  status: 'queued' | 'sending' | 'succeeded' | 'partial_failed' | 'failed'
  inboxRecipientCount: number
  inboxDeliveredCount: number
  channelTotalCount: number
  channelDeliveredCount: number
  errorMessage: string
  triggeredBy: string
  createdAt: string
  completedAt?: string | null
}

export interface UserPasskey {
  id: string
  name: string
  transports: string[]
  backupEligible: boolean
  backupState: boolean
  lastUsedAt?: string | null
  createdAt: string
  updatedAt: string
}

export interface PasskeyChallengeResponse<TOptions = Record<string, unknown>> {
  challengeId: string
  options: TOptions
}
