import type { HTMLAttributes } from 'react'
import { useCallback, useEffect, useId, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  Pagination,
  PaginationContent,
  PaginationEllipsis,
  PaginationItem,
  PaginationLink,
  PaginationNext,
  PaginationPrevious,
} from '@/components/ui/pagination'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { cn } from '@/lib/utils'

interface PaginationControllerProps extends HTMLAttributes<HTMLDivElement> {
  total: number
  pageSize?: number
  defaultPageSize?: number
  pageSizeOptions?: number[]
  initialPage?: number
  maxButtons?: number
  onPageChange?: (page: number) => void
  onPageSizeChange?: (pageSize: number) => void
  disabled?: boolean
  hideOnSinglePage?: boolean
  reportAutoAdjust?: boolean
}

/**
 * 列表分页控制器。
 * 用于后端分页列表的页码和 pageSize 控制；无限滚动、少量固定选项或 tab 切换不应复用它。
 */
export function PaginationController({
  total,
  pageSize,
  defaultPageSize = 10,
  pageSizeOptions = [10, 20, 50, 100],
  initialPage = 1,
  maxButtons = 7,
  onPageChange,
  onPageSizeChange,
  disabled = false,
  hideOnSinglePage = false,
  reportAutoAdjust = true,
  className,
  ...rest
}: PaginationControllerProps) {
  const { t } = useTranslation()
  const pageSizeSelectId = useId()
  const effectivePageSize = pageSize ?? defaultPageSize
  const maxBtns = useMemo(() => {
    const normalized = Math.max(5, maxButtons || 7)
    return normalized % 2 === 0 ? normalized + 1 : normalized
  }, [maxButtons])
  const totalPages = useMemo(
    () => Math.max(0, Math.ceil(Math.max(0, total) / Math.max(1, effectivePageSize))),
    [effectivePageSize, total],
  )
  const [uncontrolledPage, setUncontrolledPage] = useState(() => clampPage(initialPage, totalPages))
  const currentPage = onPageChange ? initialPage : uncontrolledPage
  const effectivePage = clampPage(currentPage, totalPages)
  const normalizedPageSizeOptions = useMemo(() => {
    const options = [...new Set([...pageSizeOptions, effectivePageSize])]
      .filter(option => Number.isFinite(option) && option > 0)
      .sort((left, right) => left - right)
    return options.length > 0 ? options : [effectivePageSize]
  }, [effectivePageSize, pageSizeOptions])

  useEffect(() => {
    if (!onPageChange || !reportAutoAdjust || currentPage === effectivePage)
      return
    onPageChange(effectivePage)
  }, [currentPage, effectivePage, onPageChange, reportAutoAdjust])

  const handleSetPage = useCallback((page: number) => {
    if (disabled)
      return
    const nextPage = clampPage(page, totalPages)
    if (onPageChange) {
      onPageChange(nextPage)
      return
    }
    setUncontrolledPage(nextPage)
  }, [disabled, onPageChange, totalPages])

  const pages = useMemo(() => {
    if (totalPages <= maxBtns)
      return { list: range(1, totalPages), type: 'all' as const }

    const windowSize = maxBtns - 4
    let start = effectivePage - Math.floor(windowSize / 2)
    let end = start + windowSize - 1
    if (start < 3) {
      start = 3
      end = start + windowSize - 1
    }
    if (end > totalPages - 2) {
      end = totalPages - 2
      start = end - windowSize + 1
    }
    return { end, list: range(start, end), start, type: 'window' as const }
  }, [effectivePage, maxBtns, totalPages])

  if (total <= 0 || totalPages === 0)
    return null

  if (hideOnSinglePage && totalPages === 1)
    return null

  const renderPage = (page: number) => (
    <PaginationItem key={page}>
      <PaginationLink
        aria-current={page === effectivePage ? 'page' : undefined}
        aria-label={t('pagination.goToPage', { page })}
        className={cn(
          'h-8 min-w-8 rounded-control px-2.5 text-[13px] tabular-nums',
          page === effectivePage && 'border-primary-border bg-primary-subtle/80 text-primary-text shadow-none hover:bg-primary-subtle hover:text-primary-text',
        )}
        isActive={page === effectivePage}
        size="sm"
        tabIndex={disabled ? -1 : 0}
        onClick={(event) => {
          event.preventDefault()
          handleSetPage(page)
        }}
      >
        {page}
      </PaginationLink>
    </PaginationItem>
  )

  const previousDisabled = disabled || effectivePage === 1
  const nextDisabled = disabled || effectivePage === totalPages

  return (
    <div className={cn('flex flex-wrap items-center justify-center gap-2.5', className)} {...rest}>
      {onPageSizeChange && (
        <div className="flex shrink-0 items-center gap-2 text-[13px] text-muted-foreground">
          <label className="whitespace-nowrap" htmlFor={pageSizeSelectId}>{t('pagination.pageSize')}</label>
          <Select
            disabled={disabled}
            value={String(effectivePageSize)}
            onValueChange={(nextValue) => {
              const nextPageSize = Number(nextValue)
              if (Number.isNaN(nextPageSize))
                return
              onPageSizeChange(nextPageSize)
            }}
          >
            <SelectTrigger
              id={pageSizeSelectId}
              aria-label={t('pagination.pageSizeAria')}
              className="h-8 w-22 bg-surface px-2.5 text-[13px] tabular-nums"
              size="sm"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {normalizedPageSizeOptions.map(option => (
                <SelectItem key={option} className="tabular-nums" value={String(option)}>
                  {option}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      )}
      <Pagination className="mx-0 w-auto">
        <PaginationContent className="select-none gap-1">
          <PaginationItem>
            <PaginationPrevious
              aria-disabled={previousDisabled}
              className={cn('h-8 whitespace-nowrap px-2.5 text-[13px] text-foreground/80 hover:text-foreground', previousDisabled && 'pointer-events-none text-muted-foreground opacity-50')}
              size="sm"
              tabIndex={previousDisabled ? -1 : 0}
              onClick={(event) => {
                event.preventDefault()
                if (previousDisabled)
                  return
                handleSetPage(effectivePage - 1)
              }}
            />
          </PaginationItem>

          {pages.type === 'all' && pages.list.map(renderPage)}

          {pages.type === 'window' && (
            <>
              {renderPage(1)}
              {pages.start > 3
                ? (
                    <PaginationItem>
                      <PaginationEllipsis className="size-8" />
                    </PaginationItem>
                  )
                : renderPage(2)}

              {pages.list.map(renderPage)}

              {pages.end < totalPages - 2
                ? (
                    <PaginationItem>
                      <PaginationEllipsis className="size-8" />
                    </PaginationItem>
                  )
                : renderPage(totalPages - 1)}
              {renderPage(totalPages)}
            </>
          )}

          <PaginationItem>
            <PaginationNext
              aria-disabled={nextDisabled}
              className={cn('h-8 whitespace-nowrap px-2.5 text-[13px] text-foreground/80 hover:text-foreground', nextDisabled && 'pointer-events-none text-muted-foreground opacity-50')}
              size="sm"
              tabIndex={nextDisabled ? -1 : 0}
              onClick={(event) => {
                event.preventDefault()
                if (nextDisabled)
                  return
                handleSetPage(effectivePage + 1)
              }}
            />
          </PaginationItem>
        </PaginationContent>
      </Pagination>
    </div>
  )
}

function clampPage(page: number, totalPages: number) {
  if (Number.isNaN(page))
    return 1
  return Math.min(Math.max(1, Math.floor(page)), Math.max(1, totalPages))
}

function range(start: number, end: number) {
  const output: number[] = []
  for (let index = start; index <= end; index += 1)
    output.push(index)
  return output
}
