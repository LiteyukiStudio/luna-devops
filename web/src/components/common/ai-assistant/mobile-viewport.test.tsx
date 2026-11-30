import { act, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AIMobileViewport } from './mobile-viewport'

function dispatchSingleTouchMove(target: Element, clientX: number, clientY: number, identifier = 1): Event {
  const move = new Event('touchmove', { bubbles: true, cancelable: true })
  Object.defineProperty(move, 'touches', {
    value: [{ clientX, clientY, identifier }],
  })
  target.dispatchEvent(move)
  return move
}

describe('ai assistant mobile viewport', () => {
  const originalVisualViewport = Object.getOwnPropertyDescriptor(window, 'visualViewport')
  const originalInnerHeight = Object.getOwnPropertyDescriptor(window, 'innerHeight')
  const originalInnerWidth = Object.getOwnPropertyDescriptor(window, 'innerWidth')

  afterEach(() => {
    if (originalVisualViewport)
      Object.defineProperty(window, 'visualViewport', originalVisualViewport)
    else
      delete (window as { visualViewport?: unknown }).visualViewport
    if (originalInnerHeight)
      Object.defineProperty(window, 'innerHeight', originalInnerHeight)
    if (originalInnerWidth)
      Object.defineProperty(window, 'innerWidth', originalInnerWidth)
    document.body.style.overflow = ''
    document.documentElement.style.overflow = ''
    vi.restoreAllMocks()
  })

  it('tracks the visual viewport, collapses safe-bottom when keyboard opens, and clamps rubber-band offsetTop', () => {
    vi.spyOn(window, 'requestAnimationFrame').mockImplementation((callback) => {
      callback(0)
      return 1
    })
    vi.spyOn(window, 'cancelAnimationFrame').mockImplementation(() => {})
    const listeners = new Map<string, EventListener>()
    const visualViewport = {
      height: 700,
      offsetLeft: 0,
      offsetTop: 12,
      scale: 1,
      width: 390,
      addEventListener: vi.fn((name: string, listener: EventListener) => listeners.set(name, listener)),
      removeEventListener: vi.fn((name: string) => listeners.delete(name)),
    }
    Object.defineProperty(window, 'innerHeight', { configurable: true, value: 768 })
    Object.defineProperty(window, 'innerWidth', { configurable: true, value: 1024 })
    Object.defineProperty(window, 'visualViewport', { configurable: true, value: visualViewport })
    document.body.style.overflow = 'auto'
    document.documentElement.style.overflow = 'clip'

    const { container, unmount } = render(<AIMobileViewport><div>mobile assistant</div></AIMobileViewport>)
    const viewport = screen.getByText('mobile assistant').parentElement!
    expect(container).toContainElement(viewport)
    expect(viewport).toHaveAttribute('data-ai-page-viewport')
    expect(viewport).not.toHaveAttribute('data-keyboard-open')
    expect(viewport).toHaveStyle({ height: '700px', left: '0px', top: '12px', width: '390px' })
    expect(viewport.style.getPropertyValue('--ai-safe-bottom')).toBe('env(safe-area-inset-bottom, 0px)')
    expect(document.body.style.overflow).toBe('auto')
    expect(document.documentElement.style.overflow).toBe('clip')

    // Soft keyboard opens (768 - 420 = 348 > 100): tracks height/offsetTop and collapses --ai-safe-bottom to 0px
    visualViewport.height = 420
    visualViewport.offsetLeft = 8
    visualViewport.offsetTop = 36
    visualViewport.width = 844
    act(() => listeners.get('resize')?.(new Event('resize')))
    expect(viewport).toHaveAttribute('data-keyboard-open', '')
    expect(viewport).toHaveStyle({ height: '420px', left: '8px', top: '36px', width: '844px' })
    expect(viewport.style.getPropertyValue('--ai-safe-bottom')).toBe('0px')

    // Keyboard closes (height === innerHeight) and iOS Safari rubber-bands offsetTop > 0: top stays clamped at 0px
    visualViewport.height = 768
    visualViewport.offsetLeft = 0
    visualViewport.offsetTop = 58
    visualViewport.width = 390
    act(() => listeners.get('scroll')?.(new Event('scroll')))
    expect(viewport).not.toHaveAttribute('data-keyboard-open')
    expect(viewport).toHaveStyle({ height: '768px', left: '0px', top: '0px', width: '390px' })

    // Pinch-zoom (scale > 1.01) preserves pan offset without clamping
    visualViewport.scale = 1.5
    visualViewport.height = 512
    visualViewport.offsetTop = 180
    act(() => listeners.get('scroll')?.(new Event('scroll')))
    expect(viewport).toHaveStyle({ height: '512px', top: '180px' })

    unmount()
    expect(document.body.style.overflow).toBe('auto')
    expect(document.documentElement.style.overflow).toBe('clip')
  })

  it('contains non-scrollable touch drags while preserving mid-gesture reversal, diagonal code scroll, and focused text input pan', () => {
    Object.defineProperty(window, 'innerHeight', { configurable: true, value: 768 })
    Object.defineProperty(window, 'innerWidth', { configurable: true, value: 390 })
    Object.defineProperty(window, 'visualViewport', {
      configurable: true,
      value: {
        height: 768,
        offsetLeft: 0,
        offsetTop: 0,
        scale: 1,
        width: 390,
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
      },
    })

    render(
      <AIMobileViewport>
        <header data-testid="chrome-header">Header</header>
        <input data-testid="search-input" type="text" />
        <textarea data-testid="composer-textarea" defaultValue="line 1\nline 2" />
        <div data-testid="timeline-scroll" style={{ overflowY: 'auto', overscrollBehaviorY: 'contain' }}>
          <pre data-testid="code-pre" style={{ overflowX: 'auto', overscrollBehaviorX: 'contain' }}>const x = 1</pre>
        </div>
      </AIMobileViewport>,
    )

    const header = screen.getByTestId('chrome-header')
    const searchInput = screen.getByTestId('search-input')
    const composerTextarea = screen.getByTestId('composer-textarea') as HTMLTextAreaElement
    const scroller = screen.getByTestId('timeline-scroll')
    const codePre = screen.getByTestId('code-pre')

    Object.defineProperty(scroller, 'clientHeight', { configurable: true, value: 300 })
    Object.defineProperty(scroller, 'scrollHeight', { configurable: true, value: 900 })
    Object.defineProperty(scroller, 'scrollTop', { configurable: true, value: 600, writable: true })

    Object.defineProperty(codePre, 'clientWidth', { configurable: true, value: 300 })
    Object.defineProperty(codePre, 'scrollWidth', { configurable: true, value: 800 })
    Object.defineProperty(codePre, 'scrollLeft', { configurable: true, value: 0, writable: true })

    // 1. Non-scrollable header blocks upward swipe (even slow 1px 120Hz frame deltas)
    fireEvent.touchStart(header, { touches: [{ clientX: 100, clientY: 200, identifier: 1 }] })
    expect(dispatchSingleTouchMove(header, 100, 199, 1).defaultPrevented).toBe(true)

    // 2. Bottom-pinned timeline blocks initial upward push, then immediately allows downward reversal WITHOUT lifting finger
    fireEvent.touchStart(scroller, { touches: [{ clientX: 100, clientY: 300, identifier: 2 }] })
    expect(dispatchSingleTouchMove(scroller, 100, 275, 2).defaultPrevented).toBe(true)
    expect(dispatchSingleTouchMove(scroller, 100, 292, 2).defaultPrevented).toBe(false)

    // 3. Diagonal swipe (~47 deg: dx = -8, dy = -9) on wide <pre> inside bottom-pinned timeline allows horizontal code scroll
    fireEvent.touchStart(codePre, { touches: [{ clientX: 200, clientY: 300, identifier: 3 }] })
    expect(dispatchSingleTouchMove(codePre, 192, 291, 3).defaultPrevented).toBe(false)

    // 4. Focused text <input> allows horizontal caret drag while still blocking accidental vertical page pull
    searchInput.focus()
    fireEvent.touchStart(searchInput, { touches: [{ clientX: 150, clientY: 60, identifier: 4 }] })
    expect(dispatchSingleTouchMove(searchInput, 130, 61, 4).defaultPrevented).toBe(false)
    expect(dispatchSingleTouchMove(searchInput, 130, 35, 4).defaultPrevented).toBe(true)

    // 5. Focused <textarea> with active non-collapsed selection allows vertical selection handle adjustment
    composerTextarea.focus()
    composerTextarea.setSelectionRange(0, 6)
    fireEvent.touchStart(composerTextarea, { touches: [{ clientX: 120, clientY: 120, identifier: 5 }] })
    expect(dispatchSingleTouchMove(composerTextarea, 120, 95, 5).defaultPrevented).toBe(false)
  })
})
