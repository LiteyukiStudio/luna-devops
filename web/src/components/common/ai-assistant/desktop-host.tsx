import type { KeyboardEvent, PointerEvent } from 'react'
import type { AIAssistantView } from './route-state'
import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useMediaQuery } from '@/lib/use-media-query'
import { AIAssistantChatSurface } from './chat-surface'
import { AIConversationList } from './conversation-list'
import {
  AI_ASSISTANT_PANEL_KEYBOARD_STEP,
  AI_ASSISTANT_PANEL_MIN_WIDTH,
  clampAssistantPanelWidth,
  maxAssistantPanelWidth,
  readAssistantPanelWidth,
  saveAssistantPanelWidth,
} from './layout'
import { useAIAssistantRuntime } from './runtime-context'

const DOCKED_PANEL_MEDIA_QUERY = '(min-width: 80rem)'

interface AIAssistantDesktopHostProps {
  view?: AIAssistantView
  /** 把停靠面板展开为全页助手；由布局层负责记住工作区位置并导航。 */
  onExpand?: () => void
  onViewChange?: (view: AIAssistantView) => void
}

/**
 * 桌面端右侧停靠面板：宽屏（xl）并排挤压工作区，较窄桌面覆盖在工作区右侧。
 * 入口在顶栏右上角，关闭后焦点回到该入口；左边缘可拖拽或用方向键调整宽度并记住。
 */
export function AIAssistantDesktopHost({ view, onExpand, onViewChange }: AIAssistantDesktopHostProps = {}) {
  const { t } = useTranslation()
  const runtime = useAIAssistantRuntime()
  const reduceMotion = useReducedMotion()
  const isDocked = useMediaQuery(DOCKED_PANEL_MEDIA_QUERY)
  const conversationButtonRef = useRef<HTMLButtonElement>(null)
  const [internalView, setInternalView] = useState<AIAssistantView>('chat')
  const [dragging, setDragging] = useState(false)
  const [preferredWidth, setPreferredWidth] = useState(readAssistantPanelWidth)
  const [viewportWidth, setViewportWidth] = useState(() => window.innerWidth)
  const panelWidth = clampAssistantPanelWidth(preferredWidth, viewportWidth)

  useEffect(() => {
    const handleResize = () => setViewportWidth(window.innerWidth)
    window.addEventListener('resize', handleResize)
    return () => window.removeEventListener('resize', handleResize)
  }, [])
  const assistantView = view ?? internalView
  const setAssistantView = (nextView: AIAssistantView) => {
    if (view === undefined)
      setInternalView(nextView)
    onViewChange?.(nextView)
  }

  if (!runtime.enabled)
    return null

  const close = () => {
    runtime.closeAssistant()
    window.setTimeout(() => document.querySelector<HTMLElement>('[data-ai-assistant-trigger]')?.focus(), 0)
  }
  const showConversations = assistantView === 'conversations'
  const { refetch, ...conversationListProps } = runtime.conversationListProps
  const chat = (
    <AIAssistantChatSurface
      conversationButtonRef={conversationButtonRef}
      conversationDropdown={closePopover => (
        <AIConversationList
          {...conversationListProps}
          canCreateConversation={runtime.canCreateConversation}
          creatingConversation={runtime.creatingConversation}
          variant="popover"
          onClearSearch={() => runtime.setConversationSearch('')}
          onCreateConversation={() => {
            runtime.createConversation()
            closePopover()
          }}
          onRetry={() => void refetch()}
          onSelect={(conversationId) => {
            runtime.selectConversation(conversationId)
            closePopover()
          }}
        />
      )}
      conversationsOpen={showConversations}
      surface="window"
      onClose={close}
      onConversationsOpenChange={open => setAssistantView(open ? 'conversations' : 'chat')}
      onExpand={onExpand}
      onToggleConversations={() => setAssistantView(showConversations ? 'chat' : 'conversations')}
    />
  )

  return (
    <AnimatePresence initial={false}>
      {runtime.open && (
        isDocked
          ? (
              <motion.aside
                key="ai-assistant-docked"
                animate={{ opacity: 1, width: panelWidth }}
                aria-label={t('aiAssistant.title')}
                className="relative z-40 flex h-full shrink-0 overflow-hidden border-l border-border bg-surface text-[13px]"
                data-ai-assistant-panel
                exit={reduceMotion ? { opacity: 0 } : { opacity: 0, width: 0, transition: { duration: 0.18, ease: [0.4, 0, 1, 1] } }}
                initial={reduceMotion ? { opacity: 0, width: panelWidth } : { opacity: 0, width: 0 }}
                transition={dragging || reduceMotion ? { duration: 0 } : { duration: 0.24, ease: [0.16, 1, 0.3, 1] }}
              >
                <div className="relative flex h-full shrink-0 overflow-hidden" style={{ width: panelWidth }}>
                  <PanelResizeHandle
                    label={t('aiAssistant.resizePanel')}
                    maxWidth={maxAssistantPanelWidth(viewportWidth)}
                    width={panelWidth}
                    onDragStateChange={setDragging}
                    onResize={setPreferredWidth}
                    onResizeEnd={saveAssistantPanelWidth}
                  />
                  {chat}
                </div>
              </motion.aside>
            )
          : (
              <motion.aside
                key="ai-assistant-overlay"
                animate={{ opacity: 1, x: 0 }}
                aria-label={t('aiAssistant.title')}
                className="fixed inset-y-0 right-0 z-40 flex max-w-[calc(100vw-2.5rem)] shrink-0 overflow-hidden border-l border-border bg-surface text-[13px] shadow-raised"
                data-ai-assistant-panel
                exit={reduceMotion ? { opacity: 0 } : { opacity: 0.95, x: '100%', transition: { duration: 0.18, ease: [0.4, 0, 1, 1] } }}
                initial={reduceMotion ? { opacity: 0 } : { opacity: 0.95, x: '100%' }}
                style={{ width: panelWidth }}
                transition={dragging || reduceMotion ? { duration: 0 } : { duration: 0.24, ease: [0.16, 1, 0.3, 1] }}
              >
                <PanelResizeHandle
                  label={t('aiAssistant.resizePanel')}
                  maxWidth={maxAssistantPanelWidth(viewportWidth)}
                  width={panelWidth}
                  onDragStateChange={setDragging}
                  onResize={setPreferredWidth}
                  onResizeEnd={saveAssistantPanelWidth}
                />
                {chat}
              </motion.aside>
            )
      )}
    </AnimatePresence>
  )
}

/** 面板左边缘的宽度拖拽条：指针拖拽实时调整，松开后保存；键盘用左右方向键步进。 */
function PanelResizeHandle({ label, maxWidth, width, onDragStateChange, onResize, onResizeEnd }: {
  label: string
  maxWidth: number
  width: number
  onDragStateChange?: (dragging: boolean) => void
  onResize: (width: number) => void
  onResizeEnd: (width: number) => void
}) {
  const dragRef = useRef<{ pointerId: number, startX: number, startWidth: number, latest: number } | null>(null)
  const [dragging, setDragging] = useState(false)
  const updateDragging = (next: boolean) => {
    setDragging(next)
    onDragStateChange?.(next)
  }
  const resizeTo = (next: number) => {
    const clamped = clampAssistantPanelWidth(next, window.innerWidth)
    onResize(clamped)
    return clamped
  }
  const finish = (event: PointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current
    if (!drag || drag.pointerId !== event.pointerId)
      return
    dragRef.current = null
    updateDragging(false)
    if (event.currentTarget.hasPointerCapture?.(event.pointerId))
      event.currentTarget.releasePointerCapture(event.pointerId)
    onResizeEnd(drag.latest)
  }
  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const delta = event.key === 'ArrowLeft' ? AI_ASSISTANT_PANEL_KEYBOARD_STEP : event.key === 'ArrowRight' ? -AI_ASSISTANT_PANEL_KEYBOARD_STEP : 0
    if (!delta)
      return
    event.preventDefault()
    onResizeEnd(resizeTo(width + delta))
  }

  return (
    <div
      aria-label={label}
      aria-orientation="vertical"
      aria-valuemax={maxWidth}
      aria-valuemin={AI_ASSISTANT_PANEL_MIN_WIDTH}
      aria-valuenow={width}
      className="absolute inset-y-0 left-0 z-30 w-1.5 cursor-col-resize touch-none outline-none select-none after:absolute after:inset-y-0 after:left-0 after:w-0.5 after:bg-primary after:opacity-0 after:transition-opacity hover:after:opacity-60 focus-visible:after:opacity-100 data-[dragging]:after:opacity-100"
      data-ai-panel-resize-handle
      data-dragging={dragging || undefined}
      role="separator"
      tabIndex={0}
      title={label}
      onKeyDown={handleKeyDown}
      onPointerCancel={finish}
      onPointerDown={(event) => {
        if (event.button !== 0)
          return
        event.preventDefault()
        dragRef.current = { pointerId: event.pointerId, startX: event.clientX, startWidth: width, latest: width }
        updateDragging(true)
        event.currentTarget.setPointerCapture?.(event.pointerId)
      }}
      onPointerMove={(event) => {
        const drag = dragRef.current
        if (!drag || drag.pointerId !== event.pointerId)
          return
        drag.latest = resizeTo(drag.startWidth + drag.startX - event.clientX)
      }}
      onPointerUp={finish}
    />
  )
}
