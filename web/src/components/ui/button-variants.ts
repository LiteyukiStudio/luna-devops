import { cva } from 'class-variance-authority'

/**
 * Shared Kumo UI primary emphasis surface tokens (`@cloudflare/kumo` button.tsx).
 * Reused by `buttonVariants` (`variant: "default"`) and composite hit-area wrappers
 * (such as mobile `AIAssistantComposer`'s 44px touch button housing a 28px visual circle).
 */
const kumoPrimaryEmphasisSurface
  = 'kumo-btn-emphasis kumo-btn-primary border border-(--kumo-button-emphasis-ring) bg-(--kumo-button-emphasis-bg) bg-linear-to-b from-(--kumo-button-emphasis-gradient-start) to-(--kumo-button-emphasis-gradient-end) bg-origin-border text-primary-foreground shadow-[inset_0_1px_0_0_var(--kumo-button-emphasis-bg),0_1px_2px_0_var(--kumo-button-shadow-drop)]'

const kumoPrimaryGroupVisualClassName
  = `${kumoPrimaryEmphasisSurface} transition-[color,background-color,border-color,box-shadow,--tw-gradient-from] duration-fast group-hover:from-(--kumo-button-emphasis-bg) group-active:from-(--kumo-button-emphasis-gradient-end) group-active:shadow-[inset_0_1px_1px_0_oklch(0%_0_0/0.14)]`

const buttonVariants = cva(
  'inline-flex shrink-0 cursor-pointer items-center justify-center gap-1.5 rounded-control text-sm leading-5 font-medium whitespace-nowrap select-none transition-[color,background-color,border-color,box-shadow,--tw-gradient-from] duration-fast outline-none focus-visible:ring-2 focus-visible:ring-ring/60 disabled:pointer-events-none disabled:opacity-50 [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*=size-])]:size-4',
  {
    defaultVariants: {
      size: 'default',
      variant: 'default',
    },
    variants: {
      size: {
        default: 'h-9 px-3.5 py-2',
        icon: 'size-9',
        lg: 'h-10 gap-2 px-5',
        sm: 'h-8 px-3',
      },
      variant: {
        default:
          `${kumoPrimaryEmphasisSurface} hover:from-(--kumo-button-emphasis-bg) active:from-(--kumo-button-emphasis-gradient-end) active:shadow-[inset_0_1px_1px_0_oklch(0%_0_0/0.14)]`,
        destructive:
          'kumo-btn-emphasis kumo-btn-destructive border border-(--kumo-button-emphasis-ring) bg-(--kumo-button-emphasis-bg) bg-linear-to-b from-(--kumo-button-emphasis-gradient-start) to-(--kumo-button-emphasis-gradient-end) bg-origin-border text-white shadow-[inset_0_1px_0_0_var(--kumo-button-emphasis-bg),0_1px_2px_0_var(--kumo-button-shadow-drop)] hover:from-(--kumo-button-emphasis-bg) active:from-(--kumo-button-emphasis-gradient-end) active:shadow-[inset_0_1px_1px_0_oklch(0%_0_0/0.16)] focus-visible:ring-danger/35',
        ghost:
          'shadow-none hover:bg-muted/80 hover:text-foreground active:bg-muted data-[state=open]:bg-muted data-[state=open]:text-foreground',
        link:
          'text-primary-text shadow-none underline-offset-4 hover:underline',
        outline:
          'border border-(--kumo-button-line) bg-surface text-foreground shadow-[0_1px_2px_0_var(--kumo-button-shadow-drop)] hover:border-(--kumo-button-line-hover) hover:bg-muted/70 active:bg-muted data-[state=open]:border-(--kumo-button-line-hover) data-[state=open]:bg-muted/60 disabled:bg-surface/60 disabled:text-muted-foreground',
        secondary:
          'border border-primary-border/75 bg-primary-subtle text-primary-text shadow-[inset_0_1px_0_0_oklch(100%_0_0/0.35),0_1px_2px_0_var(--kumo-button-shadow-drop)] hover:border-primary-border hover:bg-primary-subtle-hover active:bg-primary-subtle-active dark:shadow-[inset_0_1px_0_0_oklch(100%_0_0/0.06),0_1px_2px_0_var(--kumo-button-shadow-drop)]',
      },
    },
  },
)

export { buttonVariants, kumoPrimaryGroupVisualClassName }
