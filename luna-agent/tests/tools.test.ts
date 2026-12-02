import { DeterministicLunaApiClient, MemoryToolCallStore } from "./support/tool-doubles.js"
import { describe, expect, it } from "vitest"
import { ToolCatalog } from "../src/tools/catalog.js"
import { UnknownToolOutcomeError } from "../src/tools/luna-api-client.js"
import { ToolOrchestrator } from "../src/tools/orchestrator.js"
import { testToolOperation } from "./support/tool-catalog.js"

const catalog = ToolCatalog.load([
  {
    ...testToolOperation("getBuildRun"),
    operationId: "getBuildRun", name: "读取构建", summary: "读取构建状态。", method: "GET", path: "/api/v1/builds/{buildId}", category: "build",
    requiredScopes: ["build:read"], requiresApproval: false, idempotent: true,
    parameters: [{ inputName: "buildId", wireName: "buildId", in: "path", required: true }],
    inputSchema: { type: "object", properties: { buildId: { type: "string", maxLength: 64 } }, required: ["buildId"], additionalProperties: false },
  },
  {
    ...testToolOperation("restartRelease"),
    operationId: "restartRelease", name: "重启发布", summary: "重启指定发布。", method: "POST", path: "/api/v1/releases/{releaseId}/restart", category: "deployment",
    requiredScopes: ["deployment:write"], requiresApproval: true, idempotent: true, effect: "write",
    verification: [{ operationId: "getReleaseState", family: "resource", idFrom: "argument.releaseId", readIdArgument: "releaseId" }],
    parameters: [{ inputName: "releaseId", wireName: "releaseId", in: "path", required: true }],
    inputSchema: { type: "object", properties: { releaseId: { type: "string" } }, required: ["releaseId"], additionalProperties: false },
  },
  {
    ...testToolOperation("getReleaseState"),
    operationId: "getReleaseState", name: "读取发布", summary: "读取发布状态。", method: "GET", path: "/api/v1/releases/{releaseId}",
    parameters: [{ inputName: "releaseId", wireName: "releaseId", in: "path", required: true }],
    inputSchema: { type: "object", properties: { releaseId: { type: "string" } }, required: ["releaseId"], additionalProperties: false },
  },
])

describe("tool catalog and orchestration", () => {

  it("恢复计数不把参数校验失败和审批拒绝算成执行", async () => {
    const store = new MemoryToolCallStore()
    const client = new DeterministicLunaApiClient(() => ({ status: 200, body: {} }))
    const tools = new ToolOrchestrator(catalog, client, store)
    await tools.propose({ runId: "airun_counts", operationId: "getBuildRun", arguments: { buildId: 123 } })
    const pending = await tools.propose({ runId: "airun_counts", operationId: "restartRelease", arguments: { releaseId: "rel_a" } })
    await tools.resolveApproval(pending.id, "reject")
    const restored = new ToolOrchestrator(catalog, client, store)
    await restored.recoverToolBatch("airun_counts")
    expect(restored.toolLoopSnapshot("airun_counts")).toMatchObject({ proposed: 2, executed: 0 })
    expect(client.calls).toHaveLength(0)
  })

  it("HTTP 428 与审批后执行都持久计数，重复核对不会重复累加", async () => {
    const store = new MemoryToolCallStore()
    let calls = 0
    const client = new DeterministicLunaApiClient(() => ++calls === 1
      ? { status: 428, body: { code: "ai.approval_required" } }
      : { status: 200, body: { ok: true } })
    const tools = new ToolOrchestrator(catalog, client, store)
    const pending = await tools.propose({ runId: "airun_428", operationId: "getBuildRun", arguments: { buildId: "build_a" } })
    const approving = new ToolOrchestrator(catalog, client, store)
    expect(pending.executionCount).toBe(1)
    await approving.resolveApproval(pending.id, "approve")
    const restored = new ToolOrchestrator(catalog, client, store)
    await restored.recoverToolBatch("airun_428")
    await restored.recoverToolBatch("airun_428")
    expect(restored.toolLoopSnapshot("airun_428")).toMatchObject({ proposed: 1, executed: 2 })
    expect(client.calls).toHaveLength(2)
  })

  it("returns recoverable ai.tool_arguments_invalid on missing required input without interrupting the Run", async () => {
    const orchestrator = new ToolOrchestrator(catalog, new DeterministicLunaApiClient(() => ({ status: 200, body: {} })), new MemoryToolCallStore())
    const result = await orchestrator.propose({ runId: "airun_test", operationId: "getBuildRun", arguments: {} })
    expect(result).toMatchObject({
      status: "failed",
      errorCode: "ai.tool_arguments_invalid",
      result: {
        code: "ai.tool_arguments_invalid",
        retryable: true,
        issues: [expect.objectContaining({ code: "required", path: "/buildId" })],
      },
    })
  })

  it("executes an ordinary tool directly and redacts the stored result", async () => {
    const client = new DeterministicLunaApiClient(() => ({ status: 200, body: { id: "build_a", token: "must-hide" } }))
    const store = new MemoryToolCallStore()
    const result = await new ToolOrchestrator(catalog, client, store).propose({
      runId: "airun_test", operationId: "getBuildRun", arguments: { buildId: "build_a" },
    })
    expect(result).toMatchObject({ status: "succeeded", result: { token: "[REDACTED]" } })
    expect(client.calls).toHaveLength(1)
  })

  it("reuses one logical idempotency key when retrying a failed side effect", async () => {
    const retryCatalog = ToolCatalog.load([
      { ...catalog.get("restartRelease"), requiresApproval: false },
      catalog.get("getReleaseState"),
    ])
    let attempt = 0
    const client = new DeterministicLunaApiClient(() => ++attempt === 1
      ? { status: 503, body: { code: "service.unavailable", retryable: true } }
      : { status: 200, body: { restarted: true } })
    const orchestrator = new ToolOrchestrator(retryCatalog, client, new MemoryToolCallStore())
    const failed = await orchestrator.propose({
      runId: "airun_retry_key",
      operationId: "restartRelease",
      arguments: { releaseId: "rel_a" },
    })

    const retried = await orchestrator.retryFailed(failed.id)

    expect(retried.status).toBe("succeeded")
    expect(client.calls).toHaveLength(2)
    expect(client.calls[1]?.idempotencyKey).toBe(client.calls[0]?.idempotencyKey)
    expect(client.calls[1]?.toolCallId).not.toBe(client.calls[0]?.toolCallId)
  })

  it("retries an unknown outcome after recovery when the platform supports idempotent replay", async () => {
    const retryCatalog = ToolCatalog.load([
      { ...catalog.get("restartRelease"), requiresApproval: false, retryOnUnknown: true },
      catalog.get("getReleaseState"),
    ])
    let attempts = 0
    const client = new DeterministicLunaApiClient(() => {
      attempts += 1
      if (attempts === 1) throw new UnknownToolOutcomeError(new Error("request timeout"))
      return { status: 200, body: { restarted: true } }
    })
    const store = new MemoryToolCallStore()
    const first = await new ToolOrchestrator(retryCatalog, client, store).propose({
      runId: "airun_unknown_retry",
      operationId: "restartRelease",
      arguments: { releaseId: "rel_unknown" },
    })

    expect(first).toMatchObject({
      status: "failed",
      result: { retryable: true, outcome: "unknown" },
    })

    const restored = new ToolOrchestrator(retryCatalog, client, store)
    await restored.recoverToolBatch("airun_unknown_retry")
    const retried = await restored.propose({
      runId: "airun_unknown_retry",
      operationId: "restartRelease",
      arguments: { releaseId: "rel_unknown" },
    })

    expect(retried.status).toBe("succeeded")
    expect(client.calls).toHaveLength(2)
    expect(client.calls[1]?.idempotencyKey).toBe(client.calls[0]?.idempotencyKey)
  })

  it("keeps an unknown outcome fail-closed when the platform has no idempotent replay contract", async () => {
    const writeCatalog = ToolCatalog.load([
      { ...catalog.get("restartRelease"), requiresApproval: false },
      catalog.get("getReleaseState"),
    ])
    const client = new DeterministicLunaApiClient(() => {
      throw new UnknownToolOutcomeError(new Error("request timeout"))
    })
    const store = new MemoryToolCallStore()
    const first = await new ToolOrchestrator(writeCatalog, client, store).propose({
      runId: "airun_unknown_blocked",
      operationId: "restartRelease",
      arguments: { releaseId: "rel_unknown" },
    })

    expect(first).toMatchObject({
      status: "failed",
      result: { retryable: false, outcome: "unknown" },
    })

    const restored = new ToolOrchestrator(writeCatalog, client, store)
    await restored.recoverToolBatch("airun_unknown_blocked")
    await expect(restored.propose({
      runId: "airun_unknown_blocked",
      operationId: "restartRelease",
      arguments: { releaseId: "rel_unknown" },
    })).rejects.toMatchObject({ code: "ai.tool_repeated_in_run", retryable: false })
    expect(client.calls).toHaveLength(1)
  })

  it("replays an identical successful side effect instead of issuing a new platform request", async () => {
    const retryCatalog = ToolCatalog.load([
      { ...catalog.get("restartRelease"), requiresApproval: false },
      catalog.get("getReleaseState"),
    ])
    const client = new DeterministicLunaApiClient(() => ({ status: 200, body: { restarted: true } }))
    const orchestrator = new ToolOrchestrator(retryCatalog, client, new MemoryToolCallStore())
    const input = {
      runId: "airun_replay_success",
      operationId: "restartRelease",
      arguments: { releaseId: "rel_a" },
    }

    const first = await orchestrator.propose(input)
    const replay = await orchestrator.propose(input)

    expect(replay.id).toBe(first.id)
    expect(replay.idempotencyKey).toBe(first.idempotencyKey)
    expect(client.calls).toHaveLength(1)
  })

  it("executes a new identical modification intent after an intervening different value", async () => {
    const retryCatalog = ToolCatalog.load([
      { ...catalog.get("restartRelease"), requiresApproval: false },
      catalog.get("getReleaseState"),
    ])
    let attempt = 0
    const client = new DeterministicLunaApiClient(() => ({ status: 200, body: { attempt: ++attempt } }))
    const orchestrator = new ToolOrchestrator(retryCatalog, client, new MemoryToolCallStore())

    const first = await orchestrator.propose({
      runId: "airun_modify_aba",
      operationId: "restartRelease",
      arguments: { releaseId: "rel_a" },
    })
    const intervening = await orchestrator.propose({
      runId: "airun_modify_aba",
      operationId: "restartRelease",
      arguments: { releaseId: "rel_b" },
    })
    const final = await orchestrator.propose({
      runId: "airun_modify_aba",
      operationId: "restartRelease",
      arguments: { releaseId: "rel_a" },
    })

    expect(client.calls).toHaveLength(3)
    expect(final.result).toEqual({ attempt: 3 })
    expect(final.idempotencyKey).not.toBe(first.idempotencyKey)
    expect(intervening.idempotencyKey).not.toBe(first.idempotencyKey)
  })

  it("does not replay an ordinary read because live platform state may have changed", async () => {
    let reads = 0
    const client = new DeterministicLunaApiClient(() => {
      reads += 1
      return { status: 200, body: { id: "build_a", status: reads === 1 ? "running" : "succeeded" } }
    })
    const orchestrator = new ToolOrchestrator(catalog, client, new MemoryToolCallStore())
    const input = {
      runId: "airun_live_read",
      operationId: "getBuildRun",
      arguments: { buildId: "build_a" },
    }

    const first = await orchestrator.propose(input)
    const second = await orchestrator.propose(input)

    expect(first.result).toMatchObject({ status: "running" })
    expect(second.result).toMatchObject({ status: "succeeded" })
    expect(second.id).not.toBe(first.id)
    expect(client.calls).toHaveLength(2)
  })

  it("terminates the ToolCall when the transport rejects before returning an HTTP response", async () => {
    const client = new DeterministicLunaApiClient(() => {
      throw new Error("ai.tool_catalog_invalid")
    })
    const store = new MemoryToolCallStore()
    const result = await new ToolOrchestrator(catalog, client, store).propose({
      runId: "airun_test", operationId: "getBuildRun", arguments: { buildId: "build_a" },
    })

    expect(result).toMatchObject({
      status: "failed",
      errorCode: "ai.tool_catalog_invalid",
      result: { code: "ai.tool_catalog_invalid", retryable: false },
    })
    expect(store.records.get(result.id)?.status).toBe("failed")
  })

  it("blocks an identical call after the platform marks its failure non-retryable", async () => {
    const client = new DeterministicLunaApiClient(() => ({
      status: 400,
      body: {
        code: "deployment.stage_invalid",
        retryable: false,
        path: "stage",
        allowedValues: ["dev", "test", "staging", "prod"],
      },
    }))
    const orchestrator = new ToolOrchestrator(catalog, client, new MemoryToolCallStore())
    const argumentsValue = { buildId: "default" }
    await expect(orchestrator.propose({ runId: "airun_test", operationId: "getBuildRun", arguments: argumentsValue }))
      .resolves.toMatchObject({ status: "failed", errorCode: "deployment.stage_invalid" })
    await expect(orchestrator.propose({ runId: "airun_test", operationId: "getBuildRun", arguments: argumentsValue }))
      .rejects.toMatchObject({ code: "ai.tool_repeated_in_run", retryable: false })
    await expect(orchestrator.propose({ runId: "airun_test", operationId: "getBuildRun", arguments: { buildId: "dev" } }))
      .resolves.toMatchObject({ status: "failed", errorCode: "deployment.stage_invalid" })
    expect(client.calls).toHaveLength(2)
  })

  it("persists one-call approval before execution", async () => {
    const client = new DeterministicLunaApiClient(() => ({ status: 200, body: { restarted: true } }))
    const store = new MemoryToolCallStore()
    const orchestrator = new ToolOrchestrator(catalog, client, store)
    const pending = await orchestrator.propose({ runId: "airun_test", operationId: "restartRelease", arguments: { releaseId: "rel_a" } })
    expect(pending.status).toBe("awaiting_approval")
    const completed = await orchestrator.resolveApproval(pending.id, "approve")
    expect(completed).toMatchObject({ status: "succeeded", approvalDecision: "approve" })
    expect(client.calls).toHaveLength(1)
  })

  it("rejects only the ToolCall and records no side effect", async () => {
    const client = new DeterministicLunaApiClient(() => ({ status: 200, body: {} }))
    const orchestrator = new ToolOrchestrator(catalog, client, new MemoryToolCallStore())
    const pending = await orchestrator.propose({ runId: "airun_test", operationId: "restartRelease", arguments: { releaseId: "rel_a" } })
    const rejected = await orchestrator.resolveApproval(pending.id, "reject")
    expect(rejected).toMatchObject({ status: "rejected", errorCode: "ai.tool_rejected" })
    expect(client.calls).toHaveLength(0)
  })

  it("allows model tools to submit schema-sensitive input through the normal approval flow", async () => {
    const sensitive = ToolCatalog.load([
      {
        ...testToolOperation("updateRuntimeSecret"),
        operationId: "updateRuntimeSecret", name: "更新密钥", summary: "更新运行密钥。", method: "PUT", path: "/api/v1/runtime-secrets", category: "deployment",
        requiredScopes: ["deployment:update"], requiresApproval: true, idempotent: true, requestBody: true,
        effect: "write",
        verification: [{ operationId: "getRuntimeSecretStatus", family: "resource", singleton: true }],
        inputSchema: {
          type: "object",
          properties: { values: { type: "object", writeOnly: true, "x-luna-sensitive": true, additionalProperties: { type: "string" } } },
          required: ["values"], additionalProperties: false,
        },
      },
      {
        ...testToolOperation("getRuntimeSecretStatus"),
        operationId: "getRuntimeSecretStatus", name: "读取密钥状态", summary: "读取脱敏密钥状态。", method: "GET", path: "/api/v1/runtime-secrets",
        effect: "read",
      },
    ])
    const client = new DeterministicLunaApiClient(() => ({ status: 200, body: { configured: ["TOKEN"] } }))
    const orchestrator = new ToolOrchestrator(sensitive, client, new MemoryToolCallStore())
    const pending = await orchestrator.propose({ runId: "airun_test", operationId: "updateRuntimeSecret", arguments: { values: { TOKEN: "secret" } } })
    expect(pending.status).toBe("awaiting_approval")
    const completed = await orchestrator.resolveApproval(pending.id, "approve")
    expect(completed).toMatchObject({ status: "succeeded", result: { configured: ["TOKEN"] } })
    expect(client.calls).toHaveLength(1)
  })

  it("aborts only the selected Run and can stop all remaining tool executions", async () => {
    const signals = new Map<string, AbortSignal>()
    let markBothStarted!: () => void
    const bothStarted = new Promise<void>((resolve) => { markBothStarted = resolve })
    const client = new DeterministicLunaApiClient(request => {
      const signal = request.signal
      if (!signal) throw new Error("ai.tool_signal_missing")
      signals.set(request.runId, signal)
      if (signals.size === 2) markBothStarted()
      return new Promise((_, reject) => {
        const onAbort = () => reject(signal.reason instanceof Error ? signal.reason : new Error("ai.run_canceled"))
        if (signal.aborted) onAbort()
        else signal.addEventListener("abort", onAbort, { once: true })
      })
    })
    const orchestrator = new ToolOrchestrator(catalog, client, new MemoryToolCallStore())
    const first = orchestrator.propose({ runId: "airun_cancel_first", operationId: "getBuildRun", arguments: { buildId: "build_a" } })
    const second = orchestrator.propose({ runId: "airun_cancel_second", operationId: "getBuildRun", arguments: { buildId: "build_b" } })
    await bothStarted

    expect(orchestrator.cancelRun("airun_cancel_first")).toBe(true)
    await expect(first).resolves.toMatchObject({ status: "failed", errorCode: "ai.run_canceled" })
    expect(signals.get("airun_cancel_first")?.aborted).toBe(true)
    expect(signals.get("airun_cancel_second")?.aborted).toBe(false)

    expect(orchestrator.cancelAll()).toBe(1)
    await expect(second).resolves.toMatchObject({ status: "failed", errorCode: "ai.agent_stopping" })
    expect(signals.get("airun_cancel_second")?.aborted).toBe(true)
    expect(orchestrator.cancelRun("airun_cancel_first")).toBe(false)
  })

  it("combines an external Run signal with the tracked tool signal", async () => {
    let receivedSignal: AbortSignal | undefined
    let markStarted!: () => void
    const started = new Promise<void>((resolve) => { markStarted = resolve })
    const client = new DeterministicLunaApiClient(request => {
      receivedSignal = request.signal
      markStarted()
      return new Promise((_, reject) => {
        const signal = request.signal
        if (!signal) return reject(new Error("ai.tool_signal_missing"))
        const onAbort = () => reject(signal.reason instanceof Error ? signal.reason : new Error("ai.run_canceled"))
        if (signal.aborted) onAbort()
        else signal.addEventListener("abort", onAbort, { once: true })
      })
    })
    const orchestrator = new ToolOrchestrator(catalog, client, new MemoryToolCallStore())
    const external = new AbortController()
    const pending = orchestrator.propose({
      runId: "airun_external_cancel",
      operationId: "getBuildRun",
      arguments: { buildId: "build_external" },
    }, external.signal)
    await started

    external.abort(new Error("ai.run_canceled"))

    await expect(pending).resolves.toMatchObject({ status: "failed", errorCode: "ai.run_canceled" })
    expect(receivedSignal).not.toBe(external.signal)
    expect(receivedSignal?.aborted).toBe(true)
  })

  it("accepts a durably canceled ToolCall when an in-flight execution observes the abort", async () => {
    let markStarted!: () => void
    const started = new Promise<void>((resolve) => { markStarted = resolve })
    const client = new DeterministicLunaApiClient(request => new Promise((_, reject) => {
      const signal = request.signal
      if (!signal) return reject(new Error("ai.tool_signal_missing"))
      markStarted()
      const onAbort = () => reject(signal.reason instanceof Error ? signal.reason : new Error("ai.run_canceled"))
      if (signal.aborted) onAbort()
      else signal.addEventListener("abort", onAbort, { once: true })
    }))
    const store = new MemoryToolCallStore()
    const orchestrator = new ToolOrchestrator(catalog, client, store)
    const pending = orchestrator.propose({
      runId: "airun_durable_cancel",
      operationId: "getBuildRun",
      arguments: { buildId: "build_durable" },
    })
    await started
    const running = [...store.records.values()][0]
    if (!running) throw new Error("missing ToolCall")
    await store.update(running.id, "running", {
      status: "canceled",
      rowVersion: running.rowVersion + 1,
      result: { code: "ai.run_canceled", retryable: false },
      errorCode: "ai.run_canceled",
    })

    expect(orchestrator.cancelRun("airun_durable_cancel")).toBe(true)

    await expect(pending).resolves.toMatchObject({ status: "canceled", errorCode: "ai.run_canceled" })
    expect(store.events.map(event => event.type)).not.toContain("tool_call.failed")
  })
})
