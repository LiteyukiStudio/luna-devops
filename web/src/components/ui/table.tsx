import type { ComponentProps } from 'react'
import { useEffect, useRef } from 'react'
import { cn } from '@/lib/utils'
import { Checkbox } from './checkbox'
import { findTableVerticalScrollParent } from './table-scroll'

export type KumoTableStickyColumn = 'left' | 'right'
export type KumoTableLayout = 'auto' | 'fixed'
export type KumoTableRowVariant = 'default' | 'selected'

/**
 * Kumo UI sticky-column styles for `<th>` and `<td>` (adapted from @cloudflare/kumo table.tsx).
 * - Horizontal pinning uses `--kumo-table-pan-x` / `--kumo-table-max-pan` from `TableFrame`
 *   so `TableFrame` only needs `overflow-x: clip` and never traps vertical `position: sticky`!
 * - 24px gradient fade on the inner edge only appears when content is actually clipped on that side.
 * - Isolated z-index hierarchy within `<table class="isolate">`:
 *   z-0 normal td | z-1 sticky td | z-2 normal th | z-3 sticky th.
 */
function stickyColumnClasses(side: KumoTableStickyColumn, element: 'head' | 'cell') {
  const translateClass = side === 'right'
    ? 'translate-x-[calc(var(--kumo-table-pan-x,0px)-var(--kumo-table-max-pan,0px))]'
    : 'translate-x-(--kumo-table-pan-x,0px)'
  const zClass = element === 'head' ? 'z-3' : 'z-1'
  const fadePosition = side === 'right' ? 'before:-left-6' : 'before:-right-6'
  const fadeVisibility = side === 'right'
    ? 'before:opacity-0 group-data-[pan-right]/frame:before:opacity-100'
    : 'before:opacity-0 group-data-[pan-left]/frame:before:opacity-100'
  const fadeBase = 'before:pointer-events-none before:absolute before:inset-y-0 before:w-6 before:transition-opacity before:duration-fast'

  if (element === 'cell') {
    const fadeGradient = side === 'right'
      ? 'before:bg-linear-to-r before:from-transparent before:to-(--kumo-table-row-bg)'
      : 'before:bg-linear-to-l before:from-transparent before:to-(--kumo-table-row-bg)'
    return cn(translateClass, zClass, 'bg-(--kumo-table-row-bg)', fadeBase, fadePosition, fadeVisibility, fadeGradient)
  }

  const fadeGradient = side === 'right'
    ? 'before:bg-linear-to-r before:from-transparent before:to-(--kumo-table-head-bg)'
    : 'before:bg-linear-to-l before:from-transparent before:to-(--kumo-table-head-bg)'
  return cn(translateClass, zClass, 'bg-(--kumo-table-head-bg)', fadeBase, fadePosition, fadeVisibility, fadeGradient)
}

function Table({
  className,
  layout = 'auto',
  striped = false,
  ...props
}: ComponentProps<'table'> & {
  layout?: KumoTableLayout
  striped?: boolean
}) {
  return (
    <table
      className={cn(
        'group/table isolate relative left-[calc(-1*var(--kumo-table-pan-x,0px))] w-max min-w-full border-separate border-spacing-0 bg-transparent caption-bottom text-left text-sm text-foreground',
        layout === 'fixed' ? 'table-fixed' : 'table-auto',
        className,
      )}
      data-slot="table"
      data-striped={striped ? '' : undefined}
      {...props}
    />
  )
}

function TableHeader({
  className,
  sticky = true,
  variant = 'compact',
  ...props
}: ComponentProps<'thead'> & {
  sticky?: boolean
  variant?: 'default' | 'compact'
}) {
  const theadRef = useRef<HTMLTableSectionElement>(null)

  useEffect(() => {
    const theadEl = theadRef.current
    if (!sticky || !theadEl)
      return

    const tableEl = theadEl.closest('table')
    if (!tableEl)
      return

    const scrollParent = findTableVerticalScrollParent(tableEl)
    let stuck = false

    const syncStuckState = () => {
      const tableRect = tableEl.getBoundingClientRect()
      const theadHeight = theadEl.getBoundingClientRect().height
      const viewportTop = scrollParent === window
        ? 0
        : (scrollParent as HTMLElement).getBoundingClientRect().top

      const nextStuck = tableRect.top < viewportTop - 0.5 && tableRect.bottom > viewportTop + theadHeight + 0.5
      if (nextStuck === stuck)
        return
      stuck = nextStuck
      if (nextStuck)
        theadEl.setAttribute('data-stuck', '')
      else
        theadEl.removeAttribute('data-stuck')
    }

    syncStuckState()
    scrollParent.addEventListener('scroll', syncStuckState, { passive: true })
    window.addEventListener('resize', syncStuckState, { passive: true })

    let resizeObserver: ResizeObserver | undefined
    if (typeof ResizeObserver !== 'undefined') {
      resizeObserver = new ResizeObserver(syncStuckState)
      resizeObserver.observe(tableEl)
      if (scrollParent !== window)
        resizeObserver.observe(scrollParent as HTMLElement)
    }

    return () => {
      scrollParent.removeEventListener('scroll', syncStuckState)
      window.removeEventListener('resize', syncStuckState)
      resizeObserver?.disconnect()
      theadEl.removeAttribute('data-stuck')
    }
  }, [sticky])

  const isCompact = variant === 'compact'
  return (
    <thead
      ref={theadRef}
      className={cn(
        'group/header',
        isCompact
          ? '[--kumo-table-head-bg:var(--kumo-table-elevated)]'
          : '[--kumo-table-head-bg:var(--kumo-table-base)] data-[stuck]:[--kumo-table-head-bg:var(--kumo-table-elevated)]',
        className,
      )}
      data-compact={isCompact ? '' : undefined}
      data-slot="table-header"
      data-sticky={sticky ? '' : undefined}
      {...props}
    />
  )
}

function TableHead({
  className,
  sticky,
  ...props
}: ComponentProps<'th'> & {
  sticky?: KumoTableStickyColumn
}) {
  return (
    <th
      className={cn(
        'group relative z-2 h-9 border-b border-(--kumo-button-line) bg-(--kumo-table-head-bg) px-3 py-2 text-left align-middle text-[12.5px] font-medium whitespace-nowrap text-muted-foreground group-data-[sticky]/header:sticky group-data-[sticky]/header:top-0 sm:px-4',
        sticky && stickyColumnClasses(sticky, 'head'),
        className,
      )}
      data-slot="table-head"
      {...props}
    />
  )
}

function TableBody({ className, ...props }: ComponentProps<'tbody'>) {
  return (
    <tbody
      className={cn('bg-(--kumo-table-base)', className)}
      data-slot="table-body"
      {...props}
    />
  )
}

function TableRow({
  className,
  variant = 'default',
  ...props
}: ComponentProps<'tr'> & {
  variant?: KumoTableRowVariant
}) {
  return (
    <tr
      className={cn(
        'group/row transition-colors duration-fast',
        variant === 'selected'
          ? '[--kumo-table-row-bg:var(--kumo-table-tint)]'
          : '[--kumo-table-row-bg:var(--kumo-table-base)] group-data-[striped]/table:even:[--kumo-table-row-bg:var(--kumo-table-elevated)] hover:[--kumo-table-row-bg:var(--kumo-table-hover)]',
        className,
      )}
      data-selected={variant === 'selected' ? 'true' : undefined}
      data-slot="table-row"
      {...props}
    />
  )
}

function TableCell({
  className,
  sticky,
  ...props
}: ComponentProps<'td'> & {
  sticky?: KumoTableStickyColumn
}) {
  return (
    <td
      className={cn(
        'relative z-0 border-b border-(--kumo-table-hairline) bg-(--kumo-table-row-bg) px-3 py-2 align-middle text-[13.5px] transition-colors duration-fast group-last/row:border-b-0 sm:px-4',
        sticky && stickyColumnClasses(sticky, 'cell'),
        className,
      )}
      data-slot="table-cell"
      {...props}
    />
  )
}

function TableFooter({ className, ...props }: ComponentProps<'tfoot'>) {
  return (
    <tfoot
      className={cn('border-t border-(--kumo-button-line) bg-(--kumo-table-elevated) font-medium', className)}
      data-slot="table-footer"
      {...props}
    />
  )
}

function TableCheckHead({
  checked,
  className,
  disabled,
  indeterminate,
  label,
  onCheckedChange,
  ...props
}: Omit<ComponentProps<typeof TableHead>, 'children'> & {
  checked?: boolean
  disabled?: boolean
  indeterminate?: boolean
  label?: string
  onCheckedChange?: (checked: boolean) => void
}) {
  return (
    <TableHead
      className={cn('w-10 leading-none', className)}
      {...props}
    >
      <Checkbox
        aria-label={label}
        checked={indeterminate ? 'indeterminate' : checked}
        className="relative before:absolute before:-inset-3 before:content-['']"
        disabled={disabled}
        onCheckedChange={value => onCheckedChange?.(value === true)}
      />
    </TableHead>
  )
}

function TableCheckCell({
  checked,
  className,
  disabled,
  indeterminate,
  label,
  onCheckedChange,
  ...props
}: Omit<ComponentProps<typeof TableCell>, 'children'> & {
  checked?: boolean
  disabled?: boolean
  indeterminate?: boolean
  label?: string
  onCheckedChange?: (checked: boolean) => void
}) {
  return (
    <TableCell
      className={cn('w-10 leading-none', className)}
      onClick={event => event.stopPropagation()}
      {...props}
    >
      <Checkbox
        aria-label={label}
        checked={indeterminate ? 'indeterminate' : checked}
        className="relative before:absolute before:-inset-3 before:content-['']"
        disabled={disabled}
        onCheckedChange={value => onCheckedChange?.(value === true)}
      />
    </TableCell>
  )
}

export {
  Table,
  TableBody,
  TableCell,
  TableCheckCell,
  TableCheckHead,
  TableFooter,
  TableHead,
  TableHeader,
  TableRow,
}
