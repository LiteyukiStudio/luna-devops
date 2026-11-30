import type { CSSProperties, ReactNode } from 'react'
import { useEffect, useRef, useState } from 'react'

interface VisualViewportRect {
  height: number
  keyboardOpen: boolean
  left: number
  top: number
  width: number
}

const nonTextInputTypes = new Set([
  'button',
  'checkbox',
  'color',
  'file',
  'hidden',
  'image',
  'radio',
  'reset',
  'submit',
])

function currentVisualViewport(): VisualViewportRect {
  const viewport = window.visualViewport
  const layoutWidth = window.innerWidth
  const layoutHeight = window.innerHeight
  const width = viewport?.width ?? layoutWidth
  const height = viewport?.height ?? layoutHeight
  const scale = viewport?.scale ?? 1

  if (scale > 1.01) {
    return {
      height,
      keyboardOpen: false,
      left: Math.max(0, viewport?.offsetLeft ?? 0),
      top: Math.max(0, viewport?.offsetTop ?? 0),
      width,
    }
  }

  // 未双指缩放时，仅在软键盘压缩可视高度（height < layoutHeight）的合法范围内补偿正向 offsetTop；
  // 拦截 iOS Safari 橡皮筋回弹或地址栏伸缩产生的越界/负向 offsetTop，避免上滑时整个助手窗口反向往下滑。
  const maxOffsetTop = Math.max(0, layoutHeight - height)
  const maxOffsetLeft = Math.max(0, layoutWidth - width)
  const rawTop = viewport?.offsetTop ?? 0
  const rawLeft = viewport?.offsetLeft ?? 0
  const keyboardOpen = layoutHeight - height > 100

  return {
    height,
    keyboardOpen,
    left: Math.min(maxOffsetLeft, Math.max(0, rawLeft)),
    top: Math.min(maxOffsetTop, Math.max(0, rawTop)),
    width,
  }
}

function isScrollableOverflow(value: string): boolean {
  return value === 'auto' || value === 'scroll' || value === 'overlay'
}

function isBoundaryContained(value: string): boolean {
  return value === 'contain' || value === 'none'
}

function hasActiveSelectionWithin(root: HTMLElement): boolean {
  const active = document.activeElement
  if (
    active
    && root.contains(active)
    && (active instanceof HTMLTextAreaElement || (active instanceof HTMLInputElement && !nonTextInputTypes.has(active.type)))
  ) {
    try {
      if (
        typeof active.selectionStart === 'number'
        && typeof active.selectionEnd === 'number'
        && active.selectionStart !== active.selectionEnd
      ) {
        return true
      }
    }
    catch {
      // Ignore input types that do not support selectionStart/selectionEnd.
    }
  }

  if (typeof window.getSelection !== 'function')
    return false
  const selection = window.getSelection()
  if (!selection || selection.isCollapsed || !selection.anchorNode)
    return false
  return root.contains(selection.anchorNode)
}

function canScrollWithinViewport(
  target: EventTarget | null,
  root: HTMLElement,
  dx: number,
  dy: number,
): boolean {
  if (hasActiveSelectionWithin(root))
    return true

  const absX = Math.abs(dx)
  const absY = Math.abs(dy)
  // 支持单手拇指斜向滑动（约 26°~63° 弧线），允许嵌套横向代码/表格与外层纵向消息流各司其职
  let allowX = absX >= 0.5 && absX >= absY * 0.5
  let allowY = absY >= 0.5 && absY >= absX * 0.5
  let node = target instanceof Element ? target : null

  while (node && node !== root && (allowX || allowY)) {
    if (node instanceof HTMLInputElement) {
      if (node.type === 'range')
        return true
      if (allowX && !nonTextInputTypes.has(node.type) && (document.activeElement === node || node.scrollWidth > node.clientWidth + 1))
        return true
    }
    else if (node instanceof HTMLTextAreaElement || (node instanceof HTMLElement && node.isContentEditable)) {
      if (allowX && (document.activeElement === node || node.scrollWidth > node.clientWidth + 1))
        return true
    }

    if (node instanceof HTMLElement) {
      const style = window.getComputedStyle(node)

      if (allowY && isScrollableOverflow(style.overflowY) && node.scrollHeight > node.clientHeight + 1) {
        // dy > 0: 手指向下滑（内容向上滚）；dy < 0: 手指向上滑（内容向下滚）
        if ((dy > 0 && node.scrollTop > 0) || (dy < 0 && node.scrollTop + node.clientHeight < node.scrollHeight - 1))
          return true
        if (isBoundaryContained(style.overscrollBehaviorY))
          allowY = false
      }

      if (allowX && isScrollableOverflow(style.overflowX) && node.scrollWidth > node.clientWidth + 1) {
        if ((dx > 0 && node.scrollLeft > 0) || (dx < 0 && node.scrollLeft + node.clientWidth < node.scrollWidth - 1))
          return true
        if (isBoundaryContained(style.overscrollBehaviorX))
          allowX = false
      }
    }
    node = node.parentElement
  }

  return false
}

export function AIMobileViewport({ children }: { children: ReactNode }) {
  const rootRef = useRef<HTMLDivElement>(null)
  const activeTouchIdRef = useRef<number | null>(null)
  const [viewport, setViewport] = useState(currentVisualViewport)

  useEffect(() => {
    const visualViewport = window.visualViewport
    let frame = 0
    const update = () => {
      window.cancelAnimationFrame(frame)
      frame = window.requestAnimationFrame(() => {
        const nextViewport = currentVisualViewport()
        if (
          activeTouchIdRef.current === null
          && (visualViewport?.scale ?? 1) <= 1.01
          && nextViewport.top === 0
          && (window.scrollY !== 0 || window.scrollX !== 0)
          && typeof window.scrollTo === 'function'
        ) {
          window.scrollTo(0, 0)
        }
        setViewport(current => sameViewport(current, nextViewport) ? current : nextViewport)
      })
    }
    visualViewport?.addEventListener('resize', update)
    visualViewport?.addEventListener('scroll', update)
    window.addEventListener('orientationchange', update)
    window.addEventListener('resize', update)
    return () => {
      window.cancelAnimationFrame(frame)
      visualViewport?.removeEventListener('resize', update)
      visualViewport?.removeEventListener('scroll', update)
      window.removeEventListener('orientationchange', update)
      window.removeEventListener('resize', update)
    }
  }, [])

  useEffect(() => {
    const root = rootRef.current
    if (!root)
      return

    let lastX = 0
    let lastY = 0

    const syncSingleTouch = (touches: TouchList) => {
      if (touches.length === 1) {
        const touch = touches[0]!
        activeTouchIdRef.current = touch.identifier ?? 0
        lastX = touch.clientX
        lastY = touch.clientY
      }
      else {
        activeTouchIdRef.current = null
      }
    }

    const onTouchStart = (event: TouchEvent) => {
      syncSingleTouch(event.touches)
    }

    const onTouchEnd = (event: TouchEvent) => {
      syncSingleTouch(event.touches)
      if (
        activeTouchIdRef.current === null
        && (window.visualViewport?.scale ?? 1) <= 1.01
        && currentVisualViewport().top === 0
        && (window.scrollY !== 0 || window.scrollX !== 0)
        && typeof window.scrollTo === 'function'
      ) {
        window.scrollTo(0, 0)
      }
    }

    const onTouchMove = (event: TouchEvent) => {
      if (event.touches.length !== 1) {
        activeTouchIdRef.current = null
        return
      }
      const touch = event.touches[0]!
      const touchId = touch.identifier ?? 0
      if (activeTouchIdRef.current !== touchId) {
        activeTouchIdRef.current = touchId
        lastX = touch.clientX
        lastY = touch.clientY
        return
      }

      const dx = touch.clientX - lastX
      const dy = touch.clientY - lastY
      if (Math.abs(dx) < 0.5 && Math.abs(dy) < 0.5)
        return
      lastX = touch.clientX
      lastY = touch.clientY

      if (!event.cancelable || (window.visualViewport?.scale ?? 1) > 1.01)
        return

      if (!canScrollWithinViewport(event.target, root, dx, dy))
        event.preventDefault()
    }

    root.addEventListener('touchstart', onTouchStart, { passive: true })
    root.addEventListener('touchend', onTouchEnd, { passive: true })
    root.addEventListener('touchcancel', onTouchEnd, { passive: true })
    root.addEventListener('touchmove', onTouchMove, { passive: false })
    return () => {
      activeTouchIdRef.current = null
      root.removeEventListener('touchstart', onTouchStart)
      root.removeEventListener('touchend', onTouchEnd)
      root.removeEventListener('touchcancel', onTouchEnd)
      root.removeEventListener('touchmove', onTouchMove)
    }
  }, [])

  const style = {
    '--ai-safe-bottom': viewport.keyboardOpen ? '0px' : 'env(safe-area-inset-bottom, 0px)',
    'height': `${viewport.height}px`,
    'left': `${viewport.left}px`,
    'top': `${viewport.top}px`,
    'width': `${viewport.width}px`,
  } as CSSProperties

  return (
    <div
      ref={rootRef}
      className="fixed overflow-hidden overscroll-none bg-surface"
      data-ai-mobile-viewport
      data-ai-page-viewport
      data-keyboard-open={viewport.keyboardOpen ? '' : undefined}
      style={style}
    >
      {children}
    </div>
  )
}

function sameViewport(current: VisualViewportRect, next: VisualViewportRect): boolean {
  return current.height === next.height
    && current.keyboardOpen === next.keyboardOpen
    && current.left === next.left
    && current.top === next.top
    && current.width === next.width
}
