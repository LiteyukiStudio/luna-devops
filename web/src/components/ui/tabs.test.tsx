import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { ContentTabs } from '@/components/common/content-tabs'
import { Tabs, TabsContent, TabsList, TabsTrigger } from './tabs'

function mockTabMetrics(el: HTMLElement, left: number, width: number) {
  Object.defineProperty(el, 'offsetLeft', { configurable: true, value: left })
  Object.defineProperty(el, 'offsetWidth', { configurable: true, value: width })
}

function ControlledTabsHarness({ onScrollIntoView }: { onScrollIntoView: ReturnType<typeof vi.fn> }) {
  const [value, setValue] = useState('overview')
  return (
    <Tabs value={value} onValueChange={setValue}>
      <TabsList variant="segmented">
        <TabsTrigger
          ref={(el) => {
            if (el) {
              mockTabMetrics(el, 2, 84)
              el.scrollIntoView = onScrollIntoView as unknown as Element['scrollIntoView']
            }
          }}
          value="overview"
        >
          Overview
        </TabsTrigger>
        <TabsTrigger
          ref={(el) => {
            if (el) {
              mockTabMetrics(el, 88, 112)
              el.scrollIntoView = onScrollIntoView as unknown as Element['scrollIntoView']
            }
          }}
          value="deployments"
        >
          Deployments
        </TabsTrigger>
      </TabsList>
      <TabsContent value="overview">Overview content</TabsContent>
      <TabsContent value="deployments">Deployments content</TabsContent>
    </Tabs>
  )
}

describe('tabs sliding indicator & overflow scroll', () => {
  it('snaps indicator on first mount without animating, then slides smoothly and scrolls active controlled tab into view', async () => {
    const user = userEvent.setup()
    const scrollIntoViewSpy = vi.fn()
    const { container } = render(<ControlledTabsHarness onScrollIntoView={scrollIntoViewSpy} />)

    const list = container.querySelector('[data-slot="tabs-list"]')
    const indicator = container.querySelector<HTMLElement>('[data-slot="tabs-indicator"]')
    expect(list).toHaveAttribute('data-indicator-ready', 'true')
    expect(indicator).toBeInTheDocument()
    expect(indicator).toHaveAttribute('data-ready', 'true')
    expect(indicator).toHaveAttribute('data-animated', 'false')
    expect(indicator?.style.transform).toBe('translateX(2px)')
    expect(indicator?.style.width).toBe('84px')
    expect(scrollIntoViewSpy).not.toHaveBeenCalled()

    await user.click(screen.getByRole('tab', { name: 'Deployments' }))

    await waitFor(() => {
      const updated = container.querySelector<HTMLElement>('[data-slot="tabs-indicator"]')
      expect(updated).toHaveAttribute('data-animated', 'true')
      expect(updated?.style.transform).toBe('translateX(88px)')
      expect(updated?.style.width).toBe('112px')
    })
    expect(scrollIntoViewSpy).toHaveBeenCalledWith({
      behavior: 'smooth',
      block: 'nearest',
      inline: 'nearest',
    })
  })

  it('shows horizontal scroll controls in ContentTabs when overflowing and scrolls smoothly on click', async () => {
    const user = userEvent.setup()
    const scrollBySpy = vi.fn()
    const onValueChange = vi.fn()
    const { container } = render(
      <ContentTabs
        hashRouting={false}
        tabs={[
          { label: 'Overview', value: 'overview' },
          { label: 'Metrics', value: 'metrics' },
          { label: 'Deployments', value: 'deployments' },
          { label: 'Settings', value: 'settings' },
        ]}
        value="overview"
        onValueChange={onValueChange}
      >
        <TabsContent value="overview">Overview</TabsContent>
      </ContentTabs>,
    )

    const scrollport = container.querySelector<HTMLElement>('.overflow-x-auto')
    expect(scrollport).not.toBeNull()
    if (!scrollport)
      return

    Object.defineProperty(scrollport, 'clientWidth', { configurable: true, value: 240 })
    Object.defineProperty(scrollport, 'scrollWidth', { configurable: true, value: 520 })
    Object.defineProperty(scrollport, 'scrollLeft', { configurable: true, value: 40, writable: true })
    scrollport.scrollBy = scrollBySpy

    fireEvent.scroll(scrollport)

    const leftButton = await screen.findByRole('button', { name: 'Scroll left' })
    const rightButton = await screen.findByRole('button', { name: 'Scroll right' })
    await user.click(leftButton)
    await user.click(rightButton)

    expect(scrollBySpy).toHaveBeenNthCalledWith(1, { behavior: 'smooth', left: -160 })
    expect(scrollBySpy).toHaveBeenNthCalledWith(2, { behavior: 'smooth', left: 160 })
  })
})
