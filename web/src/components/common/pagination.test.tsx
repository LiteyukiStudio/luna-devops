import { createEvent, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import i18next from '@/i18n'
import { PaginationController } from './pagination'

function LocationProbe() {
  const location = useLocation()
  return <div data-testid="location">{`${location.pathname}${location.search}`}</div>
}

describe('pagination controller', () => {
  beforeEach(async () => {
    await i18next.changeLanguage('en-US')
  })

  it('does not render controls when the normalized page total is zero', () => {
    const { container } = render(<PaginationController initialPage={1} total={0} />)

    expect(container).toBeEmptyDOMElement()
    expect(screen.queryByRole('navigation')).not.toBeInTheDocument()
  })

  it('does not report the current page merely because controls mounted', () => {
    const onPageChange = vi.fn()
    render(<PaginationController initialPage={2} pageSize={10} total={30} onPageChange={onPageChange} />)

    expect(onPageChange).not.toHaveBeenCalled()
  })

  it('reports only an out-of-range controlled page adjustment', () => {
    const onPageChange = vi.fn()
    render(<PaginationController initialPage={9} pageSize={10} total={21} onPageChange={onPageChange} />)

    expect(onPageChange).toHaveBeenCalledOnce()
    expect(onPageChange).toHaveBeenCalledWith(3)
  })

  it('renders clean query-param hrefs and preserves modified clicks for new-tab navigation when syncSearchParams is enabled', () => {
    const onPageChange = vi.fn()
    render(
      <MemoryRouter initialEntries={['/projects?visibility=all&page=2&pageSize=20']}>
        <PaginationController
          defaultPageSize={10}
          initialPage={2}
          pageSize={20}
          syncSearchParams
          total={60}
          onPageChange={onPageChange}
        />
      </MemoryRouter>,
    )

    const page1Link = screen.getByLabelText('Go to page 1')
    const page3Link = screen.getByLabelText('Go to page 3')
    expect(page1Link).toHaveAttribute('href', '/projects?visibility=all&pageSize=20')
    expect(page3Link).toHaveAttribute('href', '/projects?visibility=all&page=3&pageSize=20')

    let preventedBeforeBubble = false
    const stopJsdomNavigation = (event: MouseEvent) => {
      preventedBeforeBubble = event.defaultPrevented
      event.preventDefault()
    }
    window.addEventListener('click', stopJsdomNavigation)
    const modifiedClick = createEvent.click(page3Link, { button: 0, metaKey: true })
    fireEvent(page3Link, modifiedClick)
    window.removeEventListener('click', stopJsdomNavigation)
    expect(preventedBeforeBubble).toBe(false)
    expect(onPageChange).not.toHaveBeenCalled()

    const plainClick = createEvent.click(page3Link, { button: 0 })
    fireEvent(page3Link, plainClick)
    expect(plainClick.defaultPrevented).toBe(true)
    expect(onPageChange).toHaveBeenCalledWith(3)
  })

  it('syncs uncontrolled page navigation directly with URL search parameters when syncSearchParams is enabled', () => {
    render(
      <MemoryRouter initialEntries={['/users?page=2']}>
        <PaginationController defaultPageSize={10} syncSearchParams total={30} />
        <LocationProbe />
      </MemoryRouter>,
    )

    expect(screen.getByLabelText('Go to page 2')).toHaveAttribute('aria-current', 'page')
    fireEvent.click(screen.getByLabelText('Go to page 3'))
    expect(screen.getByTestId('location')).toHaveTextContent('/users?page=3')
    fireEvent.click(screen.getByLabelText('Go to page 1'))
    expect(screen.getByTestId('location')).toHaveTextContent('/users')
  })

  it('keeps the pageSize selector visible on a single page when user selected a non-default pageSize', () => {
    const onPageSizeChange = vi.fn()
    render(
      <PaginationController
        defaultPageSize={10}
        hideOnSinglePage
        initialPage={1}
        pageSize={50}
        total={25}
        onPageSizeChange={onPageSizeChange}
      />,
    )

    expect(screen.queryByRole('navigation')).not.toBeInTheDocument()
    expect(screen.getByLabelText('Select rows per page')).toBeInTheDocument()
  })
})
