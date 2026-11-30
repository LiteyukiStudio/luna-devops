import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { Button } from './button'

describe('button kumo styling', () => {
  it('applies Kumo emphasis gradient and ring classes for default and destructive variants without hardcoding colors', () => {
    render(
      <div>
        <Button>Create Worker</Button>
        <Button variant="destructive">Delete</Button>
        <Button variant="outline">Cancel</Button>
        <Button variant="secondary">Connect</Button>
        <Button variant="ghost">More</Button>
        <Button variant="link">Docs</Button>
      </div>,
    )

    const primary = screen.getByRole('button', { name: 'Create Worker' })
    expect(primary).toHaveAttribute('data-variant', 'default')
    expect(primary).toHaveClass(
      'kumo-btn-emphasis',
      'kumo-btn-primary',
      'bg-linear-to-b',
      'from-(--kumo-button-emphasis-gradient-start)',
      'to-(--kumo-button-emphasis-gradient-end)',
      'border-(--kumo-button-emphasis-ring)',
      'text-primary-foreground',
    )

    const destructive = screen.getByRole('button', { name: 'Delete' })
    expect(destructive).toHaveAttribute('data-variant', 'destructive')
    expect(destructive).toHaveClass('kumo-btn-emphasis', 'kumo-btn-destructive', 'bg-linear-to-b')

    const outline = screen.getByRole('button', { name: 'Cancel' })
    expect(outline).toHaveAttribute('data-variant', 'outline')
    expect(outline).toHaveClass('border-(--kumo-button-line)', 'bg-surface')

    const secondary = screen.getByRole('button', { name: 'Connect' })
    expect(secondary).toHaveAttribute('data-variant', 'secondary')
    expect(secondary).toHaveClass('bg-primary-subtle', 'text-primary-text')

    const ghost = screen.getByRole('button', { name: 'More' })
    expect(ghost).toHaveClass('shadow-none')

    const link = screen.getByRole('button', { name: 'Docs' })
    expect(link).toHaveClass('text-primary-text', 'shadow-none')
  })

  it('supports asChild composition and preserves explicit icon sizes', () => {
    render(
      <Button asChild size="sm" variant="outline">
        <a href="/projects">
          <svg className="size-3" data-testid="custom-svg" />
          Projects
        </a>
      </Button>,
    )

    const link = screen.getByRole('link', { name: 'Projects' })
    expect(link).toHaveAttribute('data-slot', 'button')
    expect(link).toHaveAttribute('data-size', 'sm')
    expect(link).toHaveAttribute('data-variant', 'outline')
    expect(screen.getByTestId('custom-svg')).toHaveClass('size-3')
  })
})
