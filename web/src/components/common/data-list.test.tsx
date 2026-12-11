import { fireEvent, render, screen } from '@testing-library/react'
import { createPortal } from 'react-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from '@/i18n'
import { DataList } from './data-list'

const originalMatchMedia = window.matchMedia

afterEach(() => {
  Object.defineProperty(window, 'matchMedia', { configurable: true, value: originalMatchMedia })
})

function setMobileViewport() {
  Object.defineProperty(window, 'matchMedia', {
    configurable: true,
    value: (query: string) => ({
      matches: query === '(max-width: 47.999rem)',
      media: query,
      onchange: null,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
    }),
  })
}

const columns = [{ key: 'name', header: 'Name', render: (item: { id: string, name: string }) => item.name }]

describe('data list behavior', () => {
  it('opens an actionable row by pointer or keyboard without stealing nested actions', () => {
    const onRowClick = vi.fn()
    const onNestedClick = vi.fn()
    render(
      <DataList
        columns={[
          ...columns,
          { key: 'actions', header: 'Actions', render: () => <button type="button" onClick={onNestedClick}>Inspect</button> },
        ]}
        emptyTitle="Empty"
        items={[{ id: 'one', name: 'One' }]}
        rowActionLabel={() => 'Open One'}
        rowKey={item => item.id}
        onRowClick={onRowClick}
      />,
    )

    const row = screen.getByLabelText('Open One')
    fireEvent.click(row)
    fireEvent.keyDown(row, { key: 'Enter' })
    expect(onRowClick).toHaveBeenCalledTimes(2)

    fireEvent.click(screen.getByRole('button', { name: 'Inspect' }))
    expect(onNestedClick).toHaveBeenCalledOnce()
    expect(onRowClick).toHaveBeenCalledTimes(2)
  })

  it('renders query controls and reports search input', () => {
    const onSearch = vi.fn()
    render(
      <DataList
        columns={columns}
        emptyTitle="Empty"
        items={[{ id: 'one', name: 'One' }]}
        rowKey={item => item.id}
        search={{ value: '', placeholder: 'Search projects', onChange: onSearch }}
        toolbar={<button type="button">Sort projects</button>}
        toolbarActions={<button type="button">Create project</button>}
      />,
    )

    expect(screen.getByRole('textbox', { name: 'Search projects' })).toBeVisible()
    fireEvent.change(screen.getByPlaceholderText('Search projects'), { target: { value: 'demo' } })
    expect(onSearch).toHaveBeenCalledWith('demo')
    expect(screen.getByRole('button', { name: 'Sort projects' })).toBeVisible()
    expect(screen.getByRole('button', { name: 'Create project' })).toBeVisible()
  })

  it('reports row and select-all selection changes and exposes partial selection', () => {
    const onSelectionChange = vi.fn()
    const { rerender } = render(
      <DataList
        columns={columns}
        emptyTitle="Empty"
        items={[{ id: 'one', name: 'One' }, { id: 'two', name: 'Two' }]}
        rowKey={item => item.id}
        selection={{
          selectedKeys: [],
          selectAllLabel: 'Select all',
          selectRowLabel: item => `Select ${item.name}`,
          selectedLabel: 'Selected',
          onSelectionChange,
        }}
      />,
    )

    fireEvent.click(screen.getByLabelText('Select One'))
    expect(onSelectionChange).toHaveBeenLastCalledWith(['one'])
    fireEvent.click(screen.getByLabelText('Select all'))
    expect(onSelectionChange).toHaveBeenLastCalledWith(['one', 'two'])

    rerender(
      <DataList
        columns={columns}
        emptyTitle="Empty"
        items={[{ id: 'one', name: 'One' }, { id: 'two', name: 'Two' }]}
        rowKey={item => item.id}
        selection={{
          selectedKeys: ['one'],
          selectAllLabel: 'Select all',
          selectRowLabel: item => `Select ${item.name}`,
          selectedLabel: 'Selected',
          onSelectionChange,
        }}
      />,
    )
    expect(screen.getByLabelText('Select all')).toHaveAttribute('aria-checked', 'mixed')
  })

  it('shows pagination only for non-empty multi-page results and reports navigation', () => {
    const onPageChange = vi.fn()
    const { rerender } = render(
      <DataList
        columns={columns}
        emptyTitle="Empty"
        items={[{ id: 'one', name: 'One' }]}
        pagination={{ page: 1, pageInfoLabel: 'Page 1', pageSize: 10, total: 20, totalPages: 2, onPageChange }}
        rowKey={item => item.id}
      />,
    )

    fireEvent.click(screen.getByLabelText('Go to page 2'))
    expect(onPageChange).toHaveBeenCalledWith(2)

    rerender(
      <DataList
        columns={columns}
        emptyTitle="Empty"
        items={[]}
        pagination={{ page: 1, pageInfoLabel: '0 items', pageSize: 10, total: 0, totalPages: 0, onPageChange }}
        rowKey={item => item.id}
      />,
    )
    expect(screen.queryByRole('navigation')).not.toBeInTheDocument()
    expect(screen.queryByText('0 items')).not.toBeInTheDocument()
  })

  it('renders a structured loading state instead of the empty state', () => {
    render(<DataList columns={columns} emptyTitle="Empty" items={[]} loading rowKey={item => item.id} />)

    expect(screen.getByRole('status')).toHaveAttribute('aria-busy', 'true')
    expect(screen.queryByText('Empty')).not.toBeInTheDocument()
  })

  it('collapses action groups into one mobile overflow trigger', () => {
    setMobileViewport()
    render(
      <DataList
        columns={[
          ...columns,
          {
            key: 'actions',
            header: 'Actions',
            sticky: 'right',
            render: () => (
              <div>
                <button type="button">Edit</button>
                <button type="button">Delete</button>
              </div>
            ),
          },
        ]}
        emptyTitle="Empty"
        items={[{ id: 'one', name: 'One' }]}
        rowKey={item => item.id}
      />,
    )

    expect(screen.queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Actions' }))
    expect(screen.getByRole('button', { name: 'Edit' })).toBeVisible()
    expect(screen.getByRole('button', { name: 'Delete' })).toBeVisible()
  })

  it('keeps an existing responsive action menu inline on mobile', () => {
    setMobileViewport()
    render(
      <DataList
        columns={[
          ...columns,
          { key: 'actions', header: 'Actions', mobileActions: 'inline', render: () => <button type="button">Existing menu</button> },
        ]}
        emptyTitle="Empty"
        items={[{ id: 'one', name: 'One' }]}
        rowKey={item => item.id}
      />,
    )

    expect(screen.getByRole('button', { name: 'Existing menu' })).toBeVisible()
    expect(screen.queryByRole('button', { name: 'Actions' })).not.toBeInTheDocument()
  })

  it('renders filtered empty results with a clear action', () => {
    const clearFilters = vi.fn()
    render(
      <DataList
        columns={columns}
        emptyActions={<button type="button" onClick={clearFilters}>Clear filters</button>}
        emptyMode="filtered"
        emptyTitle="No matching results"
        items={[]}
        rowKey={item => item.id}
      />,
    )

    fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }))
    expect(clearFilters).toHaveBeenCalledOnce()
    expect(screen.getByText('No matching results')).toBeVisible()
  })

  it('shows the error slot with retry instead of the empty state or stale rows', async () => {
    await i18next.changeLanguage('en-US')
    const retry = vi.fn()
    render(
      <DataList
        columns={columns}
        emptyTitle="Nothing here"
        error={{ description: 'Try again later', onRetry: retry, title: 'Failed to load' }}
        items={[{ id: 'one', name: 'Stale row' }]}
        pagination={{ page: 1, pageInfoLabel: 'Page 1', pageSize: 10, total: 1, totalPages: 1, onPageChange: vi.fn() }}
        rowKey={item => item.id}
      />,
    )

    expect(screen.getByRole('alert')).toHaveTextContent('Failed to load')
    expect(screen.queryByText('Nothing here')).not.toBeInTheDocument()
    expect(screen.queryByText('Stale row')).not.toBeInTheDocument()
    expect(screen.queryByText('Page 1')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(retry).toHaveBeenCalledOnce()
  })

  it('keeps the loading skeleton ahead of the error slot', () => {
    render(
      <DataList
        columns={columns}
        emptyTitle="Nothing here"
        error={{ title: 'Failed to load' }}
        items={[]}
        loading
        rowKey={item => item.id}
      />,
    )

    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(screen.queryByText('Nothing here')).not.toBeInTheDocument()
  })

  it('expands naturally without viewport height clipping and uses overflow-x-clip so native CSS sticky reaches the outer scroll container', () => {
    const { container } = render(
      <DataList
        columns={columns}
        emptyTitle="Empty"
        items={[{ id: 'one', name: 'One' }, { id: 'two', name: 'Two' }]}
        rowKey={item => item.id}
      />,
    )

    const root = container.querySelector('[data-slot="data-list"]')
    const tableFrame = container.querySelector('[data-slot="table-frame"]')
    const tableViewport = container.querySelector('[data-slot="table-viewport"]')
    const header = container.querySelector('[data-slot="table-header"]')
    const headCell = container.querySelector('[data-slot="table-head"]')

    expect(root).not.toBeNull()
    expect(root?.className).not.toMatch(/md:max-h-\[calc\(100d?vh-/)
    expect(root?.className).not.toMatch(/md:h-\[calc\(100d?vh-/)
    expect(tableFrame).not.toHaveClass('flex-1')
    expect(tableFrame).not.toHaveClass('overflow-hidden')
    expect(tableFrame).toHaveClass('overflow-x-clip')
    expect(tableViewport).toHaveClass('overflow-x-clip')
    expect(header).toHaveAttribute('data-sticky', '')
    expect(header).toHaveAttribute('data-compact', '')
    expect(headCell).toHaveClass('group-data-[sticky]/header:sticky', 'group-data-[sticky]/header:top-0')
  })

  it('toggles stuck shadow state without main-thread Y translation when the parent vertical scroll container scrolls past the table top', () => {
    const { container } = render(
      <div style={{ overflowY: 'auto' }}>
        <DataList
          columns={columns}
          emptyTitle="Empty"
          items={[{ id: 'one', name: 'One' }, { id: 'two', name: 'Two' }, { id: 'three', name: 'Three' }]}
          rowKey={item => item.id}
        />
      </div>,
    )

    const scrollHost = container.firstElementChild as HTMLElement
    const table = container.querySelector('table') as HTMLElement
    const header = container.querySelector('[data-slot="table-header"]') as HTMLElement

    vi.spyOn(scrollHost, 'getBoundingClientRect').mockReturnValue({
      top: 48,
      bottom: 648,
      left: 0,
      right: 800,
      width: 800,
      height: 600,
      x: 0,
      y: 48,
      toJSON: () => ({}),
    })
    vi.spyOn(header, 'getBoundingClientRect').mockReturnValue({
      top: 48,
      bottom: 88,
      left: 0,
      right: 800,
      width: 800,
      height: 40,
      x: 0,
      y: 48,
      toJSON: () => ({}),
    })

    // Scrolled 120px past the top of scrollHost: native CSS sticky holds Y, JS only marks data-stuck
    vi.spyOn(table, 'getBoundingClientRect').mockReturnValue({
      top: -72,
      bottom: 928,
      left: 0,
      right: 800,
      width: 800,
      height: 1000,
      x: 0,
      y: -72,
      toJSON: () => ({}),
    })
    fireEvent.scroll(scrollHost)

    expect(header).toHaveAttribute('data-stuck', '')
    expect(header.style.getPropertyValue('--kumo-table-sticky-y')).toBe('')

    // Scrolled back to top: header unsticks cleanly
    vi.spyOn(table, 'getBoundingClientRect').mockReturnValue({
      top: 68,
      bottom: 1068,
      left: 0,
      right: 800,
      width: 800,
      height: 1000,
      x: 0,
      y: 68,
      toJSON: () => ({}),
    })
    fireEvent.scroll(scrollHost)

    expect(header).not.toHaveAttribute('data-stuck')
    expect(header.style.getPropertyValue('--kumo-table-sticky-y')).toBe('')
  })

  it('enforces 32px button height in toolbar and collapses empty null-rendering permission toolbar slots', () => {
    function HiddenPermissionControl() {
      return null
    }
    const { container } = render(
      <DataList
        columns={columns}
        emptyTitle="Empty"
        items={[{ id: 'one', name: 'One' }]}
        rowKey={item => item.id}
        toolbar={<HiddenPermissionControl />}
      />,
    )

    const tools = container.querySelector('[data-slot="data-list-tools"]')
    const controls = container.querySelector('[data-slot="data-list-tools-controls"]')
    expect(tools?.className).toContain('[&_[data-slot=button]]:h-8')
    expect(tools?.className).toContain('has-[>[data-slot=data-list-tools-controls]:only-child:empty]:hidden')
    expect(controls).toBeEmptyDOMElement()
    expect(controls).toHaveClass('empty:hidden')
  })

  it('uses clean unstriped rows by default and only enables zebra striping when striped is true', () => {
    const { container, rerender } = render(
      <DataList
        columns={columns}
        emptyTitle="Empty"
        items={[{ id: 'one', name: 'One' }, { id: 'two', name: 'Two' }]}
        rowKey={item => item.id}
      />,
    )

    const table = container.querySelector('[data-slot="data-list-table"]')
    const firstRow = container.querySelector('[data-slot="table-row"]')
    expect(table).not.toHaveAttribute('data-striped')
    expect(firstRow).toHaveClass('group-data-[striped]/table:even:[--kumo-table-row-bg:var(--kumo-table-elevated)]')
    expect(firstRow).not.toHaveClass('even:[--kumo-table-row-bg:var(--kumo-table-elevated)]')

    rerender(
      <DataList
        columns={columns}
        emptyTitle="Empty"
        items={[{ id: 'one', name: 'One' }, { id: 'two', name: 'Two' }]}
        rowKey={item => item.id}
        striped
      />,
    )

    expect(container.querySelector('[data-slot="data-list-table"]')).toHaveAttribute('data-striped', '')
  })

  it('ignores actions-column clicks, portal clicks, and non-clickable rows when onRowClick is set', () => {
    const onRowClick = vi.fn()
    render(
      <DataList
        columns={[
          ...columns,
          {
            key: 'actions',
            header: 'Actions',
            width: 'actions',
            render: item => (
              <div data-testid={`actions-wrap-${item.id}`}>
                <button disabled type="button">Disabled</button>
                {item.id === 'one' && createPortal(<div data-testid="portal-separator" />, document.body)}
              </div>
            ),
          },
        ]}
        emptyTitle="Empty"
        isRowClickable={item => item.id === 'one'}
        items={[{ id: 'one', name: 'One' }, { id: 'two', name: 'Two' }]}
        rowActionLabel={item => `Open ${item.name}`}
        rowKey={item => item.id}
        onRowClick={onRowClick}
      />,
    )

    fireEvent.click(screen.getByTestId('actions-wrap-one'))
    fireEvent.click(screen.getByTestId('portal-separator'))
    expect(onRowClick).not.toHaveBeenCalled()

    const disabledRow = screen.getByText('Two').closest('tr') as HTMLTableRowElement
    expect(disabledRow).not.toHaveAttribute('tabindex')
    expect(disabledRow).not.toHaveAttribute('aria-label')
    fireEvent.click(disabledRow)
    expect(onRowClick).not.toHaveBeenCalled()

    const activeRow = screen.getByLabelText('Open One')
    fireEvent.click(activeRow)
    expect(onRowClick).toHaveBeenCalledOnce()
  })

  it('does not render an empty mobile action menu when the actions renderer returns null', () => {
    setMobileViewport()
    render(
      <DataList
        columns={[
          ...columns,
          { key: 'actions', header: 'Actions', width: 'actions', render: () => null },
        ]}
        emptyTitle="Empty"
        items={[{ id: 'one', name: 'One' }]}
        rowKey={item => item.id}
      />,
    )

    expect(screen.queryByRole('button', { name: 'Actions' })).not.toBeInTheDocument()
  })
})
