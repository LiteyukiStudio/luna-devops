import type { AgentObservabilityTraceSpan } from '@/api'
import { describe, expect, it } from 'vitest'
import { agentTurnTimelineKind, filterAgentTraceDisplaySpans } from './agent-turn-timeline'

function span(name: string, startOffsetMs: number, status: AgentObservabilityTraceSpan['status'] = 'ok', attributes: Record<string, string> = {}): AgentObservabilityTraceSpan {
  return {
    spanId: name,
    parentSpanId: '',
    name,
    serviceName: 'luna-agent',
    kind: 'internal',
    status,
    startTimeUnixNano: '1000000000',
    startOffsetMs,
    durationMs: 10,
    attributes,
    events: [],
    raw: {},
  }
}

describe('agent turn timeline', () => {
  it('maps official GenAI operations to business timeline kinds', () => {
    expect(agentTurnTimelineKind(span('agent.turn.accept', 0))).toBe('turn')
    expect(agentTurnTimelineKind(span('invoke_agent Luna Agent', 1, 'ok', { 'gen_ai.operation.name': 'invoke_agent' }))).toBe('agent')
    expect(agentTurnTimelineKind(span('chat gpt-5', 2, 'ok', { 'gen_ai.operation.name': 'chat' }))).toBe('model')
    expect(agentTurnTimelineKind(span('execute_tool getProject', 3, 'ok', { 'gen_ai.operation.name': 'execute_tool', 'gen_ai.tool.name': 'getProject' }))).toBe('tool')
    expect(agentTurnTimelineKind(span('agent.repository.turn.create', 4))).toBe('storage')
    expect(agentTurnTimelineKind(span('luna_api.tool.execute', 5))).toBe('external')
  })

  it('retains historical Luna Agent span classification', () => {
    expect(agentTurnTimelineKind(span('agent.run.execute', 1))).toBe('agent')
    expect(agentTurnTimelineKind(span('agent.model.stream', 2))).toBe('model')
    expect(agentTurnTimelineKind(span('agent.tool.execute', 3))).toBe('tool')
  })

  it('shows one canonical tool step by default instead of its API transport child', () => {
    const logical = span('execute_tool getProject', 1, 'ok', { 'gen_ai.operation.name': 'execute_tool', 'gen_ai.tool.name': 'getProject' })
    const transport = { ...span('luna_api.tool.execute', 2), parentSpanId: logical.spanId, kind: 'client' as const }
    const request = { ...span('HTTP POST', 3), parentSpanId: transport.spanId, kind: 'client' as const }
    expect(filterAgentTraceDisplaySpans([logical, transport, request]).map(item => [item.name, item.parentSpanId])).toEqual([
      ['execute_tool getProject', ''],
      ['HTTP POST', logical.spanId],
    ])
  })
})
