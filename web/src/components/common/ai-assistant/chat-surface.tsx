import type { ReactNode, RefObject } from 'react'
import type { AISuggestionSet } from './suggestions'
import type { AIUIAction } from '@/api'
import { Bug, ChevronDown, LoaderCircle, Maximize2, Minimize2, PanelLeft, Plus, X } from 'lucide-react'
import { useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { cn } from '@/lib/utils'
import { AIAssistantMark } from './assistant-mark'
import { AIAssistantComposer } from './composer'
import { AIAssistantDotMatrixBackdrop } from './dot-matrix-backdrop'
import { AIOptionsBar } from './options'
import { useAIAssistantRuntime } from './runtime-context'
import { AIAssistantTimeline } from './timeline'
import { useWorkspaceContextDisplay } from './workspace-context-display'

export interface AIAssistantChatSurfaceProps {
  closeLabel?: string
  conversationButtonRef?: RefObject<HTMLButtonElement | null>
  /** 提供时，左上角直接展示“会话标题/新建会话 + 下拉列表”选择器，不再使用独立侧边栏按钮。 */
  conversationDropdown?: (closePopover: () => void) => ReactNode
  conversationsOpen: boolean
  onClose?: () => void
  /** 全页切回桌面浮窗；仅在当前设备可以使用浮窗时提供。 */
  onCollapse?: () => void
  onConversationsOpenChange?: (open: boolean) => void
  /** 桌面浮窗展开为全页。 */
  onExpand?: () => void
  onToggleConversations: () => void
  showSuggestions?: boolean
  surface?: 'page' | 'window'
}

export function AIAssistantChatSurface({
  closeLabel,
  conversationButtonRef,
  conversationDropdown,
  conversationsOpen,
  onClose,
  onCollapse,
  onConversationsOpenChange,
  onExpand,
  onToggleConversations,
  showSuggestions = true,
  surface = 'window',
}: AIAssistantChatSurfaceProps) {
  const { t } = useTranslation()
  const runtime = useAIAssistantRuntime()
  const bodyRef = useRef<HTMLDivElement>(null)
  const workspaceContext = useWorkspaceContextDisplay(runtime.workspaceLocation)
  const page = surface === 'page'
  const Title = page ? 'h1' : 'h2'
  const resolvedCloseLabel = closeLabel ?? t('common.close')
  const conversationTitle = runtime.conversationTitle
  // 页面模式在触屏设备上保持 44px 命中区，精确指针设备回到 36px 的控件尺寸。
  const headerButtonClassName = cn('text-muted-foreground hover:text-foreground', page ? 'size-11 pointer-fine:size-9' : 'size-8')

  return (
    <div className="flex min-w-0 flex-1 flex-col overflow-hidden bg-surface" data-ai-assistant-surface={surface}>
      <header className={cn(
        'relative z-10 flex shrink-0 select-none items-center gap-1 border-b border-border bg-surface pt-[env(safe-area-inset-top)]',
        page
          ? 'h-[calc(3.5rem+env(safe-area-inset-top))] pl-[max(0.5rem,env(safe-area-inset-left))] pr-[max(0.5rem,env(safe-area-inset-right))] pointer-fine:h-[calc(3rem+env(safe-area-inset-top))]'
          : 'h-12 px-2.5',
      )}
      >
        {conversationDropdown
          ? (
              <>
                <Popover
                  open={conversationsOpen}
                  onOpenChange={open => onConversationsOpenChange ? onConversationsOpenChange(open) : onToggleConversations()}
                >
                  <PopoverTrigger asChild>
                    <Button
                      ref={conversationButtonRef}
                      aria-expanded={conversationsOpen}
                      aria-label={t('aiAssistant.conversations.title')}
                      className={cn(
                        'max-w-[min(17rem,62%)] min-w-0 justify-start gap-1.5 rounded-lg px-2.5 text-sm font-medium text-foreground hover:bg-muted data-[state=open]:bg-muted',
                        page ? 'h-10 pointer-fine:h-8' : 'h-8',
                      )}
                      title={conversationTitle || t('aiAssistant.conversations.new')}
                      variant="ghost"
                    >
                      <span className="truncate">{conversationTitle || t('aiAssistant.conversations.new')}</span>
                      <ChevronDown
                        aria-hidden="true"
                        className={cn('size-4 shrink-0 text-muted-foreground transition-transform duration-200 motion-reduce:transition-none', conversationsOpen && 'rotate-180')}
                      />
                    </Button>
                  </PopoverTrigger>
                  <PopoverContent
                    align="start"
                    className="flex max-h-[min(29rem,calc(100dvh-4.5rem))] w-[min(22.5rem,calc(100vw-1.5rem))] flex-col overflow-hidden rounded-2xl p-2.5"
                    sideOffset={8}
                  >
                    {conversationDropdown(() => (onConversationsOpenChange ? onConversationsOpenChange(false) : onToggleConversations()))}
                  </PopoverContent>
                </Popover>
                <Title className="sr-only">{conversationTitle || t('aiAssistant.title')}</Title>
                <div className="flex-1" />
              </>
            )
          : (
              <>
                <Button
                  ref={conversationButtonRef}
                  aria-expanded={conversationsOpen}
                  aria-label={t('aiAssistant.conversations.title')}
                  aria-pressed={conversationsOpen}
                  className={cn(headerButtonClassName, conversationsOpen && 'bg-muted text-foreground')}
                  size="icon"
                  title={t('aiAssistant.conversations.title')}
                  variant="ghost"
                  onClick={onToggleConversations}
                >
                  <PanelLeft />
                </Button>
                <div className="flex min-w-0 flex-1 items-center gap-2 px-1">
                  {!conversationTitle && <AIAssistantMark className="max-[359px]:hidden" />}
                  <Title className="min-w-0 truncate text-sm font-medium leading-5" title={conversationTitle || undefined}>
                    {conversationTitle || t('aiAssistant.title')}
                  </Title>
                </div>
              </>
            )}
        {runtime.canDebugInternalTools && (
          <Button
            aria-label={t(runtime.toolDebugMode.enabled ? 'aiAssistant.toolDebug.disable' : 'aiAssistant.toolDebug.enable')}
            aria-pressed={runtime.toolDebugMode.enabled}
            className={cn(headerButtonClassName, runtime.toolDebugMode.enabled && 'bg-warning-subtle text-warning hover:bg-warning-subtle hover:text-warning')}
            size="icon"
            title={t(runtime.toolDebugMode.enabled ? 'aiAssistant.toolDebug.disable' : 'aiAssistant.toolDebug.enable')}
            variant="ghost"
            onClick={runtime.toolDebugMode.toggle}
          >
            <Bug />
          </Button>
        )}
        <Button
          aria-label={t('aiAssistant.conversations.new')}
          className={headerButtonClassName}
          disabled={runtime.creatingConversation || !runtime.canCreateConversation}
          size="icon"
          title={t('aiAssistant.conversations.new')}
          variant="ghost"
          onClick={runtime.createConversation}
        >
          {runtime.creatingConversation ? <LoaderCircle className="animate-spin motion-reduce:animate-none" /> : <Plus />}
        </Button>
        {onExpand && (
          <Button aria-label={t('aiAssistant.expand')} className={headerButtonClassName} size="icon" title={t('aiAssistant.expand')} variant="ghost" onClick={onExpand}>
            <Maximize2 />
          </Button>
        )}
        {onCollapse && (
          <Button aria-label={t('aiAssistant.collapse')} className={headerButtonClassName} size="icon" title={t('aiAssistant.collapse')} variant="ghost" onClick={onCollapse}>
            <Minimize2 />
          </Button>
        )}
        {onClose && (
          <Button aria-label={resolvedCloseLabel} className={headerButtonClassName} size="icon" title={resolvedCloseLabel} variant="ghost" onClick={onClose}>
            <X />
          </Button>
        )}
      </header>
      <div ref={bodyRef} className="relative flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
        <AIAssistantDotMatrixBackdrop containerRef={bodyRef} />
        <div className="relative z-10 flex min-h-0 min-w-0 flex-1 overflow-hidden">
          <AIAssistantTimeline
            {...runtime.timelineProps}
            emptyState={(
              <AIAssistantWelcome
                suggestions={showSuggestions ? runtime.suggestions : null}
                surface={surface}
                onAction={runtime.executeAction}
              />
            )}
            surface={surface}
          />
        </div>
        <AIAssistantComposer
          {...runtime.composerProps}
          contextKind={workspaceContext.kind}
          contextLabel={workspaceContext.label}
          surface={surface}
        />
      </div>
    </div>
  )
}

function AIAssistantWelcome({ suggestions, surface, onAction }: {
  suggestions: AISuggestionSet | null
  surface: 'page' | 'window'
  onAction: (action: AIUIAction) => Promise<boolean>
}) {
  const { t } = useTranslation()
  const page = surface === 'page'
  return (
    <div className={cn('mx-auto grid min-h-full w-full content-center gap-6 py-6', page ? 'max-w-md' : 'max-w-[23.5rem]')} data-ai-welcome>
      <div className="grid justify-items-center gap-3 text-center">
        <AIAssistantMark size="lg" />
        <div className="grid gap-1.5">
          <p className="text-lg font-semibold leading-7 text-foreground">{t('aiAssistant.emptyTitle')}</p>
          <p className="mx-auto max-w-sm text-sm leading-6 text-muted-foreground">{t('aiAssistant.empty')}</p>
        </div>
      </div>
      {suggestions && (
        <AIOptionsBar
          actions={suggestions.actions}
          placement="welcome"
          sourceKey={suggestions.sourceKey}
          surface={surface}
          onAction={onAction}
        />
      )}
    </div>
  )
}
