import type { CSSProperties, KeyboardEvent, MouseEvent, ReactNode } from 'react'
import { MoreHorizontal } from 'lucide-react'
import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { TableFrame } from '@/components/ui/table-frame'
import { cn } from '@/lib/utils'
import { EmptyState } from './empty-state'
import { ErrorState } from './error-state'
import { DataListSkeleton } from './loading-states'
import { PaginationController } from './pagination'

type DataListColumnWidth = 'actions' | 'compact' | 'normal' | 'number' | 'primary' | 'secondary' | 'status'

export interface DataListColumn<T> {
  key: string
  header: ReactNode
  className?: string
  headerClassName?: string
  cellClassName?: string
  maxWidth?: number | string
  minWidth?: number | string
  mobile?: 'hidden' | 'visible'
  mobileActions?: 'collapse' | 'inline'
  sticky?: 'left' | 'right'
  width?: DataListColumnWidth
  render: (item: T) => ReactNode
}

interface DataListProps<T> {
  items: T[]
  columns: DataListColumn<T>[]
  rowKey: (item: T) => string
  title?: ReactNode
  toolbar?: ReactNode
  toolbarActions?: ReactNode
  emptyTitle: string
  /** 列表自带白底细边框外框；放进已有外框的卡片时传 false，避免框中套框。 */
  framed?: boolean
  emptyActions?: ReactNode
  emptyDescription?: ReactNode
  emptyIcon?: ReactNode
  emptyMode?: 'actionable' | 'filtered'
  /** 列表数据加载失败时替代空状态与表格；loading、error、empty 三者互斥。 */
  error?: {
    title: string
    description?: string
    onRetry?: () => void
    retrying?: boolean
  }
  loading?: boolean
  /**
   * 是否启用视口内固定高度滚动模式。
   * 启用后桌面端应用 `md:h-[calc(100dvh-...)]`，由内部 ScrollArea 承担纵向与横向滚动、吸顶表头与固定底部分页；
   * 默认 false 时不限制列表最大高度，内容自然展开并由外层页面或抽屉容器统一纵向滚动，仅保留横向滚动。
   */
  constrainedHeight?: boolean
  /**
   * 仅在 `constrainedHeight` 为 `true` 时生效：列表相对视口的纵向偏移（rem），用于计算桌面端固定高度。
   * 默认 15rem 适用于列表上方只有紧凑工具栏的页面；当列表上方存在筛选卡片或指标区等较高内容时，
   * 传入更大的偏移，避免列表底部与分页超出视口。
   */
  viewportOffset?: 15 | 20 | 24 | 28
  search?: {
    value: string
    placeholder: string
    onChange: (value: string) => void
  }
  selection?: {
    selectedKeys: string[]
    selectAllLabel: string
    selectRowLabel: (item: T) => string
    selectedLabel: string
    isRowSelectable?: (item: T) => boolean
    bulkActions?: ReactNode
    onSelectionChange: (keys: string[]) => void
  }
  pagination?: {
    page: number
    pageSize: number
    defaultPageSize?: number
    total: number
    totalPages: number
    pageInfoLabel: string
    onPageChange: (page: number) => void
    onPageSizeChange?: (pageSize: number) => void
    pageSizeOptions?: number[]
  }
  onRowClick?: (item: T) => void
  rowActionLabel?: (item: T) => string
}

// Tailwind v4 只扫描源码中的字面量类名，预定义 constrainedHeight 模式可选的视口固定高度，避免动态拼接失效。
const viewportOffsetFixedClass: Record<number, string> = {
  15: 'md:h-[calc(100dvh-15rem)]',
  20: 'md:h-[calc(100dvh-20rem)]',
  24: 'md:h-[calc(100dvh-24rem)]',
  28: 'md:h-[calc(100dvh-28rem)]',
}

function stickyColumnClass(sticky: DataListColumn<unknown>['sticky'], surface: 'header' | 'cell') {
  if (!sticky)
    return undefined

  return cn(
    'sticky',
    surface === 'cell' && (sticky === 'right' ? 'right-0 border-l-0' : 'left-0 border-r-0'),
    surface === 'header' && (sticky === 'right' ? 'right-0' : 'left-0'),
    surface === 'header' ? 'z-30 [background:var(--data-list-header-surface)]' : 'z-20 bg-card group-hover:[background:var(--data-list-row-hover)]',
  )
}

const columnWidthProfiles: Record<DataListColumnWidth, { max?: number, min: number }> = {
  actions: { min: 0 },
  compact: { min: 96, max: 144 },
  normal: { min: 144, max: 288 },
  number: { min: 80, max: 128 },
  primary: { min: 224, max: 448 },
  secondary: { min: 128, max: 224 },
  status: { min: 112, max: 176 },
}

function inferredColumnWidth(column: DataListColumn<unknown>): DataListColumnWidth {
  if (column.width)
    return column.width
  const key = column.key.toLowerCase()
  if (column.sticky === 'right' || key.includes('action'))
    return 'actions'
  if (key.includes('status') || key.includes('scope') || key.includes('state') || key.includes('enabled'))
    return 'status'
  if (key.includes('count') || key.includes('size') || key.includes('total') || key.includes('amount') || key.includes('cost'))
    return 'number'
  if (key.includes('time') || key.includes('date') || key.includes('stage') || key.includes('role'))
    return 'compact'
  if (key.includes('description') || key.includes('message') || key.includes('image') || key.includes('url') || key.includes('endpoint'))
    return 'normal'
  if (key.includes('name') || key.includes('project') || key.includes('application') || key.includes('repository'))
    return 'primary'
  return 'secondary'
}

function widthValue(value: number | string | undefined, fallback?: number) {
  if (typeof value === 'number')
    return `${value}px`
  return value ?? (fallback === undefined ? undefined : `${fallback}px`)
}

function columnWidthStyle(column: DataListColumn<unknown>): CSSProperties {
  const profile = columnWidthProfiles[inferredColumnWidth(column)]
  const maxWidth = widthValue(column.maxWidth, profile.max)
  const style: CSSProperties = {
    minWidth: widthValue(column.minWidth, profile.min),
  }
  if (maxWidth)
    style.maxWidth = maxWidth
  return style
}

function columnContentClassName(column: DataListColumn<unknown>, surface: 'header' | 'cell') {
  if (inferredColumnWidth(column) === 'actions') {
    return cn(
      'max-w-none overflow-visible',
      surface === 'header' ? 'ml-auto min-w-0 truncate' : 'ml-auto w-max',
    )
  }

  return cn('min-w-0 overflow-hidden', surface === 'header' && 'truncate')
}

function columnCellClassName(column: DataListColumn<unknown>) {
  if (inferredColumnWidth(column) !== 'actions')
    return undefined

  // 操作列由实际按钮内容撑开；公共层覆盖页面遗留固定宽度，避免小屏主信息被挤压。
  return 'w-px min-w-0 px-2 whitespace-nowrap sm:px-4'
}

const mobileActionMediaQuery = '(max-width: 47.999rem)'

function subscribeMobileActionViewport(onStoreChange: () => void) {
  if (typeof window.matchMedia !== 'function')
    return () => undefined

  const mediaQuery = window.matchMedia(mobileActionMediaQuery)
  mediaQuery.addEventListener('change', onStoreChange)
  return () => mediaQuery.removeEventListener('change', onStoreChange)
}

function mobileActionViewportSnapshot() {
  return typeof window.matchMedia === 'function'
    && window.matchMedia(mobileActionMediaQuery).matches
}

function MobileActionMenu({ children, label }: { children: ReactNode, label: string }) {
  const [open, setOpen] = useState(false)
  const closeAfterAction = (event: MouseEvent<HTMLDivElement>) => {
    const target = event.target
    if (!(target instanceof Element))
      return
    const action = target.closest('button:not(:disabled), a[href], [role="menuitem"]:not([aria-disabled="true"])')
    if (action && action.getAttribute('aria-haspopup') !== 'dialog')
      setOpen(false)
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button aria-label={label} size="icon" variant="ghost">
          <MoreHorizontal className="size-4" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-max min-w-44 max-w-[calc(100vw-2rem)] p-1.5">
        <div
          className="flex flex-col items-stretch gap-0.5 [&>div]:flex-col [&>div]:items-stretch [&>div]:gap-0.5 [&_a]:w-full [&_a]:justify-start [&_a]:rounded-md [&_a]:px-3 [&_button]:w-full [&_button]:justify-start [&_button]:rounded-md [&_button]:px-3"
          data-slot="data-list-mobile-actions"
          onClick={closeAfterAction}
        >
          {children}
        </div>
      </PopoverContent>
    </Popover>
  )
}

/**
 * 管理台列表和表格的统一展示组件。
 * 用于资源列表、用户列表、凭据列表等需要列、空状态和分页的场景；布局型页面或少量指标卡片不应套用它。
 * 列宽采用“内容自适应 + 画像上限”策略：浏览器先按每列最宽内容分配宽度，未填满容器时由 min-w-full 均摊剩余空间；
 * 超过容器时按列画像限制最大宽度，让次要列先收缩，主列保留更高的最小宽度；操作列在桌面按内容撑开，移动端统一收进溢出菜单。
 */
export function DataList<T>({
  items,
  columns,
  rowKey,
  title,
  toolbar,
  toolbarActions,
  emptyTitle,
  emptyActions,
  emptyDescription,
  emptyIcon,
  emptyMode = 'actionable',
  error,
  loading = false,
  constrainedHeight = false,
  framed = true,
  viewportOffset = 15,
  search,
  selection,
  pagination,
  onRowClick,
  rowActionLabel,
}: DataListProps<T>) {
  const { t } = useTranslation()
  const rootRef = useRef<HTMLDivElement>(null)
  const collapseMobileActions = useSyncExternalStore(
    subscribeMobileActionViewport,
    mobileActionViewportSnapshot,
    () => false,
  )
  const selectedKeySet = new Set(selection?.selectedKeys ?? [])
  const rowKeys = items.map(rowKey)
  const selectableRowKeys = selection ? items.filter(item => selection.isRowSelectable?.(item) ?? true).map(rowKey) : rowKeys
  const selectable = Boolean(selection)
  const hasToolbarControls = Boolean(toolbar || search || selection?.bulkActions)
  const hasTools = Boolean(title || hasToolbarControls || toolbarActions)
  const hasToolsLead = Boolean(title || (selection && selection.selectedKeys.length > 0))
  const allRowsSelected = selectableRowKeys.length > 0 && selectableRowKeys.every(key => selectedKeySet.has(key))
  const someRowsSelected = selectableRowKeys.some(key => selectedKeySet.has(key))
  useEffect(() => {
    const viewport = rootRef.current?.querySelector<HTMLElement>('[data-slot="scroll-area-viewport"]')
    if (viewport)
      viewport.scrollTop = 0
  }, [pagination?.page])
  const updateRowSelection = (key: string, selected: boolean) => {
    if (!selection)
      return
    const next = new Set(selection.selectedKeys)
    if (selected)
      next.add(key)
    else
      next.delete(key)
    selection.onSelectionChange([...next])
  }
  const updateAllRowsSelection = (selected: boolean) => {
    if (!selection)
      return
    const next = new Set(selection.selectedKeys)
    for (const key of selectableRowKeys) {
      if (selected)
        next.add(key)
      else
        next.delete(key)
    }
    selection.onSelectionChange([...next])
  }
  const activateRow = (item: T, target: EventTarget | null) => {
    if (!onRowClick || !(target instanceof Element) || target.closest('button, a, input, select, textarea, [role="button"], [role="menuitem"]'))
      return
    onRowClick(item)
  }
  const activateRowFromKeyboard = (event: KeyboardEvent<HTMLTableRowElement>, item: T) => {
    if (!onRowClick || event.target !== event.currentTarget || (event.key !== 'Enter' && event.key !== ' '))
      return
    event.preventDefault()
    onRowClick(item)
  }
  const tableFooter = pagination && pagination.total > 0 && !loading && !error
    ? (
        <div className="px-3 py-3 text-sm text-muted-foreground sm:px-4">
          <div className="flex flex-col items-stretch gap-3 @lg/data-list:flex-row @lg/data-list:items-center @lg/data-list:justify-between">
            <span>{pagination.pageInfoLabel}</span>
            <PaginationController
              className="w-full justify-between @lg/data-list:w-auto @lg/data-list:justify-center"
              hideOnSinglePage
              initialPage={pagination.page}
              pageSize={pagination.pageSize}
              defaultPageSize={pagination.defaultPageSize}
              pageSizeOptions={pagination.pageSizeOptions}
              total={pagination.total}
              onPageChange={pagination.onPageChange}
              onPageSizeChange={pagination.onPageSizeChange}
            />
          </div>
        </div>
      )
    : undefined

  const offsetFixedClass = viewportOffsetFixedClass[viewportOffset] ?? viewportOffsetFixedClass[15]
  return (
    <div
      ref={rootRef}
      className={cn(
        // 列表自身是尺寸容器：工具区堆叠/并排与窄屏隐藏列按列表实际宽度（@…/data-list:）响应，在页面、分栏和 Sheet 中一致
        '@container/data-list flex w-full min-w-0 max-w-full flex-col',
        constrainedHeight && offsetFixedClass,
      )}
      data-slot="data-list"
    >
      {hasTools && (
        <div
          className={cn(
            'peer/tools flex shrink-0 flex-col gap-2 pb-3 has-[>[data-slot=data-list-tools-controls]:only-child:empty]:hidden @lg/data-list:flex-row @lg/data-list:flex-wrap @lg/data-list:items-center',
            // 工具区控件统一使用 32px（h-8）紧凑高度，使按钮、输入框与下拉框严格对齐
            '[&_[data-slot=button]]:h-8 [&_[data-slot=button][data-size=icon]]:w-8 [&_[data-slot=input]]:h-8 [&_[data-slot=select-trigger]]:h-8',
            hasToolsLead ? '@lg/data-list:justify-between' : '@lg/data-list:justify-start',
          )}
          data-slot="data-list-tools"
        >
          {hasToolsLead && (
            <div className="min-w-0" data-slot="data-list-tools-lead">
              {title && <h2 className="text-base font-semibold">{title}</h2>}
              {selection && selection.selectedKeys.length > 0 && (
                <p className="mt-1 text-xs text-muted-foreground">{selection.selectedLabel}</p>
              )}
            </div>
          )}
          {hasToolbarControls && (
            <div
              className={cn(
                'flex min-w-0 flex-col gap-2 empty:hidden @lg/data-list:flex @lg/data-list:flex-1 @lg/data-list:flex-row @lg/data-list:flex-wrap @lg/data-list:items-center',
                hasToolsLead && '@lg/data-list:justify-end',
              )}
              data-slot="data-list-tools-controls"
            >
              {search && (
                <Input
                  aria-label={search.placeholder}
                  className="w-full @lg/data-list:w-60"
                  placeholder={search.placeholder}
                  value={search.value}
                  onChange={event => search.onChange(event.target.value)}
                />
              )}
              {selection?.bulkActions}
              {toolbar}
            </div>
          )}
          {toolbarActions && (
            <div className="ml-auto flex shrink-0 flex-wrap items-center justify-end gap-2 empty:hidden" data-slot="data-list-tools-actions">
              {toolbarActions}
            </div>
          )}
        </div>
      )}
      <TableFrame
        className={cn(
          'w-full',
          constrainedHeight && 'min-h-0 flex-1',
          !hasTools ? 'mt-group' : 'peer-has-[>[data-slot=data-list-tools-controls]:only-child:empty]/tools:mt-group',
        )}
        footer={tableFooter}
        framed={framed}
        scrollAreaClassName={constrainedHeight ? 'h-full' : undefined}
        scrollbars={constrainedHeight ? 'both' : 'horizontal'}
        scrollType="auto"
      >
        {loading
          ? <DataListSkeleton columns={Math.max(2, Math.min(columns.length + (selectable ? 1 : 0), 6))} />
          : error
            ? (
                <div className="p-3 sm:p-4" data-slot="data-list-error">
                  <ErrorState description={error.description} retrying={error.retrying} title={error.title} onRetry={error.onRetry} />
                </div>
              )
            : items.length === 0
              ? (
                  <EmptyState
                    actions={emptyActions}
                    description={emptyDescription}
                    icon={emptyIcon}
                    mode={emptyMode}
                    title={emptyTitle}
                    variant="plain"
                  />
                )
              : (
                  <table className="w-max min-w-full table-auto bg-transparent caption-bottom text-sm" data-slot="data-list-table">
                    <thead className="sticky top-0 z-10 [background:var(--data-list-header-surface)]">
                      <tr>
                        {selectable && (
                          <th className="h-10 w-10 border-b border-border px-3 py-2 text-left align-middle text-sm font-medium whitespace-nowrap text-foreground sm:px-4">
                            <Checkbox
                              aria-label={selection?.selectAllLabel}
                              checked={someRowsSelected && !allRowsSelected ? 'indeterminate' : allRowsSelected}
                              disabled={selectableRowKeys.length === 0}
                              onCheckedChange={checked => updateAllRowsSelection(checked === true)}
                            />
                          </th>
                        )}
                        {columns.map(column => (
                          <th
                            key={column.key}
                            className={cn(
                              column.className,
                              'h-10 border-b border-border px-3 py-2 text-left align-middle text-sm font-medium whitespace-nowrap text-foreground sm:px-4',
                              stickyColumnClass(column.sticky, 'header'),
                              column.headerClassName,
                              column.mobile === 'hidden' && 'hidden @xl/data-list:table-cell',
                              columnCellClassName(column as DataListColumn<unknown>),
                            )}
                          >
                            <div className={columnContentClassName(column as DataListColumn<unknown>, 'header')} style={columnWidthStyle(column as DataListColumn<unknown>)}>
                              {column.header}
                            </div>
                          </th>
                        ))}
                      </tr>
                    </thead>
                    <tbody className="bg-card">
                      {items.map((item) => {
                        const itemKey = rowKey(item)
                        const rowSelectable = selection?.isRowSelectable?.(item) ?? true
                        return (
                          <tr
                            key={itemKey}
                            aria-label={rowActionLabel?.(item)}
                            className={cn(
                              'group border-b border-border last:border-b-0 transition-colors hover:[&>td]:[background:var(--data-list-row-hover)] [&>td]:transition-colors',
                              onRowClick && 'cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring',
                            )}
                            tabIndex={onRowClick ? 0 : undefined}
                            onClick={event => activateRow(item, event.target)}
                            onKeyDown={event => activateRowFromKeyboard(event, item)}
                          >
                            {selectable && (
                              <td className="w-10 px-3 py-2.5 align-middle sm:px-4">
                                <Checkbox
                                  aria-label={selection?.selectRowLabel(item)}
                                  checked={selectedKeySet.has(itemKey)}
                                  disabled={!rowSelectable}
                                  onCheckedChange={checked => updateRowSelection(itemKey, checked === true)}
                                />
                              </td>
                            )}
                            {columns.map((column) => {
                              const content = column.render(item)
                              const collapseActions = collapseMobileActions
                                && inferredColumnWidth(column as DataListColumn<unknown>) === 'actions'
                                && column.mobileActions !== 'inline'
                              return (
                                <td
                                  key={column.key}
                                  className={cn(
                                    column.className,
                                    'px-3 py-2.5 align-middle sm:px-4',
                                    stickyColumnClass(column.sticky, 'cell'),
                                    column.cellClassName,
                                    column.mobile === 'hidden' && 'hidden @xl/data-list:table-cell',
                                    columnCellClassName(column as DataListColumn<unknown>),
                                  )}
                                >
                                  <div className={columnContentClassName(column as DataListColumn<unknown>, 'cell')} style={columnWidthStyle(column as DataListColumn<unknown>)}>
                                    {collapseActions
                                      ? <MobileActionMenu label={t('common.actions')}>{content}</MobileActionMenu>
                                      : content}
                                  </div>
                                </td>
                              )
                            })}
                          </tr>
                        )
                      })}
                    </tbody>
                  </table>
                )}
      </TableFrame>
    </div>
  )
}
