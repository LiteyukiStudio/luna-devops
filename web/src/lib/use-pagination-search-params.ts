import { useCallback, useMemo, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { updateLocationSearchParams } from '@/lib/search-params'

export const DEFAULT_PAGINATION_PAGE_SIZE_OPTIONS = [10, 20, 50, 100] as const

export interface PaginationSearchParamsConfig {
  pageParam?: string
  pageSizeParam?: string
}

export type PaginationSearchParamsSync = boolean | PaginationSearchParamsConfig

export interface UsePaginationSearchParamsOptions extends PaginationSearchParamsConfig {
  clearHashOnChange?: boolean
  defaultPageSize?: number
  enabled?: boolean
  pageSizeOptions?: readonly number[]
}

export interface PaginationSearchParamsState {
  defaultPageSize: number
  page: number
  pageSize: number
  pageSizeOptions: number[]
  resetPage: () => void
  setPage: (nextPage: number) => void
  setPageSize: (nextPageSize: number) => void
}

const POSITIVE_INTEGER_PATTERN = /^\d+$/

export function normalizePageSizeOptions(
  pageSizeOptions: readonly number[],
  defaultPageSize: number,
): number[] {
  const normalized = [...new Set([...pageSizeOptions, defaultPageSize])]
    .filter(option => Number.isFinite(option) && option > 0)
    .map(option => Math.floor(option))
    .sort((left, right) => left - right)
  return normalized.length > 0 ? normalized : [Math.max(1, Math.floor(defaultPageSize))]
}

export function parsePageSearchParam(rawValue: string | null | undefined): number {
  const trimmed = rawValue?.trim() ?? ''
  if (!POSITIVE_INTEGER_PATTERN.test(trimmed))
    return 1
  const parsed = Number(trimmed)
  if (!Number.isSafeInteger(parsed) || parsed < 1)
    return 1
  return parsed
}

export function parsePageSizeSearchParam(
  rawValue: string | null | undefined,
  defaultPageSize: number,
  allowedOptions: readonly number[],
): number {
  const trimmed = rawValue?.trim() ?? ''
  if (!POSITIVE_INTEGER_PATTERN.test(trimmed))
    return defaultPageSize
  const parsed = Number(trimmed)
  if (!Number.isSafeInteger(parsed) || !allowedOptions.includes(parsed))
    return defaultPageSize
  return parsed
}

export function normalizePaginationSearchParamsConfig(
  syncSearchParams?: PaginationSearchParamsSync,
): Required<PaginationSearchParamsConfig> | null {
  if (!syncSearchParams)
    return null
  if (syncSearchParams === true)
    return { pageParam: 'page', pageSizeParam: 'pageSize' }
  return {
    pageParam: syncSearchParams.pageParam?.trim() || 'page',
    pageSizeParam: syncSearchParams.pageSizeParam?.trim() || 'pageSize',
  }
}

export function applyPaginationToSearchParams(
  params: URLSearchParams,
  {
    defaultPageSize,
    page,
    pageParam = 'page',
    pageSize,
    pageSizeParam = 'pageSize',
  }: {
    defaultPageSize: number
    page: number
    pageParam?: string
    pageSize?: number
    pageSizeParam?: string
  },
) {
  const normalizedPage = Number.isFinite(page) ? Math.max(1, Math.floor(page)) : 1
  if (normalizedPage <= 1)
    params.delete(pageParam)
  else
    params.set(pageParam, String(normalizedPage))

  if (pageSize !== undefined && Number.isFinite(pageSize) && pageSize > 0) {
    const normalizedPageSize = Math.floor(pageSize)
    if (normalizedPageSize === defaultPageSize)
      params.delete(pageSizeParam)
    else
      params.set(pageSizeParam, String(normalizedPageSize))
  }
}

export function buildPaginationSearchHref({
  defaultPageSize,
  hash = '',
  page,
  pageParam = 'page',
  pageSize,
  pageSizeParam = 'pageSize',
  pathname,
  search,
}: {
  defaultPageSize: number
  hash?: string
  page: number
  pageParam?: string
  pageSize: number
  pageSizeParam?: string
  pathname: string
  search: string
}): string {
  const nextParams = new URLSearchParams(search)
  applyPaginationToSearchParams(nextParams, {
    defaultPageSize,
    page,
    pageParam,
    pageSize,
    pageSizeParam,
  })
  const nextSearch = nextParams.toString()
  return `${pathname || '/'}${nextSearch ? `?${nextSearch}` : ''}${hash}`
}

/**
 * 单列表页面的 URL 分页状态 Hook。
 * - `enabled = true`（默认）时直接从 URL searchParams 派生 `page` 与 `pageSize`，首帧即按目标页发起请求；
 * - 默认值（`page = 1`、`pageSize = defaultPageSize`）不写入 URL，保持地址栏干净并保留其他查询参数；
 * - `enabled = false` 时退回组件内局部 state，避免多列表页、弹窗或抽屉污染页面 URL。
 */
export function usePaginationSearchParams({
  clearHashOnChange = false,
  defaultPageSize = 10,
  enabled = true,
  pageParam = 'page',
  pageSizeOptions = DEFAULT_PAGINATION_PAGE_SIZE_OPTIONS,
  pageSizeParam = 'pageSize',
}: UsePaginationSearchParamsOptions = {}): PaginationSearchParamsState {
  const normalizedDefaultPageSize = Math.max(1, Math.floor(defaultPageSize))
  const normalizedOptions = useMemo(
    () => normalizePageSizeOptions(pageSizeOptions, normalizedDefaultPageSize),
    [normalizedDefaultPageSize, pageSizeOptions],
  )
  const location = useLocation()
  const navigate = useNavigate()
  const [localPage, setLocalPage] = useState(1)
  const [localPageSize, setLocalPageSize] = useState(normalizedDefaultPageSize)

  const searchParams = useMemo(
    () => (enabled ? new URLSearchParams(location.search) : null),
    [enabled, location.search],
  )
  const urlPage = searchParams ? parsePageSearchParam(searchParams.get(pageParam)) : 1
  const urlPageSize = searchParams
    ? parsePageSizeSearchParam(searchParams.get(pageSizeParam), normalizedDefaultPageSize, normalizedOptions)
    : normalizedDefaultPageSize

  const setPage = useCallback((nextPage: number) => {
    const normalizedPage = Number.isFinite(nextPage) ? Math.max(1, Math.floor(nextPage)) : 1
    if (!enabled) {
      setLocalPage(normalizedPage)
      return
    }
    updateLocationSearchParams(location, navigate, (params) => {
      if (normalizedPage <= 1)
        params.delete(pageParam)
      else
        params.set(pageParam, String(normalizedPage))
    }, { clearHash: clearHashOnChange, replace: true })
  }, [clearHashOnChange, enabled, location, navigate, pageParam])

  const setPageSize = useCallback((nextPageSize: number) => {
    const validPageSize = Number.isFinite(nextPageSize) && normalizedOptions.includes(Math.floor(nextPageSize))
      ? Math.floor(nextPageSize)
      : normalizedDefaultPageSize
    if (!enabled) {
      setLocalPageSize(validPageSize)
      setLocalPage(1)
      return
    }
    updateLocationSearchParams(location, navigate, (params) => {
      params.delete(pageParam)
      if (validPageSize === normalizedDefaultPageSize)
        params.delete(pageSizeParam)
      else
        params.set(pageSizeParam, String(validPageSize))
    }, { clearHash: clearHashOnChange, replace: true })
  }, [clearHashOnChange, enabled, location, navigate, normalizedDefaultPageSize, normalizedOptions, pageParam, pageSizeParam])

  const resetPage = useCallback(() => {
    setPage(1)
  }, [setPage])

  return {
    defaultPageSize: normalizedDefaultPageSize,
    page: enabled ? urlPage : localPage,
    pageSize: enabled ? urlPageSize : localPageSize,
    pageSizeOptions: normalizedOptions,
    resetPage,
    setPage,
    setPageSize,
  }
}
