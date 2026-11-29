import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { AIAssistantDesktopHost } from './desktop-host'

const runtime = vi.hoisted(() => ({
  canCreateConversation: true,
  closeAssistant: vi.fn(),
  conversationListProps: {
    conversations: [],
    deleting: false,
    loading: false,
    onDeleteMany: vi.fn(async () => {}),
    onRename: vi.fn(),
    onSearch: vi.fn(),
    onSelect: vi.fn(),
    refetch: vi.fn(),
    runningConversationIds: new Set<string>(),
    search: '',
  },
  createConversation: vi.fn(),
  creatingConversation: false,
  enabled: true,
  open: true,
  openAssistant: vi.fn(),
  selectConversation: vi.fn(),
  setConversationSearch: vi.fn(),
}))

vi.mock('./runtime-context', () => ({
  useAIAssistantRuntime: () => runtime,
}))

vi.mock('./chat-surface', () => ({
  AIAssistantChatSurface: ({ onConversationsOpenChange }: {
    onConversationsOpenChange?: (open: boolean) => void
  }) => (
    <div>
      <button type="button" onClick={() => onConversationsOpenChange?.(true)}>Open conversations</button>
      <button type="button" onClick={() => onConversationsOpenChange?.(false)}>Close conversations</button>
    </div>
  ),
}))

beforeEach(() => {
  runtime.enabled = true
  runtime.open = true
  runtime.closeAssistant.mockClear()
  runtime.openAssistant.mockClear()
})

describe('ai assistant desktop host view', () => {
  it('reports controlled conversation and chat view changes', async () => {
    const user = userEvent.setup()
    const onViewChange = vi.fn()
    const { rerender } = render(
      <AIAssistantDesktopHost view="chat" onViewChange={onViewChange} />,
    )

    await user.click(screen.getByRole('button', { name: 'Open conversations' }))
    expect(onViewChange).toHaveBeenLastCalledWith('conversations')

    rerender(<AIAssistantDesktopHost view="conversations" onViewChange={onViewChange} />)
    await user.click(screen.getByRole('button', { name: 'Close conversations' }))
    expect(onViewChange).toHaveBeenLastCalledWith('chat')
  })
})
