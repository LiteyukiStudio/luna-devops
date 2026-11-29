import type { AIUIAction } from '@/api'
import { Check, ChevronRight, Compass, LoaderCircle, MessageCircle, Wrench } from 'lucide-react'
import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { isAIUIActionRepeatable, parseAIOptionActions } from './actions'
import { AIOptionLeadingVisual } from './option-visual'

/**
 * 助手给出的下一步选项。
 * inline：回复内的紧凑按钮组；welcome：空会话欢迎页里按页面上下文给出的建议问题卡片。
 */
export function AIOptionsBar({ actions, placement = 'inline', sourceKey, surface = 'window', onAction }: {
  actions: AIUIAction[]
  placement?: 'inline' | 'welcome'
  sourceKey: string
  surface?: 'page' | 'window'
  onAction: (action: AIUIAction) => Promise<boolean>
}) {
  const { t } = useTranslation()
  const reduceMotion = useReducedMotion()
  const [pendingKeys, setPendingKeys] = useState<Set<string>>(() => new Set())
  const [selectedKeys, setSelectedKeys] = useState<Set<string>>(() => new Set())
  const pendingKeysRef = useRef(new Set<string>())
  const selectedKeysRef = useRef(new Set<string>())
  const options = useMemo(() => parseAIOptionActions(actions), [actions])
  const page = surface === 'page'
  const visualType = options[0]?.visual?.type
  const showVisuals = Boolean(visualType && options.every(option => option.visual?.type === visualType))

  if (options.length === 0)
    return null

  const choose = async (action: AIUIAction, key: string) => {
    const repeatable = isAIUIActionRepeatable(action)
    if (pendingKeysRef.current.has(key) || (!repeatable && selectedKeysRef.current.has(key)))
      return
    try {
      pendingKeysRef.current.add(key)
      setPendingKeys(current => new Set(current).add(key))
      const success = await onAction(action)
      if (!success) {
        toast.error(t('aiAssistant.actions.unavailable'))
        return
      }
      if (!repeatable) {
        selectedKeysRef.current.add(key)
        setSelectedKeys(current => new Set(current).add(key))
      }
    }
    catch (error) {
      toast.error(error instanceof Error ? error.message : t('aiAssistant.actions.unavailable'))
    }
    finally {
      pendingKeysRef.current.delete(key)
      setPendingKeys((current) => {
        const next = new Set(current)
        next.delete(key)
        return next
      })
    }
  }

  const welcome = placement === 'welcome'
  return (
    <section
      aria-label={t('aiAssistant.options.suggested')}
      className="min-w-0"
      data-ai-options-placement={placement}
      data-ai-options-surface={surface}
    >
      <AnimatePresence initial mode="popLayout">
        <motion.div
          key={sourceKey}
          animate={{ opacity: 1, y: 0 }}
          className={cn('min-w-0', welcome ? 'flex flex-col gap-2.5' : 'flex flex-wrap gap-2 py-0.5')}
          exit={{ opacity: 0 }}
          initial={reduceMotion ? { opacity: 0 } : { opacity: 0, y: 6 }}
          transition={{ duration: reduceMotion ? 0.1 : 0.18, ease: [0.2, 0, 0, 1] }}
        >
          {options.map((action, index) => {
            const hasUniqueId = Boolean(action.id && options.filter(item => item.id === action.id).length === 1)
            const key = hasUniqueId
              ? `${sourceKey}:id:${action.id}`
              : action.id
                ? `${sourceKey}:id:${action.id}:${index}`
                : `${sourceKey}:${action.type}-${JSON.stringify(action.payload)}-${index}`
            const selected = selectedKeys.has(key)
            const pending = pendingKeys.has(key)
            const repeatable = isAIUIActionRepeatable(action)
            const label = action.label ?? t(`aiAssistant.actions.${action.type}`)
            const visual = (pending || selected || showVisuals) && (
              <span className="grid size-4 shrink-0 place-items-center" data-ai-option-visual>
                {pending && <LoaderCircle className="size-3.5 animate-spin motion-reduce:animate-none" />}
                {!pending && selected && <Check className="size-3.5" />}
                {!pending && !selected && showVisuals && action.visual && <AIOptionLeadingVisual visual={action.visual} />}
              </span>
            )
            const position = <span className="sr-only">{t('aiAssistant.options.position', { current: index + 1, total: options.length })}</span>
            if (welcome) {
              const detail = action.description || (action.type === 'send_message' ? action.payload.message : undefined)
              const FallbackIcon = action.type === 'navigate' ? Compass : action.type === 'request_tool' ? Wrench : MessageCircle
              const isAlertInsight = action.tone === 'danger'
              return (
                <button
                  key={key}
                  aria-pressed={selected}
                  className={cn(
                    'group/welcome-card relative flex min-h-14 w-full min-w-0 cursor-pointer items-center gap-3 overflow-hidden rounded-2xl border bg-surface-subtle/85 px-3.5 py-2.5 text-left outline-none backdrop-blur-[2px] transition-[translate,background-color,border-color,box-shadow] duration-200 ease-[cubic-bezier(0.16,1,0.3,1)] hover:translate-x-1 hover:bg-surface focus-visible:translate-x-1 focus-visible:bg-surface focus-visible:ring-2 focus-visible:ring-ring/40 active:translate-x-0.5 disabled:pointer-events-none disabled:opacity-60 motion-reduce:translate-none motion-reduce:transition-none',
                    isAlertInsight
                      ? 'border-warning-border/70 hover:border-warning-border hover:shadow-[0_4px_20px_-4px_color-mix(in_oklab,var(--status-warning)_20%,transparent)] focus-visible:border-warning'
                      : 'border-border/80 hover:border-primary-border hover:shadow-[0_4px_20px_-4px_color-mix(in_oklab,var(--primary)_18%,transparent)] focus-visible:border-primary',
                    page && 'pointer-coarse:min-h-16',
                  )}
                  data-ai-option-tone={action.tone ?? 'default'}
                  disabled={pending || (!repeatable && selected)}
                  type="button"
                  onClick={() => void choose(action, key)}
                >
                  <span
                    aria-hidden="true"
                    className={cn(
                      'pointer-events-none absolute top-1/2 left-1 h-6 w-1 -translate-y-1/2 scale-y-40 rounded-full opacity-0 transition-[scale,opacity] duration-200 ease-[cubic-bezier(0.16,1,0.3,1)] group-hover/welcome-card:scale-y-100 group-hover/welcome-card:opacity-100 group-focus-visible/welcome-card:scale-y-100 group-focus-visible/welcome-card:opacity-100 motion-reduce:scale-none motion-reduce:transition-none',
                      isAlertInsight ? 'bg-warning' : 'bg-primary',
                    )}
                  />
                  <span
                    className={cn(
                      'grid size-10 shrink-0 place-items-center rounded-xl transition-colors duration-200 ease-[cubic-bezier(0.16,1,0.3,1)] motion-reduce:transition-none',
                      isAlertInsight
                        ? 'bg-warning-subtle/80 text-warning group-hover/welcome-card:bg-warning-subtle group-hover/welcome-card:text-warning group-focus-visible/welcome-card:bg-warning-subtle group-focus-visible/welcome-card:text-warning'
                        : 'bg-muted/75 text-muted-foreground group-hover/welcome-card:bg-primary-subtle group-hover/welcome-card:text-primary-text group-focus-visible/welcome-card:bg-primary-subtle group-focus-visible/welcome-card:text-primary-text',
                    )}
                    data-ai-option-visual={showVisuals || pending || selected ? '' : undefined}
                  >
                    {pending
                      ? <LoaderCircle className="size-[18px] animate-spin motion-reduce:animate-none" />
                      : selected
                        ? <Check className="size-[18px]" />
                        : action.visual
                          ? <AIOptionLeadingVisual iconClassName="size-[18px]" visual={action.visual} />
                          : <FallbackIcon aria-hidden="true" className="size-[18px]" strokeWidth={1.75} />}
                  </span>
                  <span className="grid min-w-0 flex-1 gap-0.5">
                    <span className={cn(
                      'truncate text-sm font-medium leading-5 transition-colors duration-200 ease-[cubic-bezier(0.16,1,0.3,1)] group-hover/welcome-card:text-foreground group-focus-visible/welcome-card:text-foreground motion-reduce:transition-none',
                      isAlertInsight ? 'text-foreground' : 'text-foreground/80',
                    )}
                    >
                      {label}
                    </span>
                    {detail && <span className="truncate text-xs leading-4.5 text-muted-foreground">{detail}</span>}
                  </span>
                  <ChevronRight
                    aria-hidden="true"
                    className={cn(
                      'size-4 shrink-0 -translate-x-1.5 opacity-0 transition-[translate,opacity] duration-200 ease-[cubic-bezier(0.16,1,0.3,1)] group-hover/welcome-card:translate-x-0 group-hover/welcome-card:opacity-100 group-focus-visible/welcome-card:translate-x-0 group-focus-visible/welcome-card:opacity-100 motion-reduce:translate-none motion-reduce:transition-none',
                      isAlertInsight ? 'text-warning' : 'text-primary-text',
                    )}
                  />
                  {position}
                </button>
              )
            }
            const variant = action.tone === 'primary' ? 'secondary' : action.tone === 'danger' ? 'destructive' : 'outline'
            return (
              <Button
                key={key}
                aria-pressed={selected}
                className={cn(
                  'min-w-0 max-w-full shrink-0 shadow-none [&_svg]:size-3.5',
                  page ? 'min-h-11 px-3 text-sm pointer-fine:h-8 pointer-fine:min-h-0 pointer-fine:text-xs' : 'h-8 px-3 text-xs',
                )}
                disabled={pending || (!repeatable && selected)}
                title={label}
                variant={variant}
                onClick={() => void choose(action, key)}
              >
                {visual}
                <span className="truncate">{label}</span>
                {position}
              </Button>
            )
          })}
        </motion.div>
      </AnimatePresence>
    </section>
  )
}
