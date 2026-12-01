import type { ReactNode } from 'react'
import { Fragment, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { cn } from '@/lib/utils'

const VIRTUAL_ROW_HEIGHT = 28
const VIRTUAL_MAX_HEIGHT = 280
const VIRTUAL_VERTICAL_PADDING = 16
const VIRTUAL_CONTENT_MAX_HEIGHT = VIRTUAL_MAX_HEIGHT - VIRTUAL_VERTICAL_PADDING
const VIRTUAL_OVERSCAN = 4

export interface OverflowListProps<T> {
  items: readonly T[]
  getKey: (item: T, index: number) => string
  renderItem: (item: T, index: number) => ReactNode
  /** 溢出浮层内条目的渲染方式；未提供时复用 renderItem。 */
  renderOverflowItem?: (item: T, index: number) => ReactNode
  /** 单元格内最多直接展示的条目数，默认 3。 */
  maxVisible?: number
  /** 已处于父级 flex-wrap 容器内且有相邻标签时开启，避免嵌套 flex 整块换行。 */
  inline?: boolean
  className?: string
  popoverClassName?: string
}

interface OverflowVirtualListProps<T> {
  getKey: (item: T, index: number) => string
  items: readonly T[]
  renderItem: (item: T, index: number) => ReactNode
  startOffset: number
}

function OverflowVirtualList<T>({
  getKey,
  items,
  renderItem,
  startOffset,
}: OverflowVirtualListProps<T>) {
  const { t } = useTranslation()
  const [scrollTop, setScrollTop] = useState(0)

  const totalHeight = items.length * VIRTUAL_ROW_HEIGHT
  const isScrollable = totalHeight > VIRTUAL_CONTENT_MAX_HEIGHT
  const viewportHeight = Math.min(totalHeight, VIRTUAL_CONTENT_MAX_HEIGHT)
  const clampedScrollTop = Math.min(Math.max(0, scrollTop), Math.max(0, totalHeight - viewportHeight))
  const startIndex = Math.max(0, Math.floor(clampedScrollTop / VIRTUAL_ROW_HEIGHT) - VIRTUAL_OVERSCAN)
  const endIndex = Math.min(items.length, Math.ceil((clampedScrollTop + viewportHeight) / VIRTUAL_ROW_HEIGHT) + VIRTUAL_OVERSCAN)
  const visibleSlice = items.slice(startIndex, endIndex)
  const topSpacer = startIndex * VIRTUAL_ROW_HEIGHT
  const bottomSpacer = Math.max(0, (items.length - endIndex) * VIRTUAL_ROW_HEIGHT)

  return (
    <>
      <div
        className="overflow-x-hidden overflow-y-auto px-3 py-2 outline-none focus-visible:ring-2 focus-visible:ring-ring/40 focus-visible:ring-inset"
        data-slot="overflow-list-viewport"
        style={{ maxHeight: VIRTUAL_MAX_HEIGHT }}
        tabIndex={isScrollable ? 0 : undefined}
        onScroll={event => setScrollTop(event.currentTarget.scrollTop)}
      >
        <ul
          className="m-0 list-none p-0"
          style={{ paddingBottom: bottomSpacer, paddingTop: topSpacer }}
        >
          {visibleSlice.map((item, sliceIndex) => {
            const hiddenIndex = startIndex + sliceIndex
            const originalIndex = startOffset + hiddenIndex
            return (
              <li
                key={getKey(item, originalIndex)}
                className="flex min-w-0 items-center"
                style={{ height: VIRTUAL_ROW_HEIGHT }}
              >
                {renderItem(item, originalIndex)}
              </li>
            )
          })}
        </ul>
      </div>
      {isScrollable && (
        <div className="border-t border-(--kumo-table-hairline) px-3 py-1.5 text-[11px] tabular-nums text-muted-foreground">
          {t('common.moreItems', { count: items.length })}
        </div>
      )}
    </>
  )
}

/**
 * 表格单元格多元素溢出折叠组件。
 * 单元格内紧凑展示前 `maxVisible` 项，超出部分收拢为 `+N` 胶囊；
 * 点击 `+N` 展开可滚动的虚拟列表 Popover，即使存在数百项也可流畅浏览全部条目且不撑高表格行。
 */
export function OverflowList<T>({
  className,
  getKey,
  inline = false,
  items,
  maxVisible = 3,
  popoverClassName,
  renderItem,
  renderOverflowItem,
}: OverflowListProps<T>) {
  const { t } = useTranslation()

  if (items.length === 0)
    return null

  const normalizedMaxVisible = Number.isFinite(maxVisible) ? Math.max(1, Math.floor(maxVisible)) : 3
  const visibleItems = items.slice(0, normalizedMaxVisible)
  const hiddenItems = items.slice(normalizedMaxVisible)
  const isOverflowScrollable = hiddenItems.length * VIRTUAL_ROW_HEIGHT > VIRTUAL_CONTENT_MAX_HEIGHT
  const renderHidden = renderOverflowItem ?? renderItem

  const content = (
    <>
      {visibleItems.map((item, index) => (
        <Fragment key={getKey(item, index)}>
          {renderItem(item, index)}
        </Fragment>
      ))}
      {hiddenItems.length > 0 && (
        <Popover modal>
          <PopoverTrigger asChild>
            <button
              aria-label={t('common.moreItems', { count: hiddenItems.length })}
              className="inline-flex h-5 shrink-0 cursor-pointer items-center rounded-full border border-(--kumo-button-line) bg-muted/80 px-2 text-[11.5px] leading-4 font-medium tabular-nums text-muted-foreground transition-colors duration-fast hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring data-[state=open]:bg-muted data-[state=open]:text-foreground"
              data-slot="overflow-list-trigger"
              type="button"
              onClick={event => event.stopPropagation()}
            >
              {`+${hiddenItems.length}`}
            </button>
          </PopoverTrigger>
          <PopoverContent
            align="start"
            aria-label={t('common.moreItems', { count: hiddenItems.length })}
            className={cn(
              'overflow-hidden p-0 text-left text-xs',
              isOverflowScrollable ? 'w-72' : 'w-fit min-w-44 max-w-xs',
              popoverClassName,
            )}
            data-slot="overflow-list-popover"
            sideOffset={6}
            onClick={event => event.stopPropagation()}
          >
            <OverflowVirtualList
              getKey={getKey}
              items={hiddenItems}
              renderItem={renderHidden}
              startOffset={normalizedMaxVisible}
            />
          </PopoverContent>
        </Popover>
      )}
    </>
  )

  if (inline)
    return content

  return (
    <div className={cn('flex min-w-0 flex-wrap items-center gap-1.5', className)} data-slot="overflow-list">
      {content}
    </div>
  )
}
