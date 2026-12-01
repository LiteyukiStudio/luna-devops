import * as React from 'react'

import { cn } from '@/lib/utils'

function Textarea({ className, ...props }: React.ComponentProps<'textarea'>) {
  return (
    <textarea
      data-slot="textarea"
      className={cn(
        'flex field-sizing-content min-h-16 w-full rounded-control border border-(--kumo-button-line) bg-surface px-3 py-2 text-base shadow-[0_1px_2px_0_var(--kumo-button-shadow-drop)] transition-[color,border-color,box-shadow] outline-none placeholder:text-muted-foreground hover:border-(--kumo-button-line-hover) focus-visible:border-primary focus-visible:ring-2 focus-visible:ring-ring/35 disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:border-destructive aria-invalid:ring-2 aria-invalid:ring-destructive/20 md:text-sm dark:bg-surface dark:aria-invalid:ring-destructive/35',
        className,
      )}
      {...props}
    />
  )
}

export { Textarea }
