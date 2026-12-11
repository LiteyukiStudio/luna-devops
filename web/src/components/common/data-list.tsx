import type { CSSProperties, KeyboardEvent, MouseEvent, ReactNode } from 'react'
import type { PaginationSearchParamsSync } from '@/lib/use-pagination-search-params'
import { MoreHorizontal } from 'lucide-react'
import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import {
  Table,
  TableBody,
  TableCell,
  TableCheckCell,
  TableCheckHead,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { TableFrame } from '@/components/ui/table-frame'
import { findTableVerticalScrollParent } from '@/components/ui/table-scroll'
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
  /** 默认纯底色 + 细分割线；仅在超宽单行数字/对账表需要时显式开启极淡斑马纹。 */
  striped?: boolean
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
    syncSearchParams?: PaginationSearchParamsSync
  }
  isRowClickable?: (item: T) => boolean
  onRowClick?: (item: T) => void
  rowActionLabel?: (item: T) => string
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
    if (!(target instanceof Element) || !event.currentTarget.contains(target))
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
 * 管理台列表和表格的统一展示组件（基于 Kumo UI Table 规范）。
 * 纵向按每页条数自然展开并由外层页面/抽屉统一滚动，滚动经过表格顶部时表头自动吸顶；
 * 横向支持平滑滚动与左右固定列渐变羽化。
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
  framed = true,
  striped = false,
  search,
  selection,
  pagination,
  isRowClickable,
  onRowClick,
  rowActionLabel,
}: DataListProps<T>) {
  const { t } = useTranslation()
  const rootRef = useRef<HTMLDivElement>(null)
  const previousPageRef = useRef<number | undefined>(pagination?.page)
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
    const currentPage = pagination?.page
    const previousPage = previousPageRef.current
    previousPageRef.current = currentPage
    if (currentPage === undefined || previousPage === undefined || currentPage === previousPage)
      return

    const rootEl = rootRef.current
    if (!rootEl)
      return
    const scrollParent = findTableVerticalScrollParent(rootEl)
    if (scrollParent !== window) {
      const scrollEl = scrollParent as HTMLElement
      const rootRect = rootEl.getBoundingClientRect()
      const parentRect = scrollEl.getBoundingClientRect()
      if (rootRect.top < parentRect.top)
        scrollEl.scrollTop = Math.max(0, scrollEl.scrollTop + rootRect.top - parentRect.top - 12)
    }
    else if (rootEl.getBoundingClientRect().top < 0) {
      window.scrollTo({ top: Math.max(0, window.scrollY + rootEl.getBoundingClientRect().top - 12) })
    }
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
  const rowCanActivate = (item: T) => Boolean(onRowClick) && (isRowClickable ? isRowClickable(item) : true)
  const activateRow = (item: T, currentTarget: HTMLTableRowElement, target: EventTarget | null) => {
    if (!rowCanActivate(item) || !(target instanceof Element) || !currentTarget.contains(target) || target.closest('button, a, input, select, textarea, [role="button"], [role="menuitem"], [role="checkbox"], [data-column-kind="actions"]'))
      return
    onRowClick?.(item)
  }
  const activateRowFromKeyboard = (event: KeyboardEvent<HTMLTableRowElement>, item: T) => {
    if (!rowCanActivate(item) || event.target !== event.currentTarget || (event.key !== 'Enter' && event.key !== ' '))
      return
    event.preventDefault()
    onRowClick?.(item)
  }
  const tableFooter = pagination && pagination.total > 0 && !loading && !error
    ? (
        <div className="px-3 py-2.5 text-[13px] text-muted-foreground sm:px-4">
          <div className="flex flex-col items-stretch gap-3 @lg/data-list:flex-row @lg/data-list:items-center @lg/data-list:justify-between">
            <span className="tabular-nums">{pagination.pageInfoLabel}</span>
            <PaginationController
              className="w-full justify-between @lg/data-list:w-auto @lg/data-list:justify-center"
              defaultPageSize={pagination.defaultPageSize}
              hideOnSinglePage
              initialPage={pagination.page}
              pageSize={pagination.pageSize}
              pageSizeOptions={pagination.pageSizeOptions}
              syncSearchParams={pagination.syncSearchParams}
              total={pagination.total}
              onPageChange={pagination.onPageChange}
              onPageSizeChange={pagination.onPageSizeChange}
            />
          </div>
        </div>
      )
    : undefined

  return (
    <div
      ref={rootRef}
      className="@container/data-list flex w-full min-w-0 max-w-full flex-col"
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
                <p className="mt-1 text-xs text-muted-foreground tabular-nums">{selection.selectedLabel}</p>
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
          !hasTools ? 'mt-group' : 'peer-has-[>[data-slot=data-list-tools-controls]:only-child:empty]/tools:mt-group',
        )}
        footer={tableFooter}
        framed={framed}
        scrollbars="horizontal"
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
                  <Table data-slot="data-list-table" striped={striped}>
                    <TableHeader sticky variant="compact">
                      <tr>
                        {selectable && (
                          <TableCheckHead
                            checked={allRowsSelected}
                            disabled={selectableRowKeys.length === 0}
                            indeterminate={someRowsSelected && !allRowsSelected}
                            label={selection?.selectAllLabel}
                            onCheckedChange={updateAllRowsSelection}
                          />
                        )}
                        {columns.map(column => (
                          <TableHead
                            key={column.key}
                            className={cn(
                              column.className,
                              column.headerClassName,
                              column.mobile === 'hidden' && 'hidden @xl/data-list:table-cell',
                              columnCellClassName(column as DataListColumn<unknown>),
                            )}
                            sticky={column.sticky}
                          >
                            <div className={columnContentClassName(column as DataListColumn<unknown>, 'header')} style={columnWidthStyle(column as DataListColumn<unknown>)}>
                              {column.header}
                            </div>
                          </TableHead>
                        ))}
                      </tr>
                    </TableHeader>
                    <TableBody>
                      {items.map((item) => {
                        const itemKey = rowKey(item)
                        const rowSelectable = selection?.isRowSelectable?.(item) ?? true
                        const isSelected = selectedKeySet.has(itemKey)
                        const rowClickable = rowCanActivate(item)
                        return (
                          <TableRow
                            key={itemKey}
                            aria-label={rowClickable ? rowActionLabel?.(item) : undefined}
                            className={cn(
                              rowClickable && 'cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring',
                            )}
                            tabIndex={rowClickable ? 0 : undefined}
                            variant={isSelected ? 'selected' : 'default'}
                            onClick={rowClickable ? event => activateRow(item, event.currentTarget, event.target) : undefined}
                            onKeyDown={rowClickable ? event => activateRowFromKeyboard(event, item) : undefined}
                          >
                            {selectable && (
                              <TableCheckCell
                                checked={isSelected}
                                disabled={!rowSelectable}
                                label={selection?.selectRowLabel(item)}
                                onCheckedChange={checked => updateRowSelection(itemKey, checked)}
                              />
                            )}
                            {columns.map((column) => {
                              const content = column.render(item)
                              const isActionsColumn = inferredColumnWidth(column as DataListColumn<unknown>) === 'actions'
                              const collapseActions = collapseMobileActions
                                && isActionsColumn
                                && column.mobileActions !== 'inline'
                                && content != null
                                && content !== false
                              return (
                                <TableCell
                                  key={column.key}
                                  className={cn(
                                    column.className,
                                    column.cellClassName,
                                    column.mobile === 'hidden' && 'hidden @xl/data-list:table-cell',
                                    columnCellClassName(column as DataListColumn<unknown>),
                                  )}
                                  data-column-kind={isActionsColumn ? 'actions' : undefined}
                                  sticky={column.sticky}
                                >
                                  <div className={columnContentClassName(column as DataListColumn<unknown>, 'cell')} style={columnWidthStyle(column as DataListColumn<unknown>)}>
                                    {collapseActions
                                      ? <MobileActionMenu label={t('common.actions')}>{content}</MobileActionMenu>
                                      : content}
                                  </div>
                                </TableCell>
                              )
                            })}
                          </TableRow>
                        )
                      })}
                    </TableBody>
                  </Table>
                )}
      </TableFrame>
    </div>
  )
}
