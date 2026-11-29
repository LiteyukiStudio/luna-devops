import type { ReactNode } from 'react'
import type { AIAssistantWorkspaceLocation } from './runtime-context'
import type { AITimelineInfiniteData, AITimelineQueryData } from './timeline-query'
import type { AIApprovalMode, AICapabilities, AIUIAction } from '@/api'
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useMemo, useReducer, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useLocation, useNavigate } from 'react-router-dom'
import { toast } from 'sonner'
import { api, ApiError } from '@/api'
import { useSession } from '@/app/session-context'
import { isPlatformAdmin } from '@/lib/roles'
import { executeAIUIAction } from './actions'
import {
  aiConversationSessionReducer,
  initialAIConversationSessionState,
  isRecentConversationInteraction,
  REFRESH_CONVERSATION_RETURN_DURATION_MS,
} from './conversation-session'
import { isAIInputWithinLimit } from './input-size'
import {
  aiConversationModelKey,
  NEW_CONVERSATION_MODEL_KEY,
  resolveAIConversationApprovalMode,
  resolveAIConversationModel,
} from './model-selection'
import { buildAIPageContext } from './page-context'
import { extractAIPageErrorInsights, useQueryCacheInsightRevision } from './page-insights'
import { AIRefreshConversationReturn } from './refresh-conversation-return'
import { isAIAssistantRoutePath, readAIAssistantRouteState } from './route-state'
import { useAIRunStreamManager } from './run-stream-manager'
import { AIAssistantRuntimeContext } from './runtime-context'
import { emptyAIAssistantState } from './state'
import { resolveAIPresetSuggestions } from './suggestions'
import {
  activeRunStreamSubscriptions,
  addOptimisticTimelineTurn,
  AI_TIMELINE_PAGE_SIZE,
  aiTimelineQueryKey,
  applyTimelineInfiniteEvent,
  mergeLatestTimelineSnapshot,
  mergeTimelineInfiniteSnapshot,
  olderTimelinePageParam,
  recoverTimelineOnce,
  runStreamRecoveryFromTimeline,
  timelineQueryDataFromInfinite,
  timelineQueryDataFromSnapshot,
} from './timeline-query'
import { useAIToolDebugMode } from './tool-debug-mode'

export interface AIAssistantRuntimeProviderProps {
  capabilities?: AICapabilities
  capabilitiesError?: Error | null
  capabilitiesRetrying?: boolean
  children: ReactNode
  initiallyOpen?: boolean
  onRetryCapabilities?: () => void
}

type RuntimeConversationSessionAction
  = Parameters<typeof aiConversationSessionReducer>[1]
    | { type: 'reset' }

function runtimeConversationSessionReducer(
  state: typeof initialAIConversationSessionState,
  action: RuntimeConversationSessionAction,
) {
  return action.type === 'reset'
    ? initialAIConversationSessionState
    : aiConversationSessionReducer(state, action)
}

export function AIAssistantRuntimeProvider({
  capabilities,
  capabilitiesError = null,
  capabilitiesRetrying = false,
  children,
  initiallyOpen = false,
  onRetryCapabilities,
}: AIAssistantRuntimeProviderProps) {
  const { i18n, t } = useTranslation()
  const { user } = useSession()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const location = useLocation()
  const enabled = capabilities?.enabled === true
  const currentWorkspaceLocation = useMemo(() => ({
    hash: location.hash,
    pathname: location.pathname,
    search: location.search,
  }), [location.hash, location.pathname, location.search])
  const assistantRoute = isAIAssistantRoutePath(location.pathname)
  const rememberedWorkspaceLocationRef = useRef(assistantRoute
    ? readAIAssistantRouteState(location.state).returnTo
    : currentWorkspaceLocation)
  const [, refreshWorkspaceLocation] = useReducer(version => version + 1, 0)
  const rawWorkspaceLocation = assistantRoute
    ? readAIAssistantRouteState(location.state).returnTo
    : currentWorkspaceLocation
  const workspaceLocation = useMemo(() => ({
    hash: rawWorkspaceLocation.hash,
    pathname: rawWorkspaceLocation.pathname,
    search: rawWorkspaceLocation.search,
  }), [rawWorkspaceLocation.hash, rawWorkspaceLocation.pathname, rawWorkspaceLocation.search])
  const pageContext = useCallback(() => buildAIPageContext(workspaceLocation.pathname, workspaceLocation.search, i18n.language, {
    hash: workspaceLocation.hash,
  }), [i18n.language, workspaceLocation.hash, workspaceLocation.pathname, workspaceLocation.search])
  const inputRef = useRef<HTMLTextAreaElement>(null)
  const actionSessionGenerationRef = useRef(0)
  const pageTransitionPendingRef = useRef(false)
  const timelineRecoveriesRef = useRef(new Map<string, Promise<AITimelineQueryData>>())
  const [open, setOpen] = useState(initiallyOpen && enabled)
  const surfaceVisible = (enabled && open) || assistantRoute
  const enabledRef = useRef(enabled)
  const surfaceVisibleRef = useRef(surfaceVisible)
  enabledRef.current = enabled
  surfaceVisibleRef.current = surfaceVisible
  const [conversationSession, dispatchConversationSession] = useReducer(runtimeConversationSessionReducer, initialAIConversationSessionState)
  const [conversationSearch, setConversationSearch] = useState('')
  const [drafts, setDrafts] = useState<Record<string, string>>({})
  const [pendingSends, setPendingSends] = useState<Record<string, number>>({})
  const [modelSelectionOverrides, setModelSelectionOverrides] = useState<Record<string, string>>({})
  const [approvalModeOverrides, setApprovalModeOverrides] = useState<Record<string, AIApprovalMode>>({})
  const resetNewConversationApprovalMode = useCallback(() => {
    setApprovalModeOverrides((current) => {
      if (!(NEW_CONVERSATION_MODEL_KEY in current))
        return current
      const next = { ...current }
      delete next[NEW_CONVERSATION_MODEL_KEY]
      return next
    })
  }, [])
  const [previousEnabled, setPreviousEnabled] = useState(enabled)
  if (previousEnabled !== enabled) {
    setPreviousEnabled(enabled)
    if (!enabled) {
      actionSessionGenerationRef.current += 1
      pageTransitionPendingRef.current = false
      setOpen(false)
      dispatchConversationSession({ type: 'reset' })
    }
  }
  const canDebugInternalTools = isPlatformAdmin(user?.role)
  const toolDebugMode = useAIToolDebugMode(user?.id, canDebugInternalTools)
  const invalidateActionSession = useCallback(() => {
    actionSessionGenerationRef.current += 1
  }, [])
  const isCurrentActionSession = useCallback((generation: number) => (
    enabledRef.current
    && surfaceVisibleRef.current
    && actionSessionGenerationRef.current === generation
  ), [])
  useEffect(() => {
    if (assistantRoute && enabled) {
      dispatchConversationSession({ type: 'open', now: Date.now() })
      if (pageTransitionPendingRef.current) {
        pageTransitionPendingRef.current = false
        setOpen(false)
      }
    }
  }, [assistantRoute, enabled])
  const previousAssistantRouteRef = useRef(assistantRoute)
  useEffect(() => {
    const wasAssistantRoute = previousAssistantRouteRef.current
    previousAssistantRouteRef.current = assistantRoute
    if (wasAssistantRoute && !assistantRoute)
      invalidateActionSession()
  }, [assistantRoute, invalidateActionSession])
  useEffect(() => {
    if (!assistantRoute)
      rememberedWorkspaceLocationRef.current = currentWorkspaceLocation
  }, [assistantRoute, currentWorkspaceLocation])
  const aiModels = useQuery({
    queryKey: ['ai', 'models'],
    queryFn: api.listAIModels,
    enabled: enabled && surfaceVisible,
    staleTime: 0,
    retry: false,
  })
  const conversations = useInfiniteQuery({
    queryKey: ['ai', 'conversations', conversationSearch],
    queryFn: ({ pageParam }) => api.listAIConversations({ page: pageParam, pageSize: 50, search: conversationSearch || undefined }),
    enabled: enabled && surfaceVisible,
    retry: false,
    initialPageParam: 1,
    getNextPageParam: page => page.page < page.totalPages ? page.page + 1 : undefined,
  })
  const conversationItems = useMemo(() => {
    const seen = new Set<string>()
    return conversations.data?.pages.flatMap(page => page.items.filter((conversation) => {
      if (seen.has(conversation.id))
        return false
      seen.add(conversation.id)
      return true
    })) ?? []
  }, [conversations.data?.pages])
  const previousConversation = conversationItems[0]
  const refreshReturnOpenedAt = conversationSession.refreshReturnExpiresAt
    ? conversationSession.refreshReturnExpiresAt - REFRESH_CONVERSATION_RETURN_DURATION_MS
    : undefined
  const canReturnToPreviousConversation = Boolean(
    previousConversation
    && refreshReturnOpenedAt !== undefined
    && isRecentConversationInteraction(previousConversation.updatedAt, refreshReturnOpenedAt),
  )
  const selectedConversationId = conversationSession.activeConversationId
  const selectedConversationIdRef = useRef(selectedConversationId)
  selectedConversationIdRef.current = selectedConversationId
  const actionDispatchSequenceRef = useRef(0)
  const lastDispatchedActionRunRef = useRef<{ sequence: number, runId: string, turnId: string } | null>(null)
  const readLastDispatchedActionRun = useCallback(() => lastDispatchedActionRunRef.current, [])
  const draftKey = aiConversationModelKey(selectedConversationId)
  const draft = drafts[draftKey] ?? ''
  const setDraft = useCallback((value: string) => {
    setDrafts(current => ({ ...current, [draftKey]: value }))
  }, [draftKey])

  const timeline = useInfiniteQuery<AITimelineQueryData, Error, AITimelineInfiniteData, ReturnType<typeof aiTimelineQueryKey>, string | null>({
    queryKey: aiTimelineQueryKey(selectedConversationId),
    queryFn: async ({ pageParam }) => timelineQueryDataFromSnapshot(await api.getAIConversationTimeline(selectedConversationId!, {
      before: pageParam ?? undefined,
      limit: AI_TIMELINE_PAGE_SIZE,
    })),
    enabled: enabled && surfaceVisible && Boolean(selectedConversationId),
    retry: false,
    initialPageParam: null as string | null,
    getPreviousPageParam: olderTimelinePageParam,
    getNextPageParam: () => undefined,
    structuralSharing: (current, incoming) => mergeTimelineInfiniteSnapshot(
      current as AITimelineInfiniteData | undefined,
      incoming as AITimelineInfiniteData,
    ),
  })
  const timelineData = useMemo(() => timelineQueryDataFromInfinite(timeline.data), [timeline.data])
  const selectedConversation = useMemo(
    () => conversationItems.find(conversation => conversation.id === selectedConversationId),
    [conversationItems, selectedConversationId],
  )
  const timelineSnapshotConversation = timelineData?.snapshot?.conversation
  const timelineConversation = timelineSnapshotConversation?.id === selectedConversationId
    ? timelineSnapshotConversation
    : undefined
  const selectedModel = useMemo(() => resolveAIConversationModel(
    aiModels.data ?? [],
    selectedConversationId,
    timelineConversation?.modelId ?? selectedConversation?.modelId,
    modelSelectionOverrides,
  ), [aiModels.data, modelSelectionOverrides, selectedConversation?.modelId, selectedConversationId, timelineConversation?.modelId])
  const newConversationModel = useMemo(() => resolveAIConversationModel(
    aiModels.data ?? [],
    undefined,
    undefined,
    modelSelectionOverrides,
  ), [aiModels.data, modelSelectionOverrides])
  const selectedApprovalMode = useMemo(() => resolveAIConversationApprovalMode(
    selectedConversationId,
    timelineConversation?.approvalMode ?? selectedConversation?.approvalMode,
    approvalModeOverrides,
  ), [approvalModeOverrides, selectedConversation?.approvalMode, selectedConversationId, timelineConversation?.approvalMode])
  const streamState = timelineData?.state ?? emptyAIAssistantState
  const recoverTimeline = useCallback((conversationId: string) => recoverTimelineOnce(
    timelineRecoveriesRef.current,
    conversationId,
    async () => {
      const latest = timelineQueryDataFromSnapshot(await api.getAIConversationTimeline(conversationId, { limit: AI_TIMELINE_PAGE_SIZE }))
      let recovered = latest
      queryClient.setQueryData<AITimelineInfiniteData>(aiTimelineQueryKey(conversationId), (current) => {
        const next = mergeLatestTimelineSnapshot(current, latest)
        recovered = timelineQueryDataFromInfinite(next) ?? latest
        return next
      })
      return recovered
    },
  ), [queryClient])
  const handleStreamEvent = useCallback((event: Parameters<typeof applyTimelineInfiniteEvent>[1]) => {
    let desynced = false
    let acknowledged = false
    queryClient.setQueryData<AITimelineInfiniteData>(aiTimelineQueryKey(event.conversationId), (current) => {
      const next = applyTimelineInfiniteEvent(current, event)
      if (!next)
        return current
      const nextData = timelineQueryDataFromInfinite(next)
      acknowledged = (nextData?.state.lastEventSequences[event.runId] ?? 0) >= event.eventSequence
      desynced = !acknowledged && (nextData?.state.desyncedRunIds.has(event.runId) ?? false)
      return next
    })
    if (event.type === 'conversation.title.updated') {
      void queryClient.invalidateQueries({ queryKey: ['ai', 'conversations'] })
      void queryClient.invalidateQueries({ queryKey: aiTimelineQueryKey(event.conversationId) })
    }
    if (event.type === 'run.completed' || event.type === 'run.failed' || event.type === 'run.canceled' || event.type === 'run.interrupted') {
      void queryClient.invalidateQueries({ queryKey: ['ai', 'conversations'] })
      void queryClient.invalidateQueries({ queryKey: aiTimelineQueryKey(event.conversationId) })
    }
    return { accepted: acknowledged, desynced }
  }, [queryClient])
  const {
    connect: connectRunStream,
    reconnect: reconnectRunStream,
    streamStates: runStreamStates,
    subscriptions: runSubscriptions,
    syncConversation: syncRunStreams,
  } = useAIRunStreamManager({
    // 助手 Runtime Provider 在关闭时仍常驻布局；保持已知 Run 的唯一流连接，避免关窗后
    // 后台任务失去事件。组件真正卸载时 manager 才统一关闭连接。
    enabled,
    onEvent: handleStreamEvent,
    onCapabilitiesChanged: () => void queryClient.invalidateQueries({ queryKey: ['ai', 'capabilities'] }),
    onMalformedEvent: async (subscription) => {
      await recoverTimeline(subscription.conversationId)
    },
    onSequenceGap: async (subscription) => {
      const recovered = await recoverTimeline(subscription.conversationId)
      return runStreamRecoveryFromTimeline(recovered, subscription)
    },
    onStreamCompleted: async (subscription) => {
      const current = timelineQueryDataFromInfinite(
        queryClient.getQueryData<AITimelineInfiniteData>(aiTimelineQueryKey(subscription.conversationId)),
      )
      const currentStatus = current?.state.runStatuses[subscription.runId]
      if (!currentStatus || !['completed', 'failed', 'canceled', 'interrupted'].includes(currentStatus)) {
        await recoverTimeline(subscription.conversationId)
        void queryClient.invalidateQueries({ queryKey: ['ai', 'conversations'] })
      }
    },
  })

  useEffect(() => {
    if (!enabled || !selectedConversationId)
      return
    const terminalStreamRunIds = new Set(runStreamStates.filter(state => state.status === 'terminal').map(state => state.runId))
    syncRunStreams(selectedConversationId, activeRunStreamSubscriptions(
      timelineData,
      selectedConversationId,
      runSubscriptions,
      terminalStreamRunIds,
    ))
  }, [enabled, runStreamStates, runSubscriptions, selectedConversationId, syncRunStreams, timelineData])

  const createConversation = useMutation({
    mutationFn: ({ modelId }: { modelId: string }) => api.createAIConversation({ modelId, projectId: pageContext().projectId, approvalMode: 'default' }),
    onMutate: () => {
      resetNewConversationApprovalMode()
      dispatchConversationSession({ type: 'start_new' })
    },
    onSuccess: async (conversation) => {
      await queryClient.invalidateQueries({ queryKey: ['ai', 'conversations'] })
      dispatchConversationSession({ type: 'select', conversationId: conversation.id })
      window.setTimeout(() => inputRef.current?.focus(), 0)
    },
    onError: error => toast.error(error instanceof Error ? error.message : t('aiAssistant.errors.createConversation')),
  })
  const renameConversation = useMutation({
    mutationFn: ({ id, title }: { id: string, title: string }) => api.renameAIConversation(id, title),
    onSuccess: async (conversation) => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['ai', 'conversations'] }),
        queryClient.invalidateQueries({ queryKey: aiTimelineQueryKey(conversation.id) }),
      ])
    },
    onError: error => toast.error(error instanceof Error ? error.message : t('aiAssistant.errors.renameConversation')),
  })
  const updateConversationModel = useMutation({
    mutationFn: ({ conversationId, modelId }: { conversationId: string, modelId: string }) => api.updateAIConversation(conversationId, { modelId }),
    onSuccess: async (_, { conversationId, modelId }) => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['ai', 'conversations'] }),
        queryClient.invalidateQueries({ queryKey: aiTimelineQueryKey(conversationId) }),
      ])
      setModelSelectionOverrides((current) => {
        const key = aiConversationModelKey(conversationId)
        if (current[key] !== modelId)
          return current
        const next = { ...current }
        delete next[key]
        return next
      })
    },
    onError: (error, { conversationId, modelId }) => {
      setModelSelectionOverrides((current) => {
        const key = aiConversationModelKey(conversationId)
        if (current[key] !== modelId)
          return current
        const next = { ...current }
        delete next[key]
        return next
      })
      toast.error(error instanceof Error ? error.message : t('aiAssistant.errors.updateModel'))
    },
  })
  const stalledAttemptsRef = useRef<Record<string, number>>({})
  const updateConversationApprovalMode = useMutation({
    mutationFn: ({ conversationId, approvalMode }: { conversationId: string, approvalMode: AIApprovalMode }) =>
      api.updateAIConversation(conversationId, { approvalMode }),
    onSuccess: async (_, { conversationId, approvalMode }) => {
      const waitingRunId = Object.entries(streamState.runStatuses).find(([, status]) => status === 'waiting_approval')?.[0]
      if (waitingRunId && (approvalMode === 'auto' || approvalMode === 'full_access')) {
        delete stalledAttemptsRef.current[waitingRunId]
        reconnectRunStream(waitingRunId)
        connectRunStream({
          conversationId,
          eventsUrl: `/api/v1/ai/runs/${encodeURIComponent(waitingRunId)}/events`,
          runId: waitingRunId,
          after: streamState.lastEventSequences[waitingRunId] ?? 0,
        })
      }
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['ai', 'conversations'] }),
        queryClient.invalidateQueries({ queryKey: aiTimelineQueryKey(conversationId) }),
      ])
      setApprovalModeOverrides((current) => {
        const key = aiConversationModelKey(conversationId)
        if (current[key] !== approvalMode)
          return current
        const next = { ...current }
        delete next[key]
        return next
      })
    },
    onError: (error, { conversationId, approvalMode }) => {
      setApprovalModeOverrides((current) => {
        const key = aiConversationModelKey(conversationId)
        if (current[key] !== approvalMode)
          return current
        const next = { ...current }
        delete next[key]
        return next
      })
      toast.error(error instanceof Error ? error.message : t('aiAssistant.errors.updateApprovalMode'))
    },
  })
  const deleteConversations = useMutation({
    mutationFn: async (ids: string[]) => Promise.all(ids.map(id => api.deleteAIConversation(id))),
    onSuccess: async (_, deletedIds) => {
      dispatchConversationSession({ type: 'clear_deleted', conversationIds: deletedIds })
      deletedIds.forEach((conversationId) => {
        syncRunStreams(conversationId, [])
        queryClient.removeQueries({ queryKey: aiTimelineQueryKey(conversationId), exact: true })
      })
      await queryClient.invalidateQueries({ queryKey: ['ai', 'conversations'] })
    },
    onError: error => toast.error(error instanceof Error ? error.message : t('aiAssistant.errors.deleteConversation')),
  })
  const activeRunId = useMemo(() => {
    const activeFromTimeline = Object.entries(streamState.runStatuses).find(([, status]) => ['queued', 'running', 'waiting_approval', 'waiting_input', 'waiting_external'].includes(status))?.[0]
    if (activeFromTimeline)
      return activeFromTimeline
    const liveSubscription = runSubscriptions.find(subscription => subscription.conversationId === selectedConversationId)
    if (liveSubscription && !['completed', 'failed', 'canceled', 'interrupted'].includes(streamState.runStatuses[liveSubscription.runId] ?? 'queued'))
      return liveSubscription.runId
    return undefined
  }, [runSubscriptions, selectedConversationId, streamState.runStatuses])
  const sendTurn = useMutation({
    mutationFn: async ({ actionGeneration, conversationId: requestedConversationId, message }: { actionGeneration: number, conversationId?: string, message: string }) => {
      const text = message.trim()
      if (!selectedModel)
        throw new Error(t('aiAssistant.modelUnavailable'))
      let conversationId = requestedConversationId
      if (!conversationId) {
        const conversation = await api.createAIConversation({
          modelId: selectedModel.id,
          projectId: pageContext().projectId,
          approvalMode: selectedApprovalMode,
        })
        conversationId = conversation.id
        resetNewConversationApprovalMode()
        if (isCurrentActionSession(actionGeneration) && !selectedConversationIdRef.current)
          dispatchConversationSession({ type: 'select', conversationId })
      }
      const result = await api.createAITurn(conversationId, {
        modelId: selectedModel.id,
        input: { parts: [{ type: 'text', text }] },
        pageContext: pageContext(),
      }, crypto.randomUUID())
      return { ...result, actionGeneration, conversationId, text, sourceDraftKey: aiConversationModelKey(requestedConversationId) }
    },
    onMutate: ({ conversationId }) => {
      const key = aiConversationModelKey(conversationId)
      setPendingSends(current => ({ ...current, [key]: (current[key] ?? 0) + 1 }))
    },
    onSuccess: async (result) => {
      setDrafts(current => ({ ...current, [result.sourceDraftKey]: '', [result.conversationId]: '' }))
      queryClient.setQueryData<AITimelineInfiniteData>(aiTimelineQueryKey(result.conversationId), current => addOptimisticTimelineTurn(current, {
        turnId: result.turnId,
        turnIndex: result.turnIndex,
        runId: result.runId,
        text: result.text,
      }))
      connectRunStream({ conversationId: result.conversationId, eventsUrl: result.eventsUrl, runId: result.runId, after: 0 })
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['ai', 'conversations'] }),
        queryClient.invalidateQueries({ queryKey: aiTimelineQueryKey(result.conversationId) }),
      ])
    },
    onError: (error, { actionGeneration }) => {
      if (isCurrentActionSession(actionGeneration))
        toast.error(error instanceof Error ? error.message : t('aiAssistant.errors.send'))
    },
    onSettled: (_data, _error, { conversationId }) => {
      const key = aiConversationModelKey(conversationId)
      setPendingSends((current) => {
        const next = { ...current, [key]: Math.max(0, (current[key] ?? 1) - 1) }
        if (next[key] === 0)
          delete next[key]
        return next
      })
    },
  })
  const sendTurnAsync = sendTurn.mutateAsync
  const cancelRun = useMutation({
    mutationFn: ({ runId }: { runId: string, conversationId: string }) => api.cancelAIRun(runId),
    onSuccess: (_, { conversationId }) => void queryClient.invalidateQueries({ queryKey: aiTimelineQueryKey(conversationId) }),
    onError: error => toast.error(error instanceof Error ? error.message : t('aiAssistant.errors.stop')),
  })
  const submitRunInput = useMutation({
    mutationFn: ({ runId, text, expectedVersion }: { runId: string, conversationId: string, text: string, expectedVersion: number }) => api.submitAIRunInput(runId, {
      text,
      expectedVersion,
    }),
    onSuccess: (_, { runId, conversationId }) => {
      setDrafts(current => ({ ...current, [conversationId]: '' }))
      delete stalledAttemptsRef.current[runId]
      reconnectRunStream(runId)
      void queryClient.invalidateQueries({ queryKey: aiTimelineQueryKey(conversationId) })
    },
    onError: (error, { conversationId }) => {
      if (error instanceof ApiError && error.status === 409)
        void queryClient.invalidateQueries({ queryKey: aiTimelineQueryKey(conversationId) })
      toast.error(error instanceof Error ? error.message : t('aiAssistant.errors.input'))
    },
  })
  const activeRunStatus = activeRunId ? streamState.runStatuses[activeRunId] ?? 'queued' : undefined
  const activeRunStreamState = activeRunId ? runStreamStates.find(state => state.runId === activeRunId) : undefined
  const timelineActiveTurnId = timelineData?.snapshot?.turns.find(turn => turn.selectedRun?.id === activeRunId)?.id
  const activeTurnId = activeRunId ? timelineActiveTurnId ?? streamState.blocks.at(-1)?.turnId : undefined
  const generating = activeRunStatus === 'queued' || activeRunStatus === 'running'
  const waitingInput = activeRunStatus === 'waiting_input'
  const waitingExternal = activeRunStatus === 'waiting_external'
  const sendingSelected = Boolean(pendingSends[draftKey])
  const cancelingSelected = cancelRun.isPending && cancelRun.variables?.runId === activeRunId
  const submittingSelected = submitRunInput.isPending && submitRunInput.variables?.conversationId === selectedConversationId
  const modelChangingSelected = updateConversationModel.isPending && updateConversationModel.variables?.conversationId === selectedConversationId
  const approvalModeChangingSelected = updateConversationApprovalMode.isPending && updateConversationApprovalMode.variables?.conversationId === selectedConversationId
  const runningConversationIds = useMemo(() => {
    const ids = new Set(runSubscriptions.map(subscription => subscription.conversationId))
    if ((generating || waitingExternal) && selectedConversationId)
      ids.add(selectedConversationId)
    return ids
  }, [generating, runSubscriptions, selectedConversationId, waitingExternal])

  useEffect(() => {
    if (!activeRunId)
      return
    if (activeRunStreamState?.status === 'open' || activeRunStreamState?.status === 'streaming') {
      delete stalledAttemptsRef.current[activeRunId]
    }
  }, [activeRunId, activeRunStreamState?.status])

  useEffect(() => {
    if (!selectedConversationId || !activeRunId || activeRunStreamState?.status !== 'stalled')
      return
    const attempt = stalledAttemptsRef.current[activeRunId] ?? 0
    const baseDelayMs = Math.min(30_000, 1_000 * 2 ** Math.min(attempt, 5))
    const jitteredDelayMs = Math.round(baseDelayMs * (0.75 + Math.random() * 0.5))
    let cancelled = false
    const timer = window.setTimeout(() => {
      stalledAttemptsRef.current[activeRunId] = attempt + 1
      recoverTimeline(selectedConversationId)
        .then((recovered) => {
          if (cancelled)
            return
          const recovery = runStreamRecoveryFromTimeline(recovered, {
            conversationId: selectedConversationId,
            eventsUrl: `/api/v1/ai/runs/${encodeURIComponent(activeRunId)}/events`,
            runId: activeRunId,
            after: 0,
          })
          const recoveredStatus = recovered?.state.runStatuses[activeRunId]
          if (!recovery.terminal && recoveredStatus !== 'completed')
            reconnectRunStream(activeRunId)
        })
        .catch((error: unknown) => {
          if (cancelled)
            return
          if (error instanceof ApiError && (error.status === 401 || error.status === 403 || error.status === 404))
            return
          reconnectRunStream(activeRunId)
        })
    }, jitteredDelayMs)
    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [activeRunId, activeRunStreamState?.status, reconnectRunStream, recoverTimeline, selectedConversationId])
  const allowPresetSuggestions = !conversations.isLoading
    && (!selectedConversationId || timelineData?.snapshot?.turns.length === 0)
    && !activeRunId
  const insightCacheRevision = useQueryCacheInsightRevision(queryClient, surfaceVisible && allowPresetSuggestions)
  const suggestions = useMemo(() => {
    if (!allowPresetSuggestions)
      return null
    const insights = surfaceVisible
      ? extractAIPageErrorInsights(queryClient, {
          hash: workspaceLocation.hash,
          pathname: workspaceLocation.pathname,
          search: workspaceLocation.search,
        }, t, { isPlatformAdmin: canDebugInternalTools })
      : []
    void insightCacheRevision
    return resolveAIPresetSuggestions(workspaceLocation.pathname, t, true, insights)
  }, [allowPresetSuggestions, canDebugInternalTools, insightCacheRevision, queryClient, surfaceVisible, t, workspaceLocation.hash, workspaceLocation.pathname, workspaceLocation.search])
  const { mutateAsync: requestToolActionAsync } = useMutation({
    mutationFn: async ({
      action,
      actionGeneration,
      conversationId,
    }: {
      action: Extract<AIUIAction, { type: 'request_tool' }>
      actionGeneration: number
      conversationId: string
    }) => {
      const result = await api.executeAIToolAction(conversationId, {
        operationId: action.payload.operationId,
        arguments: action.payload.arguments ?? {},
        message: action.payload.message,
      }, crypto.randomUUID())
      return { ...result, action, actionGeneration, conversationId }
    },
    onSuccess: async (result) => {
      queryClient.setQueryData<AITimelineInfiniteData>(aiTimelineQueryKey(result.conversationId), current => addOptimisticTimelineTurn(current, {
        turnId: result.turnId,
        turnIndex: result.turnIndex,
        runId: result.runId,
        text: result.action.payload.message,
      }))
      connectRunStream({ conversationId: result.conversationId, eventsUrl: result.eventsUrl, runId: result.runId, after: 0 })
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['ai', 'conversations'] }),
        queryClient.invalidateQueries({ queryKey: aiTimelineQueryKey(result.conversationId) }),
      ])
    },
  })
  const executeAction = useCallback((action: AIUIAction) => {
    const actionGeneration = actionSessionGenerationRef.current
    if (!isCurrentActionSession(actionGeneration))
      return Promise.resolve(false)
    return executeAIUIAction(action, {
      navigate,
      sendMessage: async (message) => {
        if (activeRunId)
          throw new Error(t('aiAssistant.actions.runActive'))
        const created = await sendTurnAsync({ actionGeneration, conversationId: selectedConversationId, message })
        actionDispatchSequenceRef.current += 1
        lastDispatchedActionRunRef.current = { sequence: actionDispatchSequenceRef.current, runId: created.runId, turnId: created.turnId }
      },
      requestTool: async (action) => {
        if (activeRunId)
          throw new Error(t('aiAssistant.actions.runActive'))
        if (!selectedConversationId)
          throw new Error(t('aiAssistant.errors.conversationMissing'))
        const created = await requestToolActionAsync({ action, actionGeneration, conversationId: selectedConversationId })
        actionDispatchSequenceRef.current += 1
        lastDispatchedActionRunRef.current = { sequence: actionDispatchSequenceRef.current, runId: created.runId, turnId: created.turnId }
      },
    })
  }, [activeRunId, isCurrentActionSession, navigate, requestToolActionAsync, selectedConversationId, sendTurnAsync, t])
  const submitDraft = () => {
    const input = draft.trim()
    if (!input || !isAIInputWithinLimit(input, capabilities?.maxInputBytes))
      return
    if (waitingInput && activeRunId && selectedConversationId) {
      submitRunInput.mutate({
        runId: activeRunId,
        conversationId: selectedConversationId,
        text: input,
        expectedVersion: streamState.runExpectedVersions[activeRunId] ?? -1,
      })
      return
    }
    if (activeRunId)
      return
    sendTurn.mutate({
      actionGeneration: actionSessionGenerationRef.current,
      conversationId: selectedConversationId,
      message: draft,
    })
  }
  const selectModel = (modelId: string) => {
    const key = aiConversationModelKey(selectedConversationId)
    setModelSelectionOverrides(current => ({ ...current, [key]: modelId }))
    if (selectedConversationId)
      updateConversationModel.mutate({ conversationId: selectedConversationId, modelId })
  }
  const selectApprovalMode = (approvalMode: AIApprovalMode) => {
    const key = aiConversationModelKey(selectedConversationId)
    setApprovalModeOverrides(current => ({ ...current, [key]: approvalMode }))
    if (selectedConversationId)
      updateConversationApprovalMode.mutate({ conversationId: selectedConversationId, approvalMode })
  }
  const dismissRefreshReturn = useCallback(() => {
    dispatchConversationSession({ type: 'dismiss_refresh_return' })
  }, [])
  const returnToPreviousConversation = useCallback(() => {
    const previousConversationId = previousConversation?.id
    if (previousConversationId)
      dispatchConversationSession({ type: 'select', conversationId: previousConversationId })
  }, [previousConversation?.id])

  useEffect(() => {
    if (!open || assistantRoute)
      return
    const timeout = window.setTimeout(() => inputRef.current?.focus(), 0)
    return () => window.clearTimeout(timeout)
  }, [assistantRoute, open])

  const openAssistant = useCallback(() => {
    if (!enabledRef.current)
      return
    pageTransitionPendingRef.current = false
    dispatchConversationSession({ type: 'open', now: Date.now() })
    setOpen(true)
  }, [])
  const closeAssistant = useCallback(() => {
    pageTransitionPendingRef.current = false
    invalidateActionSession()
    setOpen(false)
  }, [invalidateActionSession])
  const transitionAssistantToPage = useCallback(() => {
    if (enabledRef.current)
      pageTransitionPendingRef.current = true
  }, [])
  const selectConversation = useCallback((conversationId: string) => {
    dispatchConversationSession({ type: 'select', conversationId })
  }, [])
  const startNewConversation = useCallback(() => {
    resetNewConversationApprovalMode()
    dispatchConversationSession({ type: 'start_new' })
  }, [resetNewConversationApprovalMode])
  const rememberWorkspaceLocation = useCallback((nextLocation: AIAssistantWorkspaceLocation) => {
    if (isAIAssistantRoutePath(nextLocation.pathname))
      return
    const current = rememberedWorkspaceLocationRef.current
    if (
      current.pathname === nextLocation.pathname
      && current.search === nextLocation.search
      && current.hash === nextLocation.hash
    ) {
      return
    }
    rememberedWorkspaceLocationRef.current = {
      hash: nextLocation.hash,
      pathname: nextLocation.pathname,
      search: nextLocation.search,
    }
    refreshWorkspaceLocation()
  }, [])
  const conversationListProps = {
    activeId: selectedConversationId,
    conversations: conversationItems,
    deleting: deleteConversations.isPending,
    error: conversations.error,
    hasMore: conversations.hasNextPage,
    loadingMore: conversations.isFetchingNextPage,
    loading: conversations.isLoading,
    search: conversationSearch,
    onDeleteMany: (ids: string[]) => deleteConversations.mutateAsync(ids).then(() => undefined),
    onRename: (id: string, title: string) => renameConversation.mutate({ id, title }),
    runningConversationIds,
    onSearch: setConversationSearch,
    onSelect: selectConversation,
    onLoadMore: () => conversations.fetchNextPage().then(() => undefined),
    refetch: () => conversations.refetch().then(() => undefined),
  }

  return (
    <AIAssistantRuntimeContext
      value={{
        capabilities,
        capabilitiesError,
        capabilitiesRetrying,
        canCreateConversation: Boolean(newConversationModel),
        canDebugInternalTools,
        closeAssistant,
        composerProps: {
          activeRun: Boolean(activeRunId),
          approvalMode: selectedApprovalMode,
          approvalModeChanging: approvalModeChangingSelected,
          canceling: cancelingSelected,
          canCancel: Boolean(activeRunId && selectedConversationId),
          models: aiModels.data ?? [],
          modelsLoading: Boolean(enabled && surfaceVisible && aiModels.isPending),
          modelAvailable: Boolean(selectedModel),
          modelChanging: modelChangingSelected,
          contextUsage: streamState.contextUsage,
          isNewConversation: !selectedConversationId,
          modelSelectionDisabled: Boolean(activeRunId || sendingSelected || sendTurn.isPending),
          selectedModelId: selectedModel?.id,
          draft,
          inputRef,
          maxInputBytes: capabilities?.maxInputBytes,
          sending: sendingSelected,
          submitting: submittingSelected,
          waitingExternal,
          waitingInput,
          onApprovalModeChange: selectApprovalMode,
          onCancel: () => {
            if (activeRunId && selectedConversationId)
              cancelRun.mutate({ runId: activeRunId, conversationId: selectedConversationId })
          },
          onDraftChange: setDraft,
          onModelChange: selectModel,
          onSubmit: submitDraft,
        },
        conversationListProps,
        conversationSearch,
        conversationTitle: timelineData?.snapshot?.conversation.title,
        createConversation: () => {
          if (newConversationModel)
            createConversation.mutate({ modelId: newConversationModel.id })
        },
        creatingConversation: createConversation.isPending,
        enabled,
        executeAction,
        onRetryCapabilities,
        open: enabled && open,
        openAssistant,
        readLastDispatchedActionRun,
        rememberWorkspaceLocation,
        runStatuses: streamState.runStatuses,
        selectedConversationId,
        selectConversation,
        setConversationSearch,
        startNewConversation,
        suggestions,
        surfaceVisible,
        timelineProps: {
          activeTurnId,
          blocks: streamState.blocks,
          error: timeline.data ? null : timeline.error,
          generating,
          hasOlder: timeline.hasPreviousPage,
          loadingOlder: timeline.isFetchingPreviousPage,
          olderError: timeline.isFetchPreviousPageError ? timeline.error : null,
          loading: timeline.isLoading,
          outputStreaming: activeRunStreamState?.status === 'streaming',
          onAction: executeAction,
          onApproval: async (block, decision) => {
            const actionGeneration = actionSessionGenerationRef.current
            const targetConversationId = runSubscriptions.find(subscription => subscription.runId === block.runId)?.conversationId ?? selectedConversationIdRef.current
            try {
              await api.decideAIToolApproval(block.runId, block.toolCallId, {
                decision,
              })
              if (targetConversationId) {
                delete stalledAttemptsRef.current[block.runId]
                reconnectRunStream(block.runId)
                if (isCurrentActionSession(actionGeneration) && selectedConversationIdRef.current === targetConversationId) {
                  connectRunStream({
                    conversationId: targetConversationId,
                    eventsUrl: `/api/v1/ai/runs/${encodeURIComponent(block.runId)}/events`,
                    runId: block.runId,
                    after: streamState.lastEventSequences[block.runId] ?? 0,
                  })
                }
                await Promise.all([
                  queryClient.invalidateQueries({ queryKey: aiTimelineQueryKey(targetConversationId) }),
                  queryClient.invalidateQueries({ queryKey: ['ai', 'conversations'] }),
                ])
              }
            }
            catch (error) {
              if (error instanceof ApiError && error.status === 409 && targetConversationId) {
                void queryClient.invalidateQueries({ queryKey: aiTimelineQueryKey(targetConversationId) })
              }
              throw error
            }
          },
          onResend: message => sendTurn.mutate({
            actionGeneration: actionSessionGenerationRef.current,
            conversationId: selectedConversationId,
            message,
          }),
          onRetry: () => void timeline.refetch(),
          onLoadOlder: () => timeline.fetchPreviousPage().then(() => undefined),
          resetKey: selectedConversationId,
          resendDisabled: Boolean(activeRunId || sendingSelected),
          showInternalTools: toolDebugMode.enabled,
          topContent: conversationSession.refreshReturnExpiresAt && canReturnToPreviousConversation && !selectedConversationId && !conversationSearch
            ? (
                <AIRefreshConversationReturn
                  expiresAt={conversationSession.refreshReturnExpiresAt}
                  onExpire={dismissRefreshReturn}
                  onReturn={returnToPreviousConversation}
                />
              )
            : undefined,
        },
        transitionAssistantToPage,
        toolDebugMode,
        workspaceLocation,
      }}
    >
      {children}
    </AIAssistantRuntimeContext>
  )
}
