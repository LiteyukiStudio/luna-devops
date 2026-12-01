import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { OverflowList } from './overflow-list'

describe('overflow list', () => {
  it('renders all items inline without an overflow badge when count is within maxVisible', () => {
    render(
      <OverflowList
        getKey={item => item}
        items={['prod', 'staging', 'dev']}
        maxVisible={3}
        renderItem={item => <span>{item}</span>}
      />,
    )

    expect(screen.getByText('prod')).toBeInTheDocument()
    expect(screen.getByText('staging')).toBeInTheDocument()
    expect(screen.getByText('dev')).toBeInTheDocument()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('opens a virtualized scrollable popover on +N click without bubbling row clicks and reveals tail items on scroll', async () => {
    const user = userEvent.setup()
    const onRowClick = vi.fn()
    const items = Array.from({ length: 220 }, (_, index) => `stage-${index + 1}`)

    render(
      <div onClick={onRowClick}>
        <OverflowList
          getKey={item => item}
          items={items}
          maxVisible={3}
          renderItem={item => <span>{item}</span>}
        />
      </div>,
    )

    expect(screen.getByText('stage-1')).toBeInTheDocument()
    expect(screen.getByText('stage-2')).toBeInTheDocument()
    expect(screen.getByText('stage-3')).toBeInTheDocument()
    expect(screen.queryByText('stage-4')).not.toBeInTheDocument()

    const trigger = screen.getByRole('button', { name: '217 more' })
    expect(trigger).toHaveTextContent('+217')

    await user.click(trigger)
    expect(onRowClick).not.toHaveBeenCalled()

    const popover = await screen.findByRole('dialog', { name: '217 more' })
    const viewport = popover.querySelector<HTMLElement>('[data-slot="overflow-list-viewport"]')
    expect(viewport).not.toBeNull()
    if (!viewport)
      return
    expect(screen.getByText('stage-4')).toBeInTheDocument()
    expect(screen.queryByText('stage-220')).not.toBeInTheDocument()
    expect(viewport.querySelectorAll('li').length).toBeLessThanOrEqual(20)

    // Scroll to the bottom of the virtual list (217 * 28 = 6076px)
    Object.defineProperty(viewport, 'scrollTop', { configurable: true, value: 5800, writable: true })
    fireEvent.scroll(viewport)

    expect(screen.getByText('stage-220')).toBeInTheDocument()
    expect(screen.queryByText('stage-4')).not.toBeInTheDocument()
    expect(viewport.querySelectorAll('li').length).toBeLessThanOrEqual(20)

    await user.click(screen.getByText('stage-220'))
    expect(onRowClick).not.toHaveBeenCalled()
  })

  it('falls back safely when maxVisible is NaN and supports inline fragment mode', () => {
    const { container } = render(
      <div data-testid="parent">
        <OverflowList
          getKey={item => item}
          inline
          items={['a', 'b', 'c', 'd']}
          maxVisible={Number.NaN}
          renderItem={item => <span>{item}</span>}
        />
      </div>,
    )

    expect(container.querySelector('[data-slot="overflow-list"]')).not.toBeInTheDocument()
    expect(screen.getByText('a')).toBeInTheDocument()
    expect(screen.getByText('c')).toBeInTheDocument()
    expect(screen.queryByText('d')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: '1 more' })).toHaveTextContent('+1')
  })
})
