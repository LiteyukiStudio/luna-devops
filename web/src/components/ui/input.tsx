import * as React from 'react'

import { cn } from '@/lib/utils'

function Input({ className, type, ...props }: React.ComponentProps<'input'>) {
  return (
    <input
      type={type}
      data-slot="input"
      className={cn(
        'h-9 w-full min-w-0 rounded-control border border-(--kumo-button-line) bg-surface px-3 py-1 text-base shadow-[0_1px_2px_0_var(--kumo-button-shadow-drop)] transition-[color,border-color,box-shadow] outline-none selection:bg-primary selection:text-primary-foreground file:inline-flex file:h-7 file:border-0 file:bg-transparent file:text-sm file:font-medium file:text-foreground placeholder:text-muted-foreground hover:border-(--kumo-button-line-hover) disabled:pointer-events-none disabled:cursor-not-allowed disabled:opacity-50 md:text-sm dark:bg-surface',
        'focus-visible:border-primary focus-visible:ring-2 focus-visible:ring-ring/35',
        'aria-invalid:border-destructive aria-invalid:ring-2 aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/35',
        className,
      )}
      {...props}
    />
  )
}

export { Input }
