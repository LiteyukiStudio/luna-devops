import type { ReactNode } from 'react'
import type { SurfaceVariant } from './surface'
import { cn } from '@/lib/utils'
import { Surface } from './surface'

/** 页面内区块的统一标题、说明、图标和操作布局。 */
export function Section({ bodyClassName, children, className, description, icon, title, tools, variant = 'plain' }: {
  bodyClassName?: string
  children?: ReactNode
  className?: string
  description?: ReactNode
  icon?: ReactNode
  title: ReactNode
  tools?: ReactNode
  variant?: SurfaceVariant
}) {
  const isLayered = variant === 'bordered' || variant === 'layered' || variant === 'raised'

  if (isLayered) {
    return (
      <Surface
        className={cn(
          'flex flex-col overflow-x-clip bg-(--kumo-table-elevated)',
          className,
        )}
        data-layered=""
        variant={variant}
      >
        <div className="flex min-w-0 shrink-0 flex-wrap items-start justify-between gap-3 px-4 py-3" data-slot="section-header">
          <div className="flex min-w-0 items-start gap-2">
            {icon && <span className="mt-0.5 shrink-0 text-muted-foreground">{icon}</span>}
            <div className="min-w-0">
              <h2 className="text-[14.5px] font-semibold text-foreground">{title}</h2>
              {description && <div className="mt-0.5 text-xs leading-5 text-muted-foreground">{description}</div>}
            </div>
          </div>
          {tools && <div className="flex shrink-0 flex-wrap items-center gap-2">{tools}</div>}
        </div>
        {children !== undefined && children !== null && children !== false && (
          <div
            className={cn(
              'mx-1 mb-1 grid min-w-0 flex-1 grid-cols-1 content-start gap-4 rounded-[calc(var(--radius-container)-2px)] border border-(--kumo-button-line) bg-surface p-5',
              bodyClassName,
            )}
            data-slot="section-body"
          >
            {children}
          </div>
        )}
      </Surface>
    )
  }

  return (
    <Surface className={cn('grid grid-cols-1 gap-4', variant !== 'plain' && 'p-6', className)} variant={variant}>
      <div className="flex min-w-0 flex-wrap items-start justify-between gap-3">
        <div className="flex min-w-0 items-start gap-2">
          {icon && <span className="mt-0.5 shrink-0 text-muted-foreground">{icon}</span>}
          <div className="min-w-0">
            <h2 className="text-base font-semibold text-foreground">{title}</h2>
            {description && <div className="mt-1 text-sm text-muted-foreground">{description}</div>}
          </div>
        </div>
        {tools && <div className="flex shrink-0 flex-wrap items-center gap-2">{tools}</div>}
      </div>
      {children}
    </Surface>
  )
}
