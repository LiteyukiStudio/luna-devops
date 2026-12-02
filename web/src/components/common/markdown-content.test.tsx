import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { MarkdownContent } from './markdown-content'

describe('markdown content renderer', () => {
  it('renders https images when allowImages is enabled and blocks unsafe schemes', () => {
    render(
      <MemoryRouter>
        <MarkdownContent allowImages>
          {`![Banner](https://example.com/banner.png)\n\n![Insecure](http://example.com/insecure.png)`}
        </MarkdownContent>
      </MemoryRouter>,
    )

    const img = screen.getByRole('img', { name: 'Banner' })
    expect(img).toHaveAttribute('src', 'https://example.com/banner.png')
    expect(img).toHaveAttribute('referrerpolicy', 'no-referrer')
    expect(screen.queryByRole('img', { name: 'Insecure' })).not.toBeInTheDocument()
    expect(screen.getByText('Insecure')).toBeInTheDocument()
  })

  it('falls back to alt text when allowImages is disabled', () => {
    render(
      <MemoryRouter>
        <MarkdownContent>
          ![Diagram](https://example.com/diagram.png)
        </MarkdownContent>
      </MemoryRouter>,
    )

    expect(screen.queryByRole('img')).not.toBeInTheDocument()
    expect(screen.getByText('Diagram')).toBeInTheDocument()
  })
})
