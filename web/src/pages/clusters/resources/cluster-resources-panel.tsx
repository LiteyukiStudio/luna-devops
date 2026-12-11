import type { ClusterResource, ClusterResourceEvent, CurrentUser, RuntimeCluster } from '@/api'
import { ChevronDown, ChevronRight, FileCode2, MoreHorizontal, ScrollText, SquareTerminal, Trash2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CopyableHoverText } from '@/components/common/copyable-hover-text'
import { DataList } from '@/components/common/data-list'
import { EmptyState } from '@/components/common/empty-state'
import { ErrorState } from '@/components/common/error-state'
import { DataListSkeleton } from '@/components/common/loading-states'
import { StatusValueBadge } from '@/components/common/status-badge'
import { formatSmartDateTime } from '@/components/common/time-format'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { isPlatformAdmin } from '@/lib/roles'
import { canDeleteClusterResource } from './cluster-resource-utils'

export interface ClusterResourcePagination {
  page: number
  pageSize: number
  total: number
  totalPages: number
  pageInfoLabel: string
  pageSizeOptions: number[]
  onPageChange: (page: number) => void
  onPageSizeChange: (pageSize: number) => void
}

type ClusterResourceRow = ClusterResource & {
  depth?: number
  hasChildren?: boolean
  parentId?: string
}
export function ClusterResourcesPanel({ clusterOptionsError, clusterOptionsLoading = false, error, items, loading, pagination, selectedCluster, selectedResourceKeys, tab, user, onDeleteResource, onOpenConsole, onOpenEvents, onOpenYAML, onSelectionChange }: {
  clusterOptionsError?: {
    onRetry: () => void
    retrying: boolean
  }
  clusterOptionsLoading?: boolean
  error?: {
    description?: string
    onRetry?: () => void
    retrying?: boolean
    title: string
  }
  items: ClusterResource[]
  loading: boolean
  pagination?: ClusterResourcePagination
  selectedCluster?: RuntimeCluster
  selectedResourceKeys: string[]
  tab: string
  user?: CurrentUser
  onDeleteResource: (resource: ClusterResource) => void
  onOpenConsole: (resource: ClusterResource) => void
  onOpenEvents: (resource: ClusterResource) => void
  onOpenYAML: (resource: ClusterResource) => void
  onSelectionChange: (keys: string[]) => void
}) {
  const { t } = useTranslation()
  const [expandedResourceKeys, setExpandedResourceKeys] = useState<string[]>([])
  const expandableResourceKeySet = useMemo(
    () => new Set(tab === 'workloads' ? items.filter(item => (item.children?.length ?? 0) > 0).map(item => item.id) : []),
    [items, tab],
  )
  const expandedResourceKeySet = useMemo(
    () => new Set(expandedResourceKeys.filter(key => expandableResourceKeySet.has(key))),
    [expandableResourceKeySet, expandedResourceKeys],
  )
  const rowItems = useMemo<ClusterResourceRow[]>(() => {
    if (tab !== 'workloads')
      return items
    return items.flatMap((item) => {
      const children = item.children ?? []
      const parent: ClusterResourceRow = { ...item, hasChildren: children.length > 0 }
      if (!expandedResourceKeySet.has(item.id))
        return [parent]
      return [
        parent,
        ...children.map(child => ({ ...child, depth: 1, parentId: item.id })),
      ]
    })
  }, [expandedResourceKeySet, items, tab])
  const itemKeys = new Set(rowItems.map(item => item.id))
  const visibleSelectedResourceKeys = selectedResourceKeys.filter(key => itemKeys.has(key))
  const selectedResources = rowItems.filter(item => visibleSelectedResourceKeys.includes(item.id) && canDeleteClusterResource(user, item) && !item.parentId)
  const canOpenWebConsole = (item: ClusterResourceRow) => {
    return tab === 'workloads' && isPlatformAdmin(user?.role) && item.kind.toLowerCase() === 'pod' && Boolean(item.namespace && item.name)
  }
  const toggleResourceExpansion = (resource: ClusterResourceRow) => {
    setExpandedResourceKeys((keys) => {
      const validKeys = keys.filter(key => expandableResourceKeySet.has(key))
      if (validKeys.includes(resource.id))
        return validKeys.filter(key => key !== resource.id)
      return [...validKeys, resource.id]
    })
  }
  if (clusterOptionsLoading) {
    return <DataListSkeleton columns={6} />
  }
  if (clusterOptionsError) {
    return (
      <ErrorState
        description={t('clustersPage.clustersLoadFailedDescription')}
        retrying={clusterOptionsError.retrying}
        title={t('clustersPage.clustersLoadFailedTitle')}
        onRetry={clusterOptionsError.onRetry}
      />
    )
  }
  if (!selectedCluster) {
    return (
      <EmptyState
        title={t('clustersPage.noResourceClusterTitle')}
        description={t('clustersPage.noResourceClusterDescription')}
      />
    )
  }
  return (
    <DataList
      columns={[
        {
          key: 'kind',
          header: t('clustersPage.resourceKind'),
          className: 'w-32 whitespace-nowrap',
          render: item => (
            <span className={item.parentId ? 'block pl-5 text-muted-foreground' : undefined}>
              {item.kind}
            </span>
          ),
        },
        {
          key: 'name',
          header: t('common.name'),
          className: 'min-w-56 whitespace-nowrap',
          render: item => (
            <div className="flex min-w-0 items-center gap-2">
              {tab === 'workloads' && !item.parentId && (
                item.hasChildren
                  ? (
                      <button
                        aria-label={expandedResourceKeySet.has(item.id) ? t('clustersPage.collapseWorkloadPods') : t('clustersPage.expandWorkloadPods')}
                        className="inline-flex size-6 shrink-0 items-center justify-center rounded-md text-muted-foreground transition hover:bg-muted hover:text-foreground"
                        type="button"
                        onClick={() => toggleResourceExpansion(item)}
                      >
                        {expandedResourceKeySet.has(item.id) ? <ChevronDown className="size-4" /> : <ChevronRight className="size-4" />}
                      </button>
                    )
                  : <span className="size-6 shrink-0" />
              )}
              {tab === 'workloads' && item.parentId && (
                <span className="ml-8 flex h-6 w-9 shrink-0 items-center border-l border-border">
                  <span className="h-px w-full border-t border-border" />
                </span>
              )}
              <TruncatedResourceText className={`${item.parentId ? 'max-w-64 text-muted-foreground' : 'max-w-72'} font-mono text-sm`} value={clusterResourceName(item, tab === 'namespaces')} />
            </div>
          ),
        },
        ...(tab === 'namespaces'
          ? []
          : [{ key: 'namespace', header: t('deploymentsPage.namespace'), className: 'w-44 whitespace-nowrap', render: (item: ClusterResource) => <TruncatedResourceText className="max-w-44 font-mono text-sm" value={item.namespace || '-'} /> }]),
        { key: 'status', header: t('common.status'), className: 'w-28 whitespace-nowrap', render: item => <StatusValueBadge value={normalizeClusterResourceStatus(item.status)} /> },
        { key: 'updatedAt', header: t('clustersPage.resourceUpdatedAt'), className: 'w-32 whitespace-nowrap', render: item => formatSmartDateTime(item.updatedAt || item.createdAt, t) },
        { key: 'owner', header: t('clustersPage.resourceOwner'), className: 'min-w-56', render: item => <TruncatedResourceText className="max-w-72 text-sm" value={clusterResourceOwner(item)} /> },
        { key: 'summary', header: t('clustersPage.resourceSummary'), className: 'min-w-64', render: item => <TruncatedResourceText className="max-w-80 text-sm text-muted-foreground" value={item.summary || '-'} /> },
        {
          key: 'actions',
          header: t('common.actions'),
          className: 'whitespace-nowrap text-right',
          mobileActions: 'inline',
          sticky: 'right',
          render: item => (
            <div className="flex justify-end gap-1">
              <Button size="sm" variant="ghost" onClick={() => onOpenYAML(item)}>
                <FileCode2 className="size-4" />
                {t('clustersPage.viewYaml')}
              </Button>
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button aria-label={t('clustersPage.resourceActions', { name: item.name })} size="icon" variant="ghost">
                    <MoreHorizontal className="size-4" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end">
                  <DropdownMenuItem onSelect={() => onOpenEvents(item)}>
                    <ScrollText className="size-4" />
                    {t('clustersPage.viewEvents')}
                  </DropdownMenuItem>
                  {canOpenWebConsole(item) && (
                    <DropdownMenuItem onSelect={() => onOpenConsole(item)}>
                      <SquareTerminal className="size-4" />
                      {t('clustersPage.webConsole')}
                    </DropdownMenuItem>
                  )}
                  {canDeleteClusterResource(user, item) && (
                    <>
                      <DropdownMenuSeparator />
                      <DropdownMenuItem variant="destructive" onSelect={() => onDeleteResource(item)}>
                        <Trash2 className="size-4" />
                        {t('common.delete')}
                      </DropdownMenuItem>
                    </>
                  )}
                </DropdownMenuContent>
              </DropdownMenu>
            </div>
          ),
        },
      ]}
      emptyDescription={t('clustersPage.resourceEmptyDescription')}
      emptyTitle={t(`clustersPage.${tab}EmptyTitle`)}
      error={error}
      items={rowItems}
      loading={loading && !error}
      pagination={pagination}
      rowKey={item => item.id}
      selection={{
        isRowSelectable: item => canDeleteClusterResource(user, item) && !item.parentId,
        selectAllLabel: t('clustersPage.selectAllResources'),
        selectedKeys: visibleSelectedResourceKeys,
        selectedLabel: t('clustersPage.selectedResources', { count: selectedResources.length }),
        selectRowLabel: item => t('clustersPage.selectResource', { name: clusterResourceDisplayName(item) }),
        onSelectionChange,
      }}
    />
  )
}

function TruncatedResourceText({ className = 'max-w-56', value }: { className?: string, value: string }) {
  const content = value || '-'
  return (
    <span className={`block min-w-0 ${className}`}>
      <CopyableHoverText
        display={content}
        value={content === '-' ? undefined : content}
      />
    </span>
  )
}

function clusterResourceDisplayName(item: ClusterResource) {
  if (item.namespace?.trim())
    return `${item.namespace}/${item.name}`
  return item.name
}

function clusterResourceName(item: ClusterResource, includeNamespace: boolean) {
  if (includeNamespace)
    return clusterResourceDisplayName(item)
  return item.name
}

export function ClusterResourceEventsList({ error, events, loading }: {
  error?: {
    onRetry: () => void
    retrying: boolean
  }
  events: ClusterResourceEvent[]
  loading: boolean
}) {
  const { t } = useTranslation()
  if (loading)
    return <DataListSkeleton columns={3} rows={4} />
  if (error) {
    return (
      <ErrorState
        description={t('clustersPage.resourceLoadFailedDescription')}
        retrying={error.retrying}
        title={t('clustersPage.resourceLoadFailedTitle')}
        onRetry={error.onRetry}
      />
    )
  }
  if (events.length === 0) {
    return (
      <EmptyState
        title={t('clustersPage.resourceEventsEmptyTitle')}
        description={t('clustersPage.resourceEventsEmptyDescription')}
      />
    )
  }
  return (
    <div className="grid gap-3">
      {events.map(event => (
        <div key={event.id} className="rounded-container border border-border bg-surface-subtle p-3">
          <div className="flex flex-wrap items-center gap-2">
            <StatusValueBadge value={event.type || 'normal'} />
            <span className="font-medium text-foreground">{event.reason || t('common.none')}</span>
            <span className="text-xs text-muted-foreground">{formatSmartDateTime(event.lastSeen, t)}</span>
            {event.count > 1 && <span className="text-xs text-muted-foreground">{t('clustersPage.resourceEventCount', { count: event.count })}</span>}
          </div>
          <p className="mt-2 break-words text-sm text-foreground">{event.message || '-'}</p>
          <div className="mt-2 text-xs text-muted-foreground">
            {event.source || t('common.none')}
          </div>
        </div>
      ))}
    </div>
  )
}

function clusterResourceOwner(item: ClusterResource) {
  const project = item.projectName?.trim() || item.projectId?.trim()
  const application = item.applicationName?.trim() || item.applicationId?.trim()
  const deploymentTarget = item.deploymentTargetName?.trim() || item.deploymentTargetId?.trim()
  return [project, application, deploymentTarget].filter(Boolean).join(' / ') || '-'
}

function normalizeClusterResourceStatus(status: string) {
  const value = status.toLowerCase()
  if (value === 'running' || value === 'ready' || value === 'active' || value === 'bound')
    return 'ready'
  if (value === 'failed' || value === 'pending')
    return value
  return status || 'unknown'
}
