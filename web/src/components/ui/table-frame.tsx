import type { ComponentProps, ReactNode } from 'react'
import { useEffect, useRef } from 'react'

import { cn } from '@/lib/utils'

type TableFrameScrollbars = 'both' | 'horizontal' | 'vertical'
type TableFrameScrollType = 'always' | 'auto' | 'hover' | 'scroll'

type TableFrameProps = ComponentProps<'div'> & {
  children: ReactNode
  footer?: ReactNode
  footerClassName?: string
  framed?: boolean
  scrollAreaClassName?: string
  scrollbars?: TableFrameScrollbars
  scrollType?: TableFrameScrollType
}

/**
 * Kumo LayerCard 风格的表格边界与横向平移容器。
 *
 * 关键设计：外层仅使用 `overflow-x: clip` 而非 `overflow: hidden / auto`，
 * 不创建纵向滚动容器，使内部 `<th>` 的原生 CSS `position: sticky; top: 0`
 * 直接挂载到页面 `<main>` 或抽屉纵向滚动层，由浏览器合成器线程零抖动锁死表头。
 */
function TableFrame({
  children,
  className,
  footer,
  footerClassName,
  framed = true,
  scrollAreaClassName,
  scrollbars = 'horizontal',
  scrollType: _scrollType = 'auto',
  ...props
}: TableFrameProps) {
  const frameRef = useRef<HTMLDivElement>(null)
  const viewportRef = useRef<HTMLDivElement>(null)
  const scrollbarRef = useRef<HTMLDivElement>(null)
  const scrollbarSpacerRef = useRef<HTMLDivElement>(null)
  const panRef = useRef(0)
  const maxPanRef = useRef(0)
  const syncingFromScrollbarRef = useRef(false)

  const allowHorizontal = scrollbars === 'horizontal' || scrollbars === 'both'

  useEffect(() => {
    const frameEl = frameRef.current
    const viewportEl = viewportRef.current
    if (!frameEl || !viewportEl)
      return

    const applyPanVariables = (nextPan: number, nextMaxPan: number, contentWidth: number) => {
      const clampedPan = nextMaxPan > 0.5 ? Math.min(nextMaxPan, Math.max(0, nextPan)) : 0
      panRef.current = clampedPan
      maxPanRef.current = nextMaxPan

      if (clampedPan > 0.5) {
        frameEl.style.setProperty('--kumo-table-pan-x', `${clampedPan}px`)
        frameEl.setAttribute('data-pan-left', '')
      }
      else {
        frameEl.style.removeProperty('--kumo-table-pan-x')
        frameEl.removeAttribute('data-pan-left')
      }

      if (nextMaxPan > 0.5) {
        frameEl.style.setProperty('--kumo-table-max-pan', `${nextMaxPan}px`)
        frameEl.setAttribute('data-overflow-x', '')
      }
      else {
        frameEl.style.removeProperty('--kumo-table-max-pan')
        frameEl.removeAttribute('data-overflow-x')
      }

      if (nextMaxPan - clampedPan > 0.5) {
        frameEl.setAttribute('data-pan-right', '')
      }
      else {
        frameEl.removeAttribute('data-pan-right')
      }

      const spacer = scrollbarSpacerRef.current
      if (spacer)
        spacer.style.width = nextMaxPan > 0.5 ? `${contentWidth}px` : '0px'

      const bar = scrollbarRef.current
      if (bar && !syncingFromScrollbarRef.current && Math.abs(bar.scrollLeft - clampedPan) > 0.5)
        bar.scrollLeft = clampedPan
    }

    const measure = () => {
      const contentEl = viewportEl.firstElementChild as HTMLElement | null
      if (!allowHorizontal || !contentEl) {
        applyPanVariables(0, 0, 0)
        return
      }
      const viewportWidth = viewportEl.clientWidth
      const contentWidth = Math.max(contentEl.scrollWidth, contentEl.offsetWidth)
      const nextMaxPan = Math.max(0, contentWidth - viewportWidth)
      applyPanVariables(panRef.current, nextMaxPan, contentWidth)
    }

    const setPan = (targetPan: number) => {
      const maxPan = maxPanRef.current
      if (maxPan <= 0.5)
        return false
      const clamped = Math.min(maxPan, Math.max(0, targetPan))
      if (Math.abs(clamped - panRef.current) < 0.25)
        return false
      panRef.current = clamped
      if (clamped > 0.5) {
        frameEl.style.setProperty('--kumo-table-pan-x', `${clamped}px`)
        frameEl.setAttribute('data-pan-left', '')
      }
      else {
        frameEl.style.removeProperty('--kumo-table-pan-x')
        frameEl.removeAttribute('data-pan-left')
      }
      if (maxPan - clamped > 0.5)
        frameEl.setAttribute('data-pan-right', '')
      else
        frameEl.removeAttribute('data-pan-right')

      const bar = scrollbarRef.current
      if (bar && !syncingFromScrollbarRef.current)
        bar.scrollLeft = clamped
      return true
    }

    const onWheel = (event: WheelEvent) => {
      if (maxPanRef.current <= 0.5)
        return
      const deltaX = event.deltaX !== 0 ? event.deltaX : (event.shiftKey ? event.deltaY : 0)
      if (deltaX === 0 || (!event.shiftKey && Math.abs(event.deltaY) > Math.abs(event.deltaX)))
        return
      if (setPan(panRef.current + deltaX))
        event.preventDefault()
    }

    let touchStartX = 0
    let touchStartY = 0
    let touchStartPan = 0
    let touchDirection: 'none' | 'x' | 'y' = 'none'

    const onTouchStart = (event: TouchEvent) => {
      if (maxPanRef.current <= 0.5 || event.touches.length !== 1)
        return
      touchStartX = event.touches[0].clientX
      touchStartY = event.touches[0].clientY
      touchStartPan = panRef.current
      touchDirection = 'none'
    }

    const onTouchMove = (event: TouchEvent) => {
      if (maxPanRef.current <= 0.5 || event.touches.length !== 1)
        return
      const dx = touchStartX - event.touches[0].clientX
      const dy = touchStartY - event.touches[0].clientY
      if (touchDirection === 'none') {
        if (Math.abs(dx) < 6 && Math.abs(dy) < 6)
          return
        touchDirection = Math.abs(dx) > Math.abs(dy) ? 'x' : 'y'
      }
      if (touchDirection === 'x' && setPan(touchStartPan + dx))
        event.preventDefault()
    }

    measure()

    let resizeObserver: ResizeObserver | undefined
    if (typeof ResizeObserver !== 'undefined') {
      resizeObserver = new ResizeObserver(measure)
      resizeObserver.observe(viewportEl)
      if (viewportEl.firstElementChild)
        resizeObserver.observe(viewportEl.firstElementChild)
    }

    let mutationObserver: MutationObserver | undefined
    if (typeof MutationObserver !== 'undefined') {
      mutationObserver = new MutationObserver(() => {
        resizeObserver?.disconnect()
        resizeObserver?.observe(viewportEl)
        if (viewportEl.firstElementChild)
          resizeObserver?.observe(viewportEl.firstElementChild)
        measure()
      })
      mutationObserver.observe(viewportEl, { childList: true })
    }

    window.addEventListener('resize', measure, { passive: true })
    if (allowHorizontal) {
      viewportEl.addEventListener('wheel', onWheel, { passive: false })
      viewportEl.addEventListener('touchstart', onTouchStart, { passive: true })
      viewportEl.addEventListener('touchmove', onTouchMove, { passive: false })
    }

    return () => {
      window.removeEventListener('resize', measure)
      viewportEl.removeEventListener('wheel', onWheel)
      viewportEl.removeEventListener('touchstart', onTouchStart)
      viewportEl.removeEventListener('touchmove', onTouchMove)
      resizeObserver?.disconnect()
      mutationObserver?.disconnect()
      frameEl.style.removeProperty('--kumo-table-pan-x')
      frameEl.style.removeProperty('--kumo-table-max-pan')
      frameEl.removeAttribute('data-overflow-x')
      frameEl.removeAttribute('data-pan-left')
      frameEl.removeAttribute('data-pan-right')
    }
  }, [allowHorizontal])

  const handleScrollbarScroll = () => {
    const bar = scrollbarRef.current
    const frameEl = frameRef.current
    if (!bar || !frameEl)
      return
    syncingFromScrollbarRef.current = true
    const maxPan = maxPanRef.current
    const clamped = Math.min(maxPan, Math.max(0, bar.scrollLeft))
    panRef.current = clamped
    if (clamped > 0.5) {
      frameEl.style.setProperty('--kumo-table-pan-x', `${clamped}px`)
      frameEl.setAttribute('data-pan-left', '')
    }
    else {
      frameEl.style.removeProperty('--kumo-table-pan-x')
      frameEl.removeAttribute('data-pan-left')
    }
    if (maxPan - clamped > 0.5)
      frameEl.setAttribute('data-pan-right', '')
    else
      frameEl.removeAttribute('data-pan-right')
    syncingFromScrollbarRef.current = false
  }

  return (
    <div
      ref={frameRef}
      className={cn(
        'group/frame relative flex min-h-0 min-w-0 max-w-full flex-col overflow-x-clip',
        framed
          ? 'rounded-control border border-(--kumo-button-line) bg-(--kumo-table-base) shadow-[0_1px_2px_0_var(--kumo-button-shadow-drop)]'
          : 'border-0 bg-transparent',
        className,
      )}
      data-framed={framed ? '' : undefined}
      data-slot="table-frame"
      {...props}
    >
      <div
        ref={viewportRef}
        className={cn('min-h-0 w-full min-w-0 max-w-full overflow-x-clip bg-transparent', scrollAreaClassName)}
        data-slot="table-viewport"
      >
        {children}
      </div>
      {allowHorizontal && (
        <div
          ref={scrollbarRef}
          aria-hidden="true"
          className="hidden w-full overflow-x-auto overflow-y-hidden border-t border-(--kumo-table-hairline) bg-(--kumo-table-base) group-data-[overflow-x]/frame:block"
          data-slot="table-horizontal-scrollbar"
          onScroll={handleScrollbarScroll}
        >
          <div ref={scrollbarSpacerRef} className="h-px w-0" />
        </div>
      )}
      {footer && (
        <div
          className={cn(
            'shrink-0 border-t border-(--kumo-table-hairline) bg-(--kumo-table-base)',
            framed && 'rounded-b-[calc(var(--radius-control)-1px)]',
            footerClassName,
          )}
          data-slot="table-frame-footer"
        >
          {footer}
        </div>
      )}
    </div>
  )
}

export { TableFrame }
