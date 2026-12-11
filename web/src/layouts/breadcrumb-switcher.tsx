import type { ComponentProps, ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Command as CommandPrimitive } from 'cmdk'
import { Check, ChevronsUpDown, RotateCw, SearchIcon } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router-dom'
import { api } from '@/api'
import { ApplicationIcon } from '@/components/common/application-icon-picker'
import { Button } from '@/components/ui/button'
import { Command, CommandEmpty, CommandGroup, CommandItem, CommandList } from '@/components/ui/command'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'
import { buildApplicationSwitchPath, buildProjectSwitchPath } from './breadcrumb-switcher-utils'

export interface BreadcrumbSwitchOption {
  description?: string
  icon?: ReactNode
  id: string
  label: string
  to: string
}

interface BreadcrumbResourceSwitcherProps {
  currentId: string
  emptyText: string
  error?: boolean
  footerLink?: { label: string, to: string }
  items: readonly BreadcrumbSwitchOption[]
  label: string
  loading?: boolean
  open?: boolean
  searchPlaceholder: string
  trigger: ReactNode
  onNavigate?: () => void
  onOpenChange?: (open: boolean) => void
  onRetry?: () => void
}

/**
 * 顶栏面包屑通用资源切换浮层（Popover + Command 可搜索列表）。
 * 供项目空间切换与应用切换共用，支持键盘上下选择、回车导航、Escape 关闭、失败重试与底部“查看全部”入口。
 */
export function BreadcrumbResourceSwitcher({
  currentId,
  emptyText,
  error = false,
  footerLink,
  items,
  label,
  loading = false,
  open: controlledOpen,
  searchPlaceholder,
  trigger,
  onNavigate,
  onOpenChange,
  onRetry,
}: BreadcrumbResourceSwitcherProps) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [uncontrolledOpen, setUncontrolledOpen] = useState(false)
  const open = controlledOpen ?? uncontrolledOpen

  const setOpen = (nextOpen: boolean) => {
    if (controlledOpen === undefined)
      setUncontrolledOpen(nextOpen)
    onOpenChange?.(nextOpen)
  }

  return (
    <Popover modal open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>{trigger}</PopoverTrigger>
      <PopoverContent
        align="start"
        aria-label={label}
        className="w-64 overflow-hidden p-0"
        data-slot="breadcrumb-switcher-popover"
        sideOffset={6}
        onOpenAutoFocus={(event) => {
          const input = (event.currentTarget as HTMLElement | null)?.querySelector<HTMLElement>('[data-slot="breadcrumb-switcher-input"]')
          if (input) {
            event.preventDefault()
            input.focus()
          }
        }}
      >
        <Command label={label}>
          <div className="flex h-9 items-center gap-2 border-b border-border px-2.5">
            <SearchIcon aria-hidden="true" className="size-3.5 shrink-0 text-muted-foreground" />
            <CommandPrimitive.Input
              className="flex h-full w-full bg-transparent text-xs outline-none placeholder:text-muted-foreground"
              data-slot="breadcrumb-switcher-input"
              placeholder={searchPlaceholder}
            />
          </div>
          <CommandList className="max-h-72">
            {loading && items.length === 0
              ? (
                  <div className="grid gap-1.5 p-2" role="status">
                    <span className="sr-only">{t('common.loading')}</span>
                    <Skeleton className="h-7 w-full rounded-control" />
                    <Skeleton className="h-7 w-full rounded-control" />
                    <Skeleton className="h-7 w-4/5 rounded-control" />
                  </div>
                )
              : error && items.length === 0
                ? (
                    <div className="grid justify-items-center gap-2 px-3 py-5 text-center" role="alert">
                      <p className="text-xs text-muted-foreground">{t('errors.request.failed')}</p>
                      {onRetry && (
                        <Button className="h-7 text-xs" size="sm" type="button" variant="outline" onClick={onRetry}>
                          <RotateCw aria-hidden="true" className="size-3" />
                          {t('common.retry')}
                        </Button>
                      )}
                    </div>
                  )
                : (
                    <>
                      <CommandEmpty className="py-6 text-xs">{emptyText}</CommandEmpty>
                      <CommandGroup>
                        {items.map(item => (
                          <CommandItem
                            key={item.id}
                            className="gap-2 px-2 py-1.5"
                            value={`${item.label} ${item.description ?? ''} ${item.id}`}
                            onSelect={() => {
                              setOpen(false)
                              if (item.id !== currentId) {
                                void navigate(item.to)
                                onNavigate?.()
                              }
                            }}
                          >
                            {item.icon}
                            <div className="grid min-w-0 flex-1">
                              <span className="truncate text-xs font-medium text-foreground">{item.label}</span>
                              {item.description && (
                                <span className="truncate font-mono text-[11px] text-muted-foreground">{item.description}</span>
                              )}
                            </div>
                            {item.id === currentId && <Check aria-hidden="true" className="ml-auto size-3.5 shrink-0 text-foreground" />}
                          </CommandItem>
                        ))}
                      </CommandGroup>
                    </>
                  )}
          </CommandList>
        </Command>
        {/* 置于 Command 之外，避免 cmdk 拦截底部 Link 的 Enter 键事件 */}
        {footerLink && (
          <div className="border-t border-border p-1">
            <Link
              className="flex w-full items-center rounded-control px-2 py-1.5 text-xs text-muted-foreground transition-colors hover:bg-muted/70 hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              to={footerLink.to}
              onClick={() => {
                setOpen(false)
                onNavigate?.()
              }}
            >
              {footerLink.label}
            </Link>
          </div>
        )}
      </PopoverContent>
    </Popover>
  )
}

function SwitcherTriggerButton({
  ariaLabel,
  className,
  headingLabel,
  mode,
  ...props
}: Omit<ComponentProps<'button'>, 'children'> & {
  ariaLabel: string
  headingLabel?: string
  mode: 'ancestor' | 'heading'
}) {
  if (mode === 'heading') {
    return (
      <button
        {...props}
        aria-label={headingLabel ? `${headingLabel} · ${ariaLabel}` : ariaLabel}
        className={cn(
          'inline-flex max-w-full min-w-0 items-center gap-1 rounded-control px-1.5 py-1 text-left text-base font-medium text-foreground outline-none transition-colors duration-fast hover:bg-muted/70 focus-visible:ring-2 focus-visible:ring-ring data-[state=open]:bg-muted/70',
          className,
        )}
        data-slot="breadcrumb-heading-switcher"
        title={ariaLabel}
        type="button"
      >
        <span className="min-w-0 truncate">{headingLabel}</span>
        <ChevronsUpDown aria-hidden="true" className="size-3.5 shrink-0 text-muted-foreground" />
      </button>
    )
  }

  return (
    <button
      {...props}
      aria-label={ariaLabel}
      className={cn(
        'inline-flex size-6 shrink-0 items-center justify-center rounded-control text-muted-foreground outline-none transition-colors duration-fast hover:bg-muted/70 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring data-[state=open]:bg-muted/70 data-[state=open]:text-foreground',
        className,
      )}
      data-slot="breadcrumb-ancestor-switcher"
      title={ariaLabel}
      type="button"
    >
      <ChevronsUpDown aria-hidden="true" className="size-3.5" />
    </button>
  )
}

export function ProjectBreadcrumbSwitcher({
  currentProject,
  currentProjectId,
  currentSearch,
  error = false,
  headingLabel,
  isProjectWorkspaceRoute,
  loading = false,
  mode,
  onNavigate,
  onRetry,
  projects,
}: {
  currentProject?: { id: string, name: string, slug?: string }
  currentProjectId: string
  currentSearch: string
  error?: boolean
  headingLabel?: string
  isProjectWorkspaceRoute: boolean
  loading?: boolean
  mode: 'ancestor' | 'heading'
  onNavigate?: () => void
  onRetry?: () => void
  projects: readonly { id: string, name: string, slug?: string }[]
}) {
  const { t } = useTranslation()
  const items = useMemo<BreadcrumbSwitchOption[]>(() => {
    const merged = !error && !loading && currentProject && !projects.some(item => item.id === currentProject.id)
      ? [currentProject, ...projects]
      : projects
    return merged.map(item => ({
      description: item.slug,
      icon: (
        <span aria-hidden="true" className="grid size-5 shrink-0 place-items-center rounded-control bg-muted text-[11px] font-semibold text-foreground">
          {item.name.slice(0, 1).toUpperCase()}
        </span>
      ),
      id: item.id,
      label: item.name,
      to: buildProjectSwitchPath(item.id, currentSearch, isProjectWorkspaceRoute),
    }))
  }, [currentProject, currentSearch, error, isProjectWorkspaceRoute, loading, projects])

  const switcher = (
    <BreadcrumbResourceSwitcher
      currentId={currentProjectId}
      emptyText={t('nav.commandPalette.empty')}
      error={error}
      footerLink={{ label: t('nav.allProjectSpaces'), to: '/projects' }}
      items={items}
      label={t('nav.switchProject')}
      loading={loading}
      searchPlaceholder={t('nav.searchProjects')}
      trigger={<SwitcherTriggerButton ariaLabel={t('nav.switchProject')} headingLabel={headingLabel} mode={mode} />}
      onNavigate={onNavigate}
      onRetry={onRetry}
    />
  )

  if (mode === 'heading') {
    return (
      <h1 className="flex min-w-0 max-w-full items-center text-base font-medium text-foreground">
        {switcher}
      </h1>
    )
  }

  return switcher
}

export function ApplicationBreadcrumbSwitcher({
  currentApplication,
  currentApplicationId,
  currentSearch,
  headingLabel,
  isEditorRoute,
  mode,
  projectId,
}: {
  currentApplication?: { id: string, identifier?: string, icon?: string, name: string }
  currentApplicationId: string
  currentSearch: string
  headingLabel?: string
  isEditorRoute: boolean
  mode: 'ancestor' | 'heading'
  projectId: string
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const applications = useQuery({
    queryKey: ['applications', projectId],
    queryFn: () => api.listApplications(projectId),
    enabled: Boolean(projectId && open),
    staleTime: 30_000,
  })

  const items = useMemo<BreadcrumbSwitchOption[]>(() => {
    const fetched = applications.data ?? []
    const merged = !applications.isError && !applications.isPending && currentApplication && !fetched.some(app => app.id === currentApplication.id)
      ? [currentApplication, ...fetched]
      : fetched
    return merged.map(app => ({
      description: app.identifier,
      icon: (
        <span aria-hidden="true" className="inline-flex size-5 shrink-0 items-center justify-center text-muted-foreground [&>svg]:size-3.5">
          <ApplicationIcon name={app.icon} />
        </span>
      ),
      id: app.id,
      label: app.name,
      to: buildApplicationSwitchPath(projectId, app.id, currentSearch, isEditorRoute),
    }))
  }, [applications.data, applications.isError, applications.isPending, currentApplication, currentSearch, isEditorRoute, projectId])

  const switcher = (
    <BreadcrumbResourceSwitcher
      currentId={currentApplicationId}
      emptyText={t('nav.commandPalette.empty')}
      error={applications.isError}
      footerLink={{ label: t('nav.allApplications'), to: `/projects/${projectId}?tab=apps` }}
      items={items}
      label={t('nav.switchApplication')}
      loading={applications.isPending}
      open={open}
      searchPlaceholder={t('nav.searchApplications')}
      trigger={<SwitcherTriggerButton ariaLabel={t('nav.switchApplication')} headingLabel={headingLabel} mode={mode} />}
      onOpenChange={setOpen}
      onRetry={() => void applications.refetch()}
    />
  )

  if (mode === 'heading') {
    return (
      <h1 className="flex min-w-0 max-w-full items-center text-base font-medium text-foreground">
        {switcher}
      </h1>
    )
  }

  return switcher
}
