import type { ComponentProps } from 'react'

import { cn } from '@/lib/utils'

function Card({ className, padding = 'section', ...props }: ComponentProps<'div'> & { padding?: 'none' | 'section' }) {
  return (
    <div
      className={cn(
        'rounded-container border border-(--kumo-button-line) bg-surface shadow-surface-sm',
        padding === 'section' && 'p-section',
        className,
      )}
      data-slot="card"
      {...props}
    />
  )
}

function CardHeader({ className, ...props }: ComponentProps<'div'>) {
  return <div className={cn('grid auto-rows-min grid-rows-[auto_auto] items-start gap-1.5 px-4', className)} data-slot="card-header" {...props} />
}

function CardTitle({ className, ...props }: ComponentProps<'div'>) {
  return <div className={cn('font-semibold leading-none', className)} data-slot="card-title" {...props} />
}

function CardDescription({ className, ...props }: ComponentProps<'div'>) {
  return <div className={cn('text-sm text-muted-foreground', className)} data-slot="card-description" {...props} />
}

function CardContent({ className, ...props }: ComponentProps<'div'>) {
  return <div className={cn('px-4', className)} data-slot="card-content" {...props} />
}

function CardFooter({ className, ...props }: ComponentProps<'div'>) {
  return <div className={cn('flex items-center px-4', className)} data-slot="card-footer" {...props} />
}

export { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle }
