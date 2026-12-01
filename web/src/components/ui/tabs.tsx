import type { ComponentProps, Ref } from 'react'
import { Tabs as TabsPrimitive } from 'radix-ui'
import { useCallback, useLayoutEffect, useRef } from 'react'

import { cn } from '@/lib/utils'

type TabsListVariant = 'segmented' | 'underline'

function mergeRefs<T>(...refs: Array<Ref<T> | undefined>) {
  return (node: T | null) => {
    for (const ref of refs) {
      if (!ref)
        continue
      if (typeof ref === 'function')
        ref(node)
      else
        ref.current = node
    }
  }
}

function preferredScrollBehavior(): ScrollBehavior {
  if (typeof window !== 'undefined' && typeof window.matchMedia === 'function' && window.matchMedia('(prefers-reduced-motion: reduce)').matches)
    return 'auto'
  return 'smooth'
}

function Tabs({ className, ...props }: ComponentProps<typeof TabsPrimitive.Root>) {
  return <TabsPrimitive.Root className={cn('flex w-full min-w-0 max-w-full flex-col gap-4', className)} data-slot="tabs" {...props} />
}

function TabsList({
  children,
  className,
  ref,
  variant = 'underline',
  ...props
}: ComponentProps<typeof TabsPrimitive.List> & {
  variant?: TabsListVariant
}) {
  const listRef = useRef<HTMLDivElement | null>(null)
  const indicatorRef = useRef<HTMLSpanElement | null>(null)
  const previousActiveRef = useRef<HTMLElement | null>(null)
  const hasMeasuredRef = useRef(false)

  const measure = useCallback((shouldScrollActiveIntoView = false) => {
    const listEl = listRef.current
    const indicatorEl = indicatorRef.current
    if (!listEl || !indicatorEl)
      return

    const activeEl = listEl.querySelector<HTMLElement>('[role="tab"][data-state="active"]')
    if (!activeEl || activeEl.offsetWidth <= 0) {
      previousActiveRef.current = null
      hasMeasuredRef.current = false
      delete listEl.dataset.indicatorReady
      indicatorEl.dataset.ready = 'false'
      indicatorEl.dataset.animated = 'false'
      return
    }

    const left = activeEl.offsetLeft
    const width = activeEl.offsetWidth
    const activeChanged = previousActiveRef.current !== null && previousActiveRef.current !== activeEl
    const animated = hasMeasuredRef.current && activeChanged

    hasMeasuredRef.current = true
    if (shouldScrollActiveIntoView && activeChanged && typeof activeEl.scrollIntoView === 'function')
      activeEl.scrollIntoView({ behavior: preferredScrollBehavior(), block: 'nearest', inline: 'nearest' })

    previousActiveRef.current = activeEl
    listEl.dataset.indicatorReady = 'true'
    indicatorEl.dataset.ready = 'true'
    indicatorEl.dataset.animated = animated ? 'true' : 'false'
    indicatorEl.style.transform = `translateX(${left}px)`
    indicatorEl.style.width = `${width}px`
  }, [])

  useLayoutEffect(() => {
    const listEl = listRef.current
    if (!listEl)
      return

    let cancelled = false
    let resizeObserver: ResizeObserver | undefined

    const observeTriggers = () => {
      if (!resizeObserver)
        return
      resizeObserver.disconnect()
      resizeObserver.observe(listEl)
      for (const trigger of listEl.querySelectorAll<HTMLElement>('[role="tab"]'))
        resizeObserver.observe(trigger)
    }

    if (typeof ResizeObserver !== 'undefined') {
      resizeObserver = new ResizeObserver(() => {
        if (!cancelled)
          measure(false)
      })
      observeTriggers()
    }

    measure(false)

    const mutationObserver = new MutationObserver((records) => {
      if (cancelled)
        return
      if (records.some(record => record.type === 'childList'))
        observeTriggers()
      measure(true)
    })
    mutationObserver.observe(listEl, {
      attributeFilter: ['data-state'],
      attributes: true,
      childList: true,
      subtree: true,
    })

    void document.fonts?.ready?.then(() => {
      if (!cancelled)
        measure(false)
    })

    return () => {
      cancelled = true
      mutationObserver.disconnect()
      resizeObserver?.disconnect()
    }
  }, [measure])

  return (
    <TabsPrimitive.List
      ref={mergeRefs(listRef, ref)}
      className={cn(
        'group/tabs-list relative inline-flex w-fit items-center justify-start text-muted-foreground',
        variant === 'segmented'
          ? 'h-8.5 gap-0.5 rounded-control bg-surface-inset p-0.5'
          : 'h-9 items-end border-b border-(--kumo-button-line) bg-transparent',
        className,
      )}
      data-slot="tabs-list"
      data-variant={variant}
      {...props}
    >
      <span
        ref={indicatorRef}
        aria-hidden="true"
        className={cn(
          'pointer-events-none absolute left-0 z-0 opacity-0 data-[ready=true]:opacity-100',
          'data-[animated=true]:transition-[transform,width] data-[animated=true]:duration-200 data-[animated=true]:ease-[cubic-bezier(0.22,1,0.36,1)] motion-reduce:transition-none',
          variant === 'segmented'
            ? 'top-0.5 bottom-0.5 rounded-[calc(var(--radius-control)-2px)] bg-surface-raised shadow-[0_1px_2px_0_var(--kumo-button-shadow-drop)] ring-1 ring-(--kumo-button-line)'
            : 'bottom-0 h-0.5 rounded-full bg-foreground',
        )}
        data-animated="false"
        data-ready="false"
        data-slot="tabs-indicator"
      />
      {children}
    </TabsPrimitive.List>
  )
}

function TabsTrigger({ className, ...props }: ComponentProps<typeof TabsPrimitive.Trigger>) {
  return (
    <TabsPrimitive.Trigger
      className={cn(
        'relative z-[1] inline-flex items-center justify-center gap-2 whitespace-nowrap text-[13px] font-medium transition-colors duration-150 outline-none hover:text-foreground disabled:pointer-events-none disabled:opacity-50 focus-visible:ring-2 focus-visible:ring-ring/40 focus-visible:ring-inset',
        'group-data-[variant=underline]/tabs-list:h-9 group-data-[variant=underline]/tabs-list:rounded-none group-data-[variant=underline]/tabs-list:border-b-2 group-data-[variant=underline]/tabs-list:border-transparent group-data-[variant=underline]/tabs-list:px-3 group-data-[variant=underline]/tabs-list:data-[state=active]:border-foreground group-data-[variant=underline]/tabs-list:data-[state=active]:text-foreground group-data-[indicator-ready=true]/tabs-list:group-data-[variant=underline]/tabs-list:data-[state=active]:border-transparent',
        'group-data-[variant=segmented]/tabs-list:h-full group-data-[variant=segmented]/tabs-list:rounded-[calc(var(--radius-control)-2px)] group-data-[variant=segmented]/tabs-list:border-0 group-data-[variant=segmented]/tabs-list:px-2.5 group-data-[variant=segmented]/tabs-list:data-[state=active]:bg-surface-raised group-data-[variant=segmented]/tabs-list:data-[state=active]:text-foreground group-data-[variant=segmented]/tabs-list:data-[state=active]:shadow-[0_1px_2px_0_var(--kumo-button-shadow-drop)] group-data-[indicator-ready=true]/tabs-list:group-data-[variant=segmented]/tabs-list:data-[state=active]:bg-transparent group-data-[indicator-ready=true]/tabs-list:group-data-[variant=segmented]/tabs-list:data-[state=active]:shadow-none',
        className,
      )}
      data-slot="tabs-trigger"
      {...props}
    />
  )
}

function TabsContent({ className, ...props }: ComponentProps<typeof TabsPrimitive.Content>) {
  return <TabsPrimitive.Content className={cn('w-full min-w-0 max-w-full outline-none', className)} data-slot="tabs-content" {...props} />
}

export { Tabs, TabsContent, TabsList, TabsTrigger }
