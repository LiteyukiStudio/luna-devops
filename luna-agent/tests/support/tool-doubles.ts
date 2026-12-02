import type { ConversationApprovalMode } from "../../src/domain.js"
import type { Repository } from "../../src/persistence/repository.js"
import type {
  HeadlessL0ToolExecutionRequest,
  LunaApiToolClient,
  ToolExecutionRequest,
  ToolExecutionResult,
  ToolPreviewRequest,
} from "../../src/tools/luna-api-client.js"
import type { ToolCallRecord, ToolCallStatus, ToolCallStore, ToolEvent } from "../../src/tools/orchestrator.js"
import { redactToolArgumentsForOperation } from "../../src/genai-semconv.js"
import { activeRunningRunVersionFence } from "../../src/persistence/run-fence.js"
import { redact } from "../../src/redaction.js"

export class DeterministicLunaApiClient implements LunaApiToolClient {
  readonly calls: ToolExecutionRequest[] = []
  readonly previews: ToolPreviewRequest[] = []
  readonly headlessCalls: HeadlessL0ToolExecutionRequest[] = []
  constructor(
    private readonly handler: (request: ToolExecutionRequest) => ToolExecutionResult | Promise<ToolExecutionResult>,
    private readonly previewHandler?: (request: ToolPreviewRequest) => ToolExecutionResult | Promise<ToolExecutionResult>,
  ) {}

  async preview(request: ToolPreviewRequest): Promise<ToolExecutionResult> {
    this.previews.push(request)
    if (this.previewHandler) return this.previewHandler(request)
    return {
      status: 200,
      body: {
        approvalPreview: { summary: `Preview ${request.operation.operationId}` },
        previewLock: `ailock_test_${request.toolCallId}`,
      },
    }
  }

  async execute(request: ToolExecutionRequest): Promise<ToolExecutionResult> {
    this.calls.push(request)
    return this.handler(request)
  }

  async executeHeadlessL0(request: HeadlessL0ToolExecutionRequest): Promise<ToolExecutionResult> {
    this.headlessCalls.push(request)
    return this.handler({
      runId: request.runId,
      toolCallId: request.toolCallId,
      idempotencyKey: `headless:${request.toolCallId}`,
      operation: request.operation,
      arguments: request.arguments,
      ...(request.signal ? { signal: request.signal } : {}),
    })
  }
}

export class MemoryToolCallStore implements ToolCallStore {
  readonly records = new Map<string, ToolCallRecord>()
  readonly events: ToolEvent[] = []
  readonly rememberedByScope = new Map<string, Set<string>>()
  readonly approvalModes = new Map<string, ConversationApprovalMode>()
  async insert(value: ToolCallRecord) { this.records.set(value.id, value) }
  async get(id: string) { return this.records.get(id) }
  async listByRun(runId: string) { return [...this.records.values()].filter(record => record.runId === runId) }
  async update(id: string, expected: ToolCallStatus, patch: Partial<ToolCallRecord> & { clearApprovalDecision?: boolean }) {
    const value = this.records.get(id)
    if (!value || value.status !== expected) throw new Error("ai.tool_call_state_conflict")
    const { clearApprovalDecision, ...recordPatch } = patch
    const next: ToolCallRecord = { ...value, ...recordPatch }
    if (clearApprovalDecision) {
      delete next.approvalDecision
    }
    this.records.set(id, next)
    if (recordPatch.approvalDecision === "approve_and_remember") {
      await this.rememberApproval(next.runId, next.operationId)
    }
    return next
  }
  async emit(event: ToolEvent) { this.events.push(event) }
  async hasRememberedApproval(runId: string, operationId: string) {
    return this.rememberedByScope.get(runId)?.has(operationId) === true
  }
  async rememberApproval(runId: string, operationId: string) {
    let operations = this.rememberedByScope.get(runId)
    if (!operations) {
      operations = new Set<string>()
      this.rememberedByScope.set(runId, operations)
    }
    operations.add(operationId)
  }
  async getApprovalMode(runId: string): Promise<ConversationApprovalMode> {
    return this.approvalModes.get(runId) ?? "default"
  }
}

export class ProjectingToolCallStore implements ToolCallStore {
  constructor(private readonly inner: ToolCallStore, private readonly repository: Repository) {}
  async insert(value: ToolCallRecord, expectedRunVersion?: number) {
    const effective = expectedRunVersion ?? activeRunningRunVersionFence(value.runId)
    if (effective !== undefined) await this.repository.assertRunningRunVersion(value.runId, effective)
    return this.inner.insert(value, effective)
  }
  get(id: string) { return this.inner.get(id) }
  listByRun(runId: string) { return this.inner.listByRun(runId) }
  async update(id: string, expected: ToolCallStatus, patch: Partial<ToolCallRecord> & { clearApprovalDecision?: boolean }, expectedRunVersion?: number) {
    const existing = await this.inner.get(id)
    const effective = expectedRunVersion ?? (existing ? activeRunningRunVersionFence(existing.runId) : undefined)
    if (existing && effective !== undefined) await this.repository.assertRunningRunVersion(existing.runId, effective)
    const updated = await this.inner.update(id, expected, patch, effective)
    if (patch.approvalDecision === "approve_and_remember") {
      await this.repository.rememberToolApproval(updated.runId, updated.operationId, updated.id)
    }
    return updated
  }
  hasRememberedApproval(runId: string, operationId: string): Promise<boolean> {
    return this.repository.hasRememberedToolApproval(runId, operationId)
  }
  rememberApproval(runId: string, operationId: string, grantedByToolCallId: string): Promise<void> {
    return this.repository.rememberToolApproval(runId, operationId, grantedByToolCallId)
  }
  getApprovalMode(runId: string): Promise<ConversationApprovalMode> {
    return this.repository.getConversationApprovalModeByRunId(runId)
  }
  async emit(event: ToolEvent, expectedRunVersion?: number) {
    const call = await this.inner.get(event.toolCallId)
    if (!call) return
    const effective = expectedRunVersion ?? activeRunningRunVersionFence(call.runId)
    if (effective !== undefined) await this.repository.assertRunningRunVersion(call.runId, effective)
    await this.inner.emit(event, effective)
    const execution = await this.repository.getExecutionInput(call.runId)
    if (!execution) return
    const itemId = `${call.id}:item`
    const eventTier = event.data.approvalTier
    const approvalTier = eventTier === "L0" || eventTier === "L1" || eventTier === "L2"
      ? eventTier
      : call.approvalTier
    const approvalRememberable = typeof event.data.approvalRememberable === "boolean"
      ? event.data.approvalRememberable
      : call.approvalRememberable
    const content = redact({
      ...toolCallContent(call),
      ...(approvalTier ? { approvalTier } : {}),
      ...(approvalRememberable !== undefined ? { approvalRememberable } : {}),
      ...(typeof event.data.modelCallId === "string" ? { modelCallId: event.data.modelCallId } : {}),
      ...(typeof event.data.batchId === "string" ? { batchId: event.data.batchId } : {}),
      ...toolDiagnostics(event.data),
    })
    const publicType = publicToolEventType(event.type)
    const eventData = { itemId, toolCallId: call.id, ...event.data }
    if (event.type === "tool.started") {
      await this.repository.appendItemWithEvent({ id: itemId, runId: call.runId, turnId: execution.turnId, type: "tool_call", status: "streaming", content }, publicType, eventData)
    }
    else if (isToolTerminalEvent(event.type)) {
      await this.repository.completeToolItemWithEvent(itemId, toolItemStatus(event.type), content, {
        id: `${call.id}:result`,
        runId: call.runId,
        turnId: execution.turnId,
        type: "tool_result",
        status: event.type === "tool_call.failed" ? "failed" : "completed",
        content: redact({ relatedItemId: itemId, result: call.result, errorCode: call.errorCode }),
      }, publicType, eventData)
    }
    else {
      await this.repository.updateItemWithEvent(itemId, toolItemStatus(event.type), content, publicType, eventData)
    }
  }
}

function toolCallContent(call: ToolCallRecord) {
  return {
    toolCallId: call.id,
    ...(call.modelCallId ? { modelCallId: call.modelCallId } : {}),
    ...(call.batchId ? { batchId: call.batchId } : {}),
    operationId: call.operationId,
    status: call.status,
    inputMode: call.inputMode ?? "model",
    ...(call.approvalDecision ? { approvalDecision: call.approvalDecision } : {}),
    ...(call.approvalTier ? { approvalTier: call.approvalTier } : {}),
    ...(call.approvalRememberable !== undefined ? { approvalRememberable: call.approvalRememberable } : {}),
    ...(call.approvalPreview ? { approvalPreview: redact(call.approvalPreview) } : {}),
    ...(call.verificationForToolCallId ? { verificationForToolCallId: call.verificationForToolCallId } : {}),
    arguments: redactToolArgumentsForOperation(call.operationId, call.arguments),
    result: call.result,
    errorCode: call.errorCode,
  }
}

function toolDiagnostics(data: Record<string, unknown>) {
  return {
    ...(typeof data.durationMs === "number" && Number.isFinite(data.durationMs) ? { durationMs: Math.max(0, Math.round(data.durationMs)) } : {}),
    ...(typeof data.traceId === "string" && /^(?!0{32}$)[a-f0-9]{32}$/i.test(data.traceId) ? { traceId: data.traceId } : {}),
  }
}

function isToolTerminalEvent(type: string) {
  return type === "tool_call.succeeded" || type === "tool_call.failed" || type === "tool_call.rejected"
}

function toolItemStatus(type: string): "streaming" | "completed" | "failed" {
  if (type === "tool_call.failed") return "failed"
  return isToolTerminalEvent(type) ? "completed" : "streaming"
}

function publicToolEventType(type: string) {
  if (type === "tool_call.running") return "tool.progress"
  if (type === "tool_call.succeeded") return "tool.completed"
  if (type === "tool_call.failed") return "tool.failed"
  if (type === "tool_call.rejected") return "tool.rejected"
  return type
}
