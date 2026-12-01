import type { ComponentProps } from 'react'
import { cva } from 'class-variance-authority'

import { cn } from '@/lib/utils'

const badgeVariants = cva(
  'inline-flex w-fit max-w-full shrink-0 items-center justify-center gap-1.5 rounded-full border border-transparent px-2 py-0.5 text-[11.5px] leading-4 font-medium whitespace-nowrap transition-colors overflow-hidden',
  {
    variants: {
      variant: {
        default: 'border-transparent bg-primary text-primary-foreground',
        destructive: 'border-transparent bg-danger text-white',
        outline: 'border-(--kumo-button-line) bg-transparent text-foreground',
        secondary: 'border-transparent bg-muted text-foreground/85',
      },
    },
    defaultVariants: {
      variant: 'secondary',
    },
  },
)

function Badge({
  className,
  variant,
  ...props
}: ComponentProps<'span'> & {
  variant?: 'default' | 'destructive' | 'outline' | 'secondary'
}) {
  return <span className={cn(badgeVariants({ className, variant }))} {...props} />
}

export { Badge }
