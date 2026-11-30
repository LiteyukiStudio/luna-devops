import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createRef } from 'react'
import { describe, expect, it, vi } from 'vitest'
import i18next from '@/i18n'
import { AIAssistantComposer } from './composer'

function renderComposer({ activeRun = false, onCancel = vi.fn(), onDraftChange = vi.fn(), onSubmit = vi.fn(), surface = 'window' as 'page' | 'window' } = {}) {
  render(
    <AIAssistantComposer
      activeRun={activeRun}
      canceling={false}
      canCancel={activeRun}
      draft="测试消息"
      inputRef={createRef<HTMLTextAreaElement>()}
      models={[{ id: 'aimod_test', name: 'Test model', maxContextTokens: 128_000, maxOutputTokens: 16_000 }]}
      selectedModelId="aimod_test"
      sending={false}
      submitting={false}
      surface={surface}
      waitingInput={false}
      onCancel={onCancel}
      onDraftChange={onDraftChange}
      onSubmit={onSubmit}
    />,
  )
  return {
    input: screen.getByRole('textbox', { name: i18next.t('aiAssistant.inputLabel') }),
    onCancel,
    onDraftChange,
    onSubmit,
  }
}

describe('ai assistant composer keyboard submission', () => {
  it('renders the conversation model picker inside the composer and locks it during a run', () => {
    const { rerender } = render(
      <AIAssistantComposer
        activeRun={false}
        canceling={false}
        canCancel={false}
        draft=""
        inputRef={createRef<HTMLTextAreaElement>()}
        models={[{ id: 'aimod_test', name: 'Test model', maxContextTokens: 128_000, maxOutputTokens: 16_000 }]}
        selectedModelId="aimod_test"
        sending={false}
        submitting={false}
        waitingInput={false}
        onCancel={vi.fn()}
        onDraftChange={vi.fn()}
        onModelChange={vi.fn()}
        onSubmit={vi.fn()}
      />,
    )
    const picker = screen.getByRole('combobox', { name: i18next.t('aiAssistant.modelLabel') })
    expect(picker.closest('footer')).not.toBeNull()
    expect(picker).toBeEnabled()

    rerender(
      <AIAssistantComposer
        activeRun
        canceling={false}
        canCancel
        draft=""
        inputRef={createRef<HTMLTextAreaElement>()}
        models={[{ id: 'aimod_test', name: 'Test model', maxContextTokens: 128_000, maxOutputTokens: 16_000 }]}
        modelSelectionDisabled
        selectedModelId="aimod_test"
        sending={false}
        submitting={false}
        waitingInput={false}
        onCancel={vi.fn()}
        onDraftChange={vi.fn()}
        onModelChange={vi.fn()}
        onSubmit={vi.fn()}
      />,
    )
    expect(screen.getByRole('combobox', { name: i18next.t('aiAssistant.modelLabel') })).toBeDisabled()
  })

  it('does not submit when Enter confirms an IME candidate', () => {
    const onSubmit = vi.fn()
    const { input } = renderComposer({ onSubmit })

    fireEvent.keyDown(input, { key: 'Enter', isComposing: true })
    fireEvent.keyDown(input, { key: 'Enter', keyCode: 229 })

    expect(onSubmit).not.toHaveBeenCalled()
  })

  it('enforces the input limit by UTF-8 bytes instead of character count', () => {
    const onSubmit = vi.fn()
    render(
      <AIAssistantComposer
        activeRun={false}
        canceling={false}
        canCancel={false}
        draft="中文"
        inputRef={createRef<HTMLTextAreaElement>()}
        maxInputBytes={4}
        models={[{ id: 'aimod_test', name: 'Test model', maxContextTokens: 128_000, maxOutputTokens: 16_000 }]}
        selectedModelId="aimod_test"
        sending={false}
        submitting={false}
        waitingInput={false}
        onCancel={vi.fn()}
        onDraftChange={vi.fn()}
        onSubmit={onSubmit}
      />,
    )

    const input = screen.getByRole('textbox', { name: i18next.t('aiAssistant.inputLabel') })
    expect(input).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByRole('alert')).toHaveTextContent(i18next.t('aiAssistant.inputTooLarge', { limit: '4 B' }))
    expect(screen.getByRole('button', { name: i18next.t('aiAssistant.send') })).toBeDisabled()

    fireEvent.keyDown(input, { key: 'Enter' })
    expect(onSubmit).not.toHaveBeenCalled()
  })

  it('submits with plain Enter and keeps Shift+Enter for a newline', () => {
    const onSubmit = vi.fn()
    const { input } = renderComposer({ onSubmit })

    fireEvent.keyDown(input, { key: 'Enter', shiftKey: true })
    expect(onSubmit).not.toHaveBeenCalled()

    fireEvent.keyDown(input, { key: 'Enter' })
    expect(onSubmit).toHaveBeenCalledOnce()
  })

  it('unifies Enter to submit and Shift+Enter for newlines on a page surface while also supporting command shortcuts', () => {
    const onSubmit = vi.fn()
    const { input } = renderComposer({ onSubmit, surface: 'page' })

    fireEvent.keyDown(input, { key: 'Enter', shiftKey: true })
    expect(onSubmit).not.toHaveBeenCalled()

    fireEvent.keyDown(input, { key: 'Enter' })
    fireEvent.keyDown(input, { key: 'Enter', ctrlKey: true })
    fireEvent.keyDown(input, { key: 'Enter', metaKey: true })
    expect(onSubmit).toHaveBeenCalledTimes(3)
    expect(screen.getByRole('button', { name: i18next.t('aiAssistant.send') })).toHaveClass('size-11')
    expect(document.querySelector('[data-ai-composer-submit-visual]')).toHaveClass('size-7')
    expect(document.querySelector('[data-ai-composer-model-visual]')).toHaveClass('h-7', 'px-2.5', 'text-xs')
    expect(input.closest('footer')).toHaveClass(
      'pl-[max(0.75rem,env(safe-area-inset-left))]',
      'pr-[max(0.75rem,env(safe-area-inset-right))]',
    )
    expect(screen.getByText(i18next.t('aiAssistant.securityHint'))).toBeInTheDocument()
  })

  it('uses a 44px stop target on a page surface', () => {
    renderComposer({ activeRun: true, surface: 'page' })

    expect(screen.getByRole('button', { name: i18next.t('aiAssistant.stop') })).toHaveClass('size-11')
    expect(document.querySelector('[data-ai-composer-stop-visual]')).toHaveClass('size-7')
  })

  it('shows the latest confirmed conversation context as a ring with a formatted tooltip label', () => {
    render(
      <AIAssistantComposer
        activeRun={false}
        canceling={false}
        canCancel={false}
        contextUsage={{ status: 'reported', runId: 'run-1', modelId: 'aimod_test', usedTokens: 74_600, maxContextTokensSnapshot: 524_000, recordedAt: '2026-08-24T00:00:00Z' }}
        draft="测试消息"
        inputRef={createRef<HTMLTextAreaElement>()}
        models={[{ id: 'aimod_test', name: 'Test model', maxContextTokens: 524_000, maxOutputTokens: 16_000 }]}
        selectedModelId="aimod_test"
        sending={false}
        submitting={false}
        waitingInput={false}
        onCancel={vi.fn()}
        onDraftChange={vi.fn()}
        onModelChange={vi.fn()}
        onSubmit={vi.fn()}
      />,
    )
    const ring = document.querySelector('[aria-label*="74.6/524k"]')
    expect(ring).not.toBeNull()
    expect(ring?.getAttribute('aria-label')).not.toContain('74.6k')
    expect(ring?.getAttribute('aria-label')).toContain('14%')
  })

  it('shows only the current context usage in the ring tooltip', async () => {
    const user = userEvent.setup()
    render(
      <AIAssistantComposer
        activeRun={false}
        canceling={false}
        canCancel={false}
        contextUsage={{ status: 'reported', runId: 'run-1', modelId: 'aimod_test', usedTokens: 25_600, maxContextTokensSnapshot: 128_000, recordedAt: '2026-08-24T00:00:00Z' }}
        draft="测试消息"
        inputRef={createRef<HTMLTextAreaElement>()}
        models={[{ id: 'aimod_test', name: 'Test model', maxContextTokens: 128_000, maxOutputTokens: 16_000 }]}
        selectedModelId="aimod_test"
        sending={false}
        submitting={false}
        waitingInput={false}
        onCancel={vi.fn()}
        onDraftChange={vi.fn()}
        onModelChange={vi.fn()}
        onSubmit={vi.fn()}
      />,
    )
    const contextRing = document.querySelector('[aria-label*="/128k"]')
    expect(contextRing).not.toBeNull()
    await user.hover(contextRing!)
    expect(await screen.findByRole('tooltip')).toHaveTextContent(i18next.t('aiAssistant.contextUsage', { used: '25.6', total: '128k', percent: 20 }))
  })

  it('shows zero usage for a new conversation before its first model call', async () => {
    const user = userEvent.setup()
    render(
      <AIAssistantComposer
        activeRun={false}
        canceling={false}
        canCancel={false}
        draft=""
        inputRef={createRef<HTMLTextAreaElement>()}
        isNewConversation
        models={[{ id: 'aimod_test', name: 'Test model', maxContextTokens: 128_000, maxOutputTokens: 16_000 }]}
        selectedModelId="aimod_test"
        sending={false}
        submitting={false}
        waitingInput={false}
        onCancel={vi.fn()}
        onDraftChange={vi.fn()}
        onModelChange={vi.fn()}
        onSubmit={vi.fn()}
      />,
    )

    const ring = screen.getByRole('button', {
      name: i18next.t('aiAssistant.contextUsage', { used: '0', total: '128k', percent: 0 }),
    })
    await user.hover(ring)
    expect(await screen.findByRole('tooltip')).toHaveTextContent(i18next.t('aiAssistant.contextUsage', { used: '0', total: '128k', percent: 0 }))
  })

  it('shows unavailable Provider usage as a gray ring without persistent copy', async () => {
    const user = userEvent.setup()
    render(
      <AIAssistantComposer
        activeRun={false}
        canceling={false}
        canCancel={false}
        draft="测试消息"
        inputRef={createRef<HTMLTextAreaElement>()}
        models={[{ id: 'aimod_current', name: 'Current', maxContextTokens: 128_000, maxOutputTokens: 16_000 }]}
        contextUsage={{ status: 'reported', runId: 'run-1', modelId: 'aimod_previous', usedTokens: 25_600, maxContextTokensSnapshot: 64_000, recordedAt: '2026-08-24T00:00:00Z' }}
        selectedModelId="aimod_current"
        sending={false}
        submitting={false}
        waitingInput={false}
        onCancel={vi.fn()}
        onDraftChange={vi.fn()}
        onModelChange={vi.fn()}
        onSubmit={vi.fn()}
      />,
    )

    const unavailableLabel = i18next.t('aiAssistant.contextUsageUnavailable')
    const ring = screen.getByRole('button', { name: unavailableLabel })
    expect(screen.queryByText(unavailableLabel)).not.toBeInTheDocument()
    expect(document.querySelector('[aria-label*="%"]')).toBeNull()
    await user.hover(ring)
    expect(await screen.findByRole('tooltip')).toHaveTextContent(unavailableLabel)
  })

  it('keeps the draft editable but blocks submission while the current run is active', () => {
    const onCancel = vi.fn()
    const onDraftChange = vi.fn()
    const onSubmit = vi.fn()
    const { input } = renderComposer({ activeRun: true, onCancel, onDraftChange, onSubmit })

    expect(input).toBeEnabled()
    expect(input).toHaveAttribute('placeholder', i18next.t('aiAssistant.inputRunning'))

    fireEvent.change(input, { target: { value: '下一条消息' } })
    fireEvent.keyDown(input, { key: 'Enter' })

    expect(onDraftChange).toHaveBeenCalledWith('下一条消息')
    expect(onSubmit).not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole('button', { name: i18next.t('aiAssistant.stop') }))
    expect(onCancel).toHaveBeenCalledOnce()
  })

  it('shows transparent background task waiting status and keeps Stop enabled when waitingExternal is true', async () => {
    await i18next.changeLanguage('zh-CN')
    const onCancel = vi.fn()
    const { container } = render(
      <AIAssistantComposer
        activeRun
        canceling={false}
        canCancel
        draft=""
        inputRef={createRef<HTMLTextAreaElement>()}
        models={[{ id: 'aimod_test', name: 'Test model', maxContextTokens: 128_000, maxOutputTokens: 16_000 }]}
        selectedModelId="aimod_test"
        sending={false}
        submitting={false}
        waitingExternal
        waitingInput={false}
        onCancel={onCancel}
        onDraftChange={vi.fn()}
        onSubmit={vi.fn()}
      />,
    )

    const statusBar = container.querySelector('[data-ai-waiting-external]')
    expect(statusBar).not.toBeNull()
    expect(statusBar).toHaveTextContent('正在等待后台构建/发布任务完成，完成后将自动继续下一步…')
    expect(container.querySelector('[data-ai-composer-state="waiting_external"]')).not.toBeNull()

    fireEvent.click(screen.getByRole('button', { name: i18next.t('aiAssistant.stop') }))
    expect(onCancel).toHaveBeenCalledOnce()
  })

  it('renders the approval mode selector, keeps it enabled during an active run, and displays full-access warning notice', async () => {
    Object.defineProperty(Element.prototype, 'scrollIntoView', { configurable: true, value: vi.fn() })
    await i18next.changeLanguage('zh-CN')
    const onApprovalModeChange = vi.fn()
    const { container, rerender } = render(
      <AIAssistantComposer
        activeRun
        approvalMode="default"
        canceling={false}
        canCancel
        draft=""
        inputRef={createRef<HTMLTextAreaElement>()}
        models={[{ id: 'aimod_test', name: 'Test model', maxContextTokens: 128_000, maxOutputTokens: 16_000 }]}
        modelSelectionDisabled
        selectedModelId="aimod_test"
        sending={false}
        submitting={false}
        waitingInput={false}
        onApprovalModeChange={onApprovalModeChange}
        onCancel={vi.fn()}
        onDraftChange={vi.fn()}
        onSubmit={vi.fn()}
      />,
    )

    const modePicker = screen.getByRole('combobox', { name: i18next.t('aiAssistant.approvalMode.label') })
    expect(modePicker).toBeEnabled()
    expect(modePicker).toHaveAttribute('data-ai-approval-mode', 'default')
    expect(container.querySelector('[data-ai-full-access-notice]')).toBeNull()

    fireEvent.keyDown(modePicker, { key: 'ArrowDown' })
    fireEvent.click(await screen.findByRole('option', { name: /完全访问/ }))
    expect(onApprovalModeChange).toHaveBeenCalledWith('full_access')

    rerender(
      <AIAssistantComposer
        activeRun
        approvalMode="full_access"
        canceling={false}
        canCancel
        draft=""
        inputRef={createRef<HTMLTextAreaElement>()}
        models={[{ id: 'aimod_test', name: 'Test model', maxContextTokens: 128_000, maxOutputTokens: 16_000 }]}
        modelSelectionDisabled
        selectedModelId="aimod_test"
        sending={false}
        submitting={false}
        waitingInput={false}
        onApprovalModeChange={onApprovalModeChange}
        onCancel={vi.fn()}
        onDraftChange={vi.fn()}
        onSubmit={vi.fn()}
      />,
    )
    expect(container.querySelector('[data-ai-full-access-notice="true"]')).toHaveTextContent(
      i18next.t('aiAssistant.approvalMode.fullAccessNotice'),
    )
  })

  it('renders the workspace context indicator in the outer shell header above the input card', () => {
    const { container } = render(
      <AIAssistantComposer
        activeRun={false}
        canceling={false}
        canCancel={false}
        contextKind="application"
        contextLabel="应用：Demo / Web"
        draft=""
        inputRef={createRef<HTMLTextAreaElement>()}
        models={[{ id: 'aimod_test', name: 'Test model', maxContextTokens: 128_000, maxOutputTokens: 16_000 }]}
        selectedModelId="aimod_test"
        sending={false}
        submitting={false}
        waitingInput={false}
        onCancel={vi.fn()}
        onDraftChange={vi.fn()}
        onSubmit={vi.fn()}
      />,
    )

    const shell = container.querySelector('[data-ai-composer-shell]')
    const contextHeader = container.querySelector('[data-ai-composer-context]')
    const innerCard = container.querySelector('[data-ai-composer-state]')
    expect(shell).not.toBeNull()
    expect(contextHeader).toHaveTextContent('应用：Demo / Web')
    expect(shell?.firstElementChild).toBe(contextHeader)
    expect(shell?.lastElementChild).toBe(innerCard)
  })

  it('shows loading state instead of modelUnavailable error banner while models are loading', () => {
    render(
      <AIAssistantComposer
        activeRun={false}
        canceling={false}
        canCancel={false}
        draft=""
        inputRef={createRef<HTMLTextAreaElement>()}
        modelAvailable={false}
        models={[]}
        modelsLoading
        sending={false}
        submitting={false}
        waitingInput={false}
        onCancel={vi.fn()}
        onDraftChange={vi.fn()}
        onSubmit={vi.fn()}
      />,
    )

    const picker = screen.getByRole('combobox', { name: i18next.t('aiAssistant.modelLabel') })
    expect(picker).toHaveTextContent(i18next.t('common.loading'))
    expect(picker).not.toHaveTextContent(i18next.t('aiAssistant.modelEmpty'))
    expect(screen.queryByText(i18next.t('aiAssistant.modelUnavailable'))).not.toBeInTheDocument()
    expect(screen.queryByLabelText(i18next.t('aiAssistant.contextUsageUnavailable'))).not.toBeInTheDocument()
  })

  it('uses high-contrast primary foreground arrow when enabled, keeps primary surface while sending, and avoids double-dimming when disabled across window and page surfaces', () => {
    const baseProps = {
      activeRun: false,
      canceling: false,
      canCancel: false,
      inputRef: createRef<HTMLTextAreaElement>(),
      models: [{ id: 'aimod_test', name: 'Test model', maxContextTokens: 128_000, maxOutputTokens: 16_000 }],
      selectedModelId: 'aimod_test',
      sending: false,
      submitting: false,
      waitingInput: false,
      onCancel: vi.fn(),
      onDraftChange: vi.fn(),
      onSubmit: vi.fn(),
    }

    const { container, rerender } = render(<AIAssistantComposer {...baseProps} draft="" surface="window" />)
    const windowButton = screen.getByRole('button', { name: i18next.t('aiAssistant.send') })
    expect(windowButton).toBeDisabled()
    expect(windowButton).toHaveAttribute('data-idle-disabled', '')
    expect(windowButton).toHaveClass('disabled:bg-none', 'disabled:bg-muted', 'disabled:opacity-100')

    rerender(<AIAssistantComposer {...baseProps} draft="你好" surface="window" />)
    expect(windowButton).toBeEnabled()
    expect(windowButton).not.toHaveAttribute('data-idle-disabled')
    expect(windowButton).toHaveClass('kumo-btn-primary', 'text-primary-foreground')

    rerender(<AIAssistantComposer {...baseProps} draft="你好" sending surface="window" />)
    expect(windowButton).toBeDisabled()
    expect(windowButton).not.toHaveAttribute('data-idle-disabled')
    expect(windowButton).not.toHaveClass('disabled:bg-none')

    rerender(<AIAssistantComposer {...baseProps} draft="" surface="page" />)
    const pageButton = screen.getByRole('button', { name: i18next.t('aiAssistant.send') })
    const pageVisual = container.querySelector('[data-ai-composer-submit-visual]')
    expect(pageButton).toBeDisabled()
    expect(pageButton).toHaveClass('disabled:opacity-100', 'active:bg-transparent')
    expect(pageVisual).toHaveClass('kumo-btn-primary', 'text-primary-foreground', 'group-disabled:bg-none', 'group-disabled:bg-muted')
  })
})
