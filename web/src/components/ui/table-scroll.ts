export function findTableVerticalScrollParent(element: HTMLElement | null): HTMLElement | Window {
  let current = element?.parentElement ?? null
  while (current && current !== document.body && current !== document.documentElement) {
    // 跳过仅承担横向滚动的 Radix ScrollArea 视口，继续向上寻找真正的页面/抽屉纵向滚动容器
    if (
      current.dataset.slot === 'scroll-area-viewport'
      && current.parentElement?.getAttribute('data-scrollbars') === 'horizontal'
    ) {
      current = current.parentElement.parentElement
      continue
    }
    const { overflowY } = window.getComputedStyle(current)
    if (overflowY === 'auto' || overflowY === 'scroll' || overflowY === 'overlay')
      return current
    current = current.parentElement
  }
  return window
}
