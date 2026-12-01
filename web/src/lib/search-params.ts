import type { Location, NavigateFunction, NavigateOptions } from 'react-router-dom'

const pendingSearchByLocation = new WeakMap<Location, URLSearchParams>()

export function readLocationSearchParams(location: Location): URLSearchParams {
  const pending = pendingSearchByLocation.get(location)
  return new URLSearchParams(pending ?? location.search)
}

/**
 * 在同一轮交互事件中按当前 Location 合并多次查询参数写入，避免 React Router
 * `useSearchParams` 基于渲染闭包覆盖前一次同步更新，同时保留当前 hash 且跳过无变化的替换。
 */
export function updateLocationSearchParams(
  location: Location,
  navigate: NavigateFunction,
  updater: (current: URLSearchParams) => URLSearchParams | void,
  options: NavigateOptions & { clearHash?: boolean } = { replace: true },
) {
  const { clearHash = false, ...navigateOptions } = options
  const nextHash = clearHash ? '' : location.hash
  const currentParams = readLocationSearchParams(location)
  const nextDraft = new URLSearchParams(currentParams)
  const returned = updater(nextDraft)
  const nextParams = returned instanceof URLSearchParams ? returned : nextDraft
  const currentSearch = currentParams.toString()
  const nextSearch = nextParams.toString()
  if (nextSearch === currentSearch && nextHash === location.hash)
    return

  pendingSearchByLocation.set(location, new URLSearchParams(nextParams))
  navigate(
    {
      hash: nextHash,
      pathname: location.pathname,
      search: nextSearch ? `?${nextSearch}` : '',
    },
    { replace: true, ...navigateOptions },
  )
}
