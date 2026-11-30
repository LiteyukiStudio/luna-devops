import type { ClassValue } from 'clsx'
import { clsx } from 'clsx'
import { extendTailwindMerge } from 'tailwind-merge'

const customTwMerge = extendTailwindMerge({
  extend: {
    theme: {
      radius: ['control', 'popover', 'container', 'feature'],
      shadow: ['surface-sm', 'surface-md', 'surface-lg', 'raised', 'overlay'],
    },
  },
})

export function cn(...inputs: ClassValue[]) {
  return customTwMerge(clsx(inputs))
}
