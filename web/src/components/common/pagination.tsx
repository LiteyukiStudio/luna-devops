import type { HTMLAttributes, MouseEvent } from 'react'
import type { PaginationSearchParamsConfig, PaginationSearchParamsSync } from '@/lib/use-pagination-search-params'
import { useCallback, useEffect, useId, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useInRouterContext, useLocation, useNavigate } from 'react-router-dom'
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
import { updateLocationSearchParams } from '@/lib/search-params'
import {
  buildPaginationSearchHref,
  normalizePageSizeOptions,
  normalizePaginationSearchParamsConfig,
  parsePageSearchParam,
  parsePageSizeSearchParam,
} from '@/lib/use-pagination-search-params'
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
  syncSearchParams?: PaginationSearchParamsSync
}

/**
 * 列表分页控制器。
 * 用于后端分页列表的页码和 pageSize 控制；无限滚动、少量固定选项或 tab 切换不应复用它。
 * 当 `syncSearchParams` 开启且处于 Router 上下文时，页码链接输出真实查询参数 `href`（支持新标签打开），
 * 未受控场景下也会自动读写 URL 查询参数。
 */
export function PaginationController({
  syncSearchParams = false,
  ...props
}: PaginationControllerProps) {
  const inRouter = useInRouterContext()
  const syncConfig = normalizePaginationSearchParamsConfig(syncSearchParams)
  if (syncConfig && inRouter)
    return <RouterSyncedPaginationController syncConfig={syncConfig} {...props} />
  return <PaginationControllerView {...props} />
}

function RouterSyncedPaginationController({
  defaultPageSize = 10,
  initialPage,
  onPageChange,
  onPageSizeChange,
  pageSize,
  pageSizeOptions = [10, 20, 50, 100],
  syncConfig,
  ...rest
}: Omit<PaginationControllerProps, 'syncSearchParams'> & {
  syncConfig: Required<PaginationSearchParamsConfig>
}) {
  const location = useLocation()
  const navigate = useNavigate()
  const normalizedDefaultPageSize = Math.max(1, Math.floor(defaultPageSize))
  const normalizedOptions = useMemo(
    () => normalizePageSizeOptions(pageSizeOptions, normalizedDefaultPageSize),
    [normalizedDefaultPageSize, pageSizeOptions],
  )
  const searchParams = useMemo(() => new URLSearchParams(location.search), [location.search])
  const urlPage = parsePageSearchParam(searchParams.get(syncConfig.pageParam))
  const urlPageSize = parsePageSizeSearchParam(
    searchParams.get(syncConfig.pageSizeParam),
    normalizedDefaultPageSize,
    normalizedOptions,
  )

  const resolvedPage = initialPage ?? urlPage
  const resolvedPageSize = pageSize ?? urlPageSize

  const handlePageChange = useCallback((nextPage: number) => {
    if (onPageChange) {
      onPageChange(nextPage)
      return
    }
    updateLocationSearchParams(location, navigate, (params) => {
      if (nextPage <= 1)
        params.delete(syncConfig.pageParam)
      else
        params.set(syncConfig.pageParam, String(nextPage))
    })
  }, [location, navigate, onPageChange, syncConfig.pageParam])

  const handlePageSizeChange = useCallback((nextPageSize: number) => {
    if (onPageSizeChange) {
      onPageSizeChange(nextPageSize)
      return
    }
    updateLocationSearchParams(location, navigate, (params) => {
      params.delete(syncConfig.pageParam)
      if (nextPageSize === normalizedDefaultPageSize)
        params.delete(syncConfig.pageSizeParam)
      else
        params.set(syncConfig.pageSizeParam, String(nextPageSize))
    })
  }, [location, navigate, normalizedDefaultPageSize, onPageSizeChange, syncConfig.pageParam, syncConfig.pageSizeParam])

  const buildPageHref = useCallback((targetPage: number) => buildPaginationSearchHref({
    defaultPageSize: normalizedDefaultPageSize,
    hash: location.hash,
    page: targetPage,
    pageParam: syncConfig.pageParam,
    pageSize: resolvedPageSize,
    pageSizeParam: syncConfig.pageSizeParam,
    pathname: location.pathname,
    search: location.search,
  }), [
    location.hash,
    location.pathname,
    location.search,
    normalizedDefaultPageSize,
    resolvedPageSize,
    syncConfig.pageParam,
    syncConfig.pageSizeParam,
  ])

  return (
    <PaginationControllerView
      buildPageHref={buildPageHref}
      defaultPageSize={normalizedDefaultPageSize}
      initialPage={resolvedPage}
      pageSize={resolvedPageSize}
      pageSizeOptions={pageSizeOptions}
      onPageChange={handlePageChange}
      onPageSizeChange={onPageSizeChange || pageSize === undefined ? handlePageSizeChange : undefined}
      {...rest}
    />
  )
}

function PaginationControllerView({
  buildPageHref,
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
}: Omit<PaginationControllerProps, 'syncSearchParams'> & {
  buildPageHref?: (page: number) => string
}) {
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

  const handleLinkClick = useCallback((event: MouseEvent<HTMLAnchorElement>, targetPage: number, linkDisabled = false) => {
    if (linkDisabled || disabled) {
      event.preventDefault()
      return
    }
    if (buildPageHref && isModifiedLinkClick(event))
      return
    event.preventDefault()
    handleSetPage(targetPage)
  }, [buildPageHref, disabled, handleSetPage])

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

  const hidePageNavigation = hideOnSinglePage && totalPages === 1
  const showPageSizeSelect = Boolean(onPageSizeChange) && (!hidePageNavigation || effectivePageSize !== defaultPageSize)
  if (hidePageNavigation && !showPageSizeSelect)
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
        href={!disabled && buildPageHref ? buildPageHref(page) : undefined}
        isActive={page === effectivePage}
        size="sm"
        tabIndex={disabled ? -1 : 0}
        onClick={event => handleLinkClick(event, page)}
      >
        {page}
      </PaginationLink>
    </PaginationItem>
  )

  const previousDisabled = disabled || effectivePage === 1
  const nextDisabled = disabled || effectivePage === totalPages

  return (
    <div className={cn('flex flex-wrap items-center justify-center gap-2.5', className)} {...rest}>
      {showPageSizeSelect && onPageSizeChange && (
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
      {!hidePageNavigation && (
        <Pagination className="mx-0 w-auto">
          <PaginationContent className="select-none gap-1">
            <PaginationItem>
              <PaginationPrevious
                aria-disabled={previousDisabled}
                className={cn('h-8 whitespace-nowrap px-2.5 text-[13px] text-foreground/80 hover:text-foreground', previousDisabled && 'pointer-events-none text-muted-foreground opacity-50')}
                href={!previousDisabled && buildPageHref ? buildPageHref(effectivePage - 1) : undefined}
                size="sm"
                tabIndex={previousDisabled ? -1 : 0}
                onClick={event => handleLinkClick(event, effectivePage - 1, previousDisabled)}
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
                href={!nextDisabled && buildPageHref ? buildPageHref(effectivePage + 1) : undefined}
                size="sm"
                tabIndex={nextDisabled ? -1 : 0}
                onClick={event => handleLinkClick(event, effectivePage + 1, nextDisabled)}
              />
            </PaginationItem>
          </PaginationContent>
        </Pagination>
      )}
    </div>
  )
}

function isModifiedLinkClick(event: MouseEvent<HTMLAnchorElement>) {
  return (
    event.defaultPrevented
    || event.button !== 0
    || event.metaKey
    || event.ctrlKey
    || event.shiftKey
    || event.altKey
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
