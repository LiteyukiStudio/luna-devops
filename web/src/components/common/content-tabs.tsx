import type { ReactNode } from 'react'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PageChromeTabs, PageChromeTools } from '@/components/common/page-chrome'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { cn } from '@/lib/utils'

interface ContentTabItem {
  hash?: string
  label: ReactNode
  value: string
}

interface ContentTabsProps {
  children: ReactNode
  hashKey?: string
  hashRouting?: boolean
  headerClassName?: string
  tabs: ContentTabItem[]
  tools?: ReactNode
  value: string
  variant?: 'segmented' | 'underline'
  onValueChange: (value: string) => void
}

/**
 * 页面正文区域的二级内容切换容器。
 * 用于项目详情、设置页等同一页面内的 tab 分区。
 * 组件只负责 tab 导航和内容切换。当前 tab 的新增、刷新、导出等页面级操作通过 tools
 * 提升到桌面端 Topbar 的导航操作行；保存入口由业务页面按其交互规范决定。
 */
export function ContentTabs({
  children,
  hashKey = 'tab',
  hashRouting = true,
  headerClassName,
  tabs,
  tools,
  value,
  variant = 'segmented',
  onValueChange,
}: ContentTabsProps) {
  const { routeToValue, valueToRoute } = useMemo(() => {
    const routeToValue = new Map<string, string>()
    const valueToRoute = new Map<string, string>()

    for (const tab of tabs) {
      const route = tab.hash ?? tab.value
      routeToValue.set(route, tab.value)
      valueToRoute.set(tab.value, route)
    }

    return { routeToValue, valueToRoute }
  }, [tabs])

  const readHashRoute = useCallback(() => {
    if (!hashRouting)
      return null

    const hash = window.location.hash.replace(/^#/, '')
    if (!hash)
      return null

    const params = new URLSearchParams(hash)
    return params.get(hashKey)
  }, [hashKey, hashRouting])

  const writeHashRoute = useCallback((route: string) => {
    if (!hashRouting)
      return

    const hash = window.location.hash.replace(/^#/, '')
    const params = new URLSearchParams(hash)
    params.set(hashKey, route)

    const nextHash = params.toString()
    const nextUrl = `${window.location.pathname}${window.location.search}#${nextHash}`
    window.history.replaceState(null, '', nextUrl)
  }, [hashKey, hashRouting])

  useEffect(() => {
    if (!hashRouting)
      return

    const syncFromHash = () => {
      const route = readHashRoute()
      if (!route)
        return

      const nextValue = routeToValue.get(route)
      if (nextValue && nextValue !== value)
        onValueChange(nextValue)
    }

    syncFromHash()
    window.addEventListener('hashchange', syncFromHash)
    return () => window.removeEventListener('hashchange', syncFromHash)
  }, [hashRouting, onValueChange, readHashRoute, routeToValue, value])

  const handleValueChange = useCallback((nextValue: string) => {
    const route = valueToRoute.get(nextValue)
    if (route)
      writeHashRoute(route)
    onValueChange(nextValue)
  }, [onValueChange, valueToRoute, writeHashRoute])

  const { t } = useTranslation()
  const [scrollEl, setScrollEl] = useState<HTMLDivElement | null>(null)
  const [scrollState, setScrollState] = useState({ canLeft: false, canRight: false })

  const updateScrollState = useCallback(() => {
    if (!scrollEl)
      return

    const canLeft = scrollEl.scrollLeft > 1
    const canRight = scrollEl.scrollLeft + scrollEl.clientWidth < scrollEl.scrollWidth - 1
    setScrollState(prev => (prev.canLeft === canLeft && prev.canRight === canRight ? prev : { canLeft, canRight }))
  }, [scrollEl])

  useEffect(() => {
    if (!scrollEl)
      return

    const frameId = requestAnimationFrame(updateScrollState)
    scrollEl.addEventListener('scroll', updateScrollState, { passive: true })

    let resizeObserver: ResizeObserver | undefined
    if (typeof ResizeObserver !== 'undefined') {
      resizeObserver = new ResizeObserver(updateScrollState)
      resizeObserver.observe(scrollEl)
      if (scrollEl.firstElementChild)
        resizeObserver.observe(scrollEl.firstElementChild)
    }

    return () => {
      cancelAnimationFrame(frameId)
      scrollEl.removeEventListener('scroll', updateScrollState)
      resizeObserver?.disconnect()
    }
  }, [scrollEl, updateScrollState])

  const scrollByDelta = useCallback((delta: number) => {
    if (!scrollEl)
      return

    const behavior: ScrollBehavior = typeof window !== 'undefined'
      && typeof window.matchMedia === 'function'
      && window.matchMedia('(prefers-reduced-motion: reduce)').matches
      ? 'auto'
      : 'smooth'

    if (typeof scrollEl.scrollBy === 'function')
      scrollEl.scrollBy({ behavior, left: delta })
    else
      scrollEl.scrollLeft += delta
  }, [scrollEl])

  const effectiveValue = valueToRoute.has(value) ? value : tabs[0]?.value ?? value
  const isSegmented = variant === 'segmented'
  const tabNavigation = (
    <div
      className={cn(
        'relative inline-flex max-w-full min-w-0 items-center',
        isSegmented && 'rounded-control bg-surface-inset',
      )}
    >
      <div
        ref={setScrollEl}
        className="min-w-0 flex-1 overflow-x-auto scroll-px-8 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
      >
        <TabsList
          className={cn(
            'w-max max-w-none flex-nowrap',
            isSegmented ? 'bg-transparent' : 'border-0',
          )}
          variant={variant}
        >
          {tabs.map(tab => (
            <TabsTrigger key={tab.value} className="shrink-0" value={tab.value}>
              <span>{tab.label}</span>
            </TabsTrigger>
          ))}
        </TabsList>
      </div>
      {scrollState.canLeft && (
        <div
          className={cn(
            'pointer-events-none absolute inset-y-0 left-0 z-10 flex items-center pl-0.5 pr-4',
            isSegmented
              ? 'rounded-l-control bg-gradient-to-r from-surface-inset via-surface-inset/90 to-transparent'
              : 'bg-gradient-to-r from-(--workspace-background) via-(--workspace-background)/90 to-transparent',
          )}
        >
          <button
            aria-label={t('common.scrollLeft')}
            className="pointer-events-auto inline-flex size-6 items-center justify-center rounded-sm text-muted-foreground transition-colors hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            type="button"
            onClick={() => scrollByDelta(-160)}
          >
            <ChevronLeft aria-hidden="true" className="size-3.5" />
          </button>
        </div>
      )}
      {scrollState.canRight && (
        <div
          className={cn(
            'pointer-events-none absolute inset-y-0 right-0 z-10 flex items-center pr-0.5 pl-4',
            isSegmented
              ? 'rounded-r-control bg-gradient-to-l from-surface-inset via-surface-inset/90 to-transparent'
              : 'bg-gradient-to-l from-(--workspace-background) via-(--workspace-background)/90 to-transparent',
          )}
        >
          <button
            aria-label={t('common.scrollRight')}
            className="pointer-events-auto inline-flex size-6 items-center justify-center rounded-sm text-muted-foreground transition-colors hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            type="button"
            onClick={() => scrollByDelta(160)}
          >
            <ChevronRight aria-hidden="true" className="size-3.5" />
          </button>
        </div>
      )}
    </div>
  )

  return (
    <Tabs value={effectiveValue} onValueChange={handleValueChange}>
      <PageChromeTabs className={headerClassName}>
        {tabNavigation}
      </PageChromeTabs>
      <PageChromeTools>{tools}</PageChromeTools>
      {children}
    </Tabs>
  )
}
