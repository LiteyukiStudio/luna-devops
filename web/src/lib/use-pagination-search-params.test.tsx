import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { usePaginationSearchParams } from './use-pagination-search-params'
import { useResultVisibility } from './use-result-visibility'

function PaginationProbe({
  clearHashOnChange = false,
  defaultPageSize = 10,
  enabled = true,
  onRenderState,
  pageSizeOptions = [10, 20, 50, 100],
}: {
  clearHashOnChange?: boolean
  defaultPageSize?: number
  enabled?: boolean
  onRenderState?: (state: { page: number, pageSize: number }) => void
  pageSizeOptions?: readonly number[]
}) {
  const location = useLocation()
  const { page, pageSize, resetPage, setPage, setPageSize } = usePaginationSearchParams({
    clearHashOnChange,
    defaultPageSize,
    enabled,
    pageSizeOptions,
  })
  const [visibility, setVisibility] = useResultVisibility(true)
  onRenderState?.({ page, pageSize })

  return (
    <div>
      <div data-testid="state">{`${page}:${pageSize}:${visibility}`}</div>
      <div data-testid="url">{`${location.pathname}${location.search}${location.hash}`}</div>
      <button type="button" onClick={() => setPage(2)}>page-2</button>
      <button type="button" onClick={() => setPage(1)}>page-1</button>
      <button type="button" onClick={() => setPageSize(50)}>size-50</button>
      <button type="button" onClick={() => setPageSize(defaultPageSize)}>size-default</button>
      <button
        type="button"
        onClick={() => {
          setPageSize(20)
          setPage(1)
        }}
      >
        size-20-and-reset
      </button>
      <button
        type="button"
        onClick={() => {
          setVisibility('all')
          resetPage()
        }}
      >
        visibility-all-and-reset
      </button>
    </div>
  )
}

describe('usePaginationSearchParams', () => {
  it('derives initial page and pageSize synchronously on first render without firing a default page=1 state', () => {
    const renders: Array<{ page: number, pageSize: number }> = []
    render(
      <MemoryRouter initialEntries={['/events?page=3&pageSize=50&eventId=evt_1']}>
        <PaginationProbe defaultPageSize={20} onRenderState={state => renders.push(state)} />
      </MemoryRouter>,
    )

    expect(renders[0]).toEqual({ page: 3, pageSize: 50 })
    expect(screen.getByTestId('state')).toHaveTextContent('3:50:related')
  })

  it('falls back safely on invalid page or unwhitelisted pageSize query parameters', () => {
    render(
      <MemoryRouter initialEntries={['/projects?page=-2&pageSize=999']}>
        <PaginationProbe defaultPageSize={10} pageSizeOptions={[10, 20, 50]} />
      </MemoryRouter>,
    )

    expect(screen.getByTestId('state')).toHaveTextContent('1:10:related')
  })

  it('keeps URLs clean on default values while preserving unrelated query parameters and hash', () => {
    render(
      <MemoryRouter initialEntries={['/projects/prj_1?tab=volumes#detail']}>
        <PaginationProbe defaultPageSize={20} />
      </MemoryRouter>,
    )

    fireEvent.click(screen.getByRole('button', { name: 'page-2' }))
    expect(screen.getByTestId('url')).toHaveTextContent('/projects/prj_1?tab=volumes&page=2#detail')

    fireEvent.click(screen.getByRole('button', { name: 'size-50' }))
    expect(screen.getByTestId('state')).toHaveTextContent('1:50:related')
    expect(screen.getByTestId('url')).toHaveTextContent('/projects/prj_1?tab=volumes&pageSize=50#detail')

    fireEvent.click(screen.getByRole('button', { name: 'size-default' }))
    expect(screen.getByTestId('url')).toHaveTextContent('/projects/prj_1?tab=volumes#detail')
  })

  it('composes multiple search-param updates in the same event handler without overwriting each other', () => {
    render(
      <MemoryRouter initialEntries={['/events?page=4&eventId=evt_9']}>
        <PaginationProbe defaultPageSize={20} />
      </MemoryRouter>,
    )

    fireEvent.click(screen.getByRole('button', { name: 'size-20-and-reset' }))
    expect(screen.getByTestId('state')).toHaveTextContent('1:20:related')
    expect(screen.getByTestId('url')).toHaveTextContent('/events?eventId=evt_9')

    fireEvent.click(screen.getByRole('button', { name: 'page-2' }))
    expect(screen.getByTestId('url')).toHaveTextContent('/events?eventId=evt_9&page=2')

    fireEvent.click(screen.getByRole('button', { name: 'visibility-all-and-reset' }))
    expect(screen.getByTestId('state')).toHaveTextContent('1:20:all')
    expect(screen.getByTestId('url')).toHaveTextContent('/events?eventId=evt_9&visibility=all')
  })

  it('uses isolated local state without touching the URL when enabled is false', () => {
    render(
      <MemoryRouter initialEntries={['/billing?tab=ledger']}>
        <PaginationProbe defaultPageSize={10} enabled={false} />
      </MemoryRouter>,
    )

    fireEvent.click(screen.getByRole('button', { name: 'page-2' }))
    expect(screen.getByTestId('state')).toHaveTextContent('2:10:related')
    expect(screen.getByTestId('url')).toHaveTextContent('/billing?tab=ledger')

    fireEvent.click(screen.getByRole('button', { name: 'size-50' }))
    expect(screen.getByTestId('state')).toHaveTextContent('1:50:related')
    expect(screen.getByTestId('url')).toHaveTextContent('/billing?tab=ledger')
  })

  it('clears location hash on pagination change when clearHashOnChange is enabled', () => {
    render(
      <MemoryRouter initialEntries={['/projects/prj_1/apps/app_1?tab=builds#buildRunId=bldr_1']}>
        <PaginationProbe clearHashOnChange defaultPageSize={10} />
      </MemoryRouter>,
    )

    fireEvent.click(screen.getByRole('button', { name: 'page-2' }))
    expect(screen.getByTestId('url')).toHaveTextContent('/projects/prj_1/apps/app_1?tab=builds&page=2')
  })
})
