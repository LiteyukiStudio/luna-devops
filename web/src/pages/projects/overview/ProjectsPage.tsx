import type { Project } from '@/api'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import i18next from 'i18next'
import { ArrowDownWideNarrow, ArrowUpNarrowWide, FolderKanban, MoreHorizontal, Pencil, Plus, Save, SearchX, Trash2 } from 'lucide-react'
import { useDeferredValue, useState } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { toast } from 'sonner'
import { z } from 'zod'
import { api } from '@/api'
import { useSession } from '@/app/session-context'
import { ConfirmDialog } from '@/components/common/confirm-dialog'
import { DataList } from '@/components/common/data-list'

import { FormField as Field } from '@/components/common/form-field'
import { PageChromeTools } from '@/components/common/page-chrome'
import { PageShell } from '@/components/common/page-shell'
import { ProgressiveSection } from '@/components/common/progressive-section'
import { ResourceDeletionStatus } from '@/components/common/resource-deletion-status'
import { ResultVisibilitySelect } from '@/components/common/result-visibility-select'
import { formatSmartDateTime } from '@/components/common/time-format'
import { Button } from '@/components/ui/button'
import { buttonVariants } from '@/components/ui/button-variants'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { PROJECT_IDENTIFIER_MAX_LENGTH, PROJECT_IDENTIFIER_MIN_LENGTH } from '@/lib/identifier-limits'
import { isPlatformAdmin } from '@/lib/roles'
import { usePaginationSearchParams } from '@/lib/use-pagination-search-params'
import { useResultVisibility } from '@/lib/use-result-visibility'
import { cn } from '@/lib/utils'

const schema = z.object({
  // 校验文案在校验时按当前语言求值，切换语言后新的错误提示随之生效。
  name: z.string().min(1, { error: () => i18next.t('projectSpaces.nameRequired') }),
  identifier: z.string()
    .min(PROJECT_IDENTIFIER_MIN_LENGTH, { error: () => i18next.t('projectSpaces.identifierLength', { min: PROJECT_IDENTIFIER_MIN_LENGTH, max: PROJECT_IDENTIFIER_MAX_LENGTH }) })
    .max(PROJECT_IDENTIFIER_MAX_LENGTH, { error: () => i18next.t('projectSpaces.identifierLength', { min: PROJECT_IDENTIFIER_MIN_LENGTH, max: PROJECT_IDENTIFIER_MAX_LENGTH }) })
    .regex(/^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?$/, { error: () => i18next.t('common.identifierFormat') }),
  description: z.string().optional(),
  maxConcurrentBuilds: z.number().int().min(1, { error: () => i18next.t('projectSpaces.maxConcurrentBuildsMin') }),
  webConsoleEnabled: z.boolean(),
})

type ProjectForm = z.infer<typeof schema>

const PAGE_SIZE_OPTIONS = [10, 20, 50, 100]
const PROJECT_SORT_OPTIONS = ['lastUsed', 'useCount', 'createdAt', 'updatedAt', 'name'] as const

type ProjectSortBy = typeof PROJECT_SORT_OPTIONS[number]
type ProjectSortOrder = 'asc' | 'desc'

export function ProjectsPage() {
  const { t } = useTranslation()
  const { user } = useSession()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [editingProject, setEditingProject] = useState<Project | null>(null)
  const [projectToDelete, setProjectToDelete] = useState<Project | null>(null)
  const [deleteConfirmation, setDeleteConfirmation] = useState('')
  const [dialogOpen, setDialogOpen] = useState(false)
  // 命令面板等入口通过 ?create=1 直接打开新建对话框；关闭或创建成功后移除该参数。
  const [searchParams, setSearchParams] = useSearchParams()
  const createRequested = searchParams.get('create') === '1'
  const { page, pageSize, setPage, setPageSize } = usePaginationSearchParams({
    defaultPageSize: 10,
    pageSizeOptions: PAGE_SIZE_OPTIONS,
  })
  const [search, setSearch] = useState('')
  const [sortBy, setSortBy] = useState<ProjectSortBy>('lastUsed')
  const [sortOrder, setSortOrder] = useState<ProjectSortOrder>('desc')
  const deferredSearch = useDeferredValue(search.trim())
  const canViewAllProjects = isPlatformAdmin(user?.role)
  const [effectiveVisibility, setVisibility] = useResultVisibility(canViewAllProjects)
  const projects = useQuery({
    queryKey: ['projects', 'page', page, pageSize, effectiveVisibility, sortBy, sortOrder, deferredSearch],
    queryFn: () => api.listProjectsPage({ page, pageSize, visibility: effectiveVisibility, search: deferredSearch || undefined, sortBy, sortOrder }),
  })
  const projectItems = projects.data?.items ?? []
  const projectTotal = projects.data?.total ?? 0
  const projectTotalPages = Math.max(1, projects.data?.totalPages ?? 1)
  const projectPage = projects.data?.page ?? page
  const projectPageSize = projects.data?.pageSize ?? pageSize
  const deleteConfirmationTarget = projectToDelete?.name ?? ''
  const deleteConfirmationMatches = Boolean(deleteConfirmationTarget) && deleteConfirmation === deleteConfirmationTarget
  const form = useForm<ProjectForm>({
    resolver: zodResolver(schema),
    mode: 'onChange',
    defaultValues: { name: '', identifier: '', description: '', maxConcurrentBuilds: 2, webConsoleEnabled: true },
  })

  const createProject = useMutation({
    mutationFn: api.createProject,
    onSuccess: (project) => {
      toast.success(t('projectSpaces.created'))
      form.reset()
      setDialogOpen(false)
      queryClient.invalidateQueries({ queryKey: ['projects'] })
      // 新项目空间直接进入工作台，下一步在其中创建应用。
      navigate(`/projects/${project.id}`)
    },
    onError: error => toast.error(error.message),
  })

  const deleteProject = useMutation({
    mutationFn: api.deleteProject,
    onSuccess: async () => {
      toast.success(t('projectSpaces.deleted'))
      setProjectToDelete(null)
      setDeleteConfirmation('')
      if (projectItems.length <= 1 && page > 1)
        setPage(page - 1)
      await queryClient.invalidateQueries({ queryKey: ['projects'] })
      await queryClient.refetchQueries({ queryKey: ['projects', 'page'], type: 'active' })
    },
    onError: error => toast.error(error.message),
  })

  const updateProject = useMutation({
    mutationFn: ({ projectId, payload }: { projectId: string, payload: Pick<Project, 'identifier' | 'name' | 'description' | 'maxConcurrentBuilds' | 'webConsoleEnabled'> }) =>
      api.updateProject(projectId, payload),
    onSuccess: () => {
      toast.success(t('projectSpaces.updated'))
      form.reset()
      setEditingProject(null)
      setDialogOpen(false)
      queryClient.invalidateQueries({ queryKey: ['projects'] })
    },
    onError: error => toast.error(error.message),
  })

  function openCreateDialog() {
    setEditingProject(null)
    form.reset({ name: '', identifier: '', description: '', maxConcurrentBuilds: 2, webConsoleEnabled: true })
    setDialogOpen(true)
  }

  function closeProjectDialog() {
    setDialogOpen(false)
    if (createRequested) {
      setSearchParams((current) => {
        const next = new URLSearchParams(current)
        next.delete('create')
        return next
      }, { replace: true })
    }
  }

  return (
    <PageShell spacing="compact" width="full">
      <PageChromeTools>
        <Button onClick={openCreateDialog}>
          <Plus size={16} />
          <span>{t('projectSpaces.createTitle')}</span>
        </Button>
      </PageChromeTools>
      <DataList
        columns={[
          {
            key: 'name',
            header: t('projectSpaces.title'),
            className: 'px-4 py-3 align-middle',
            width: 'primary',
            render: project => <ProjectSummary project={project} />,
          },
          {
            key: 'identifier',
            header: t('common.identifier'),
            className: 'px-4 py-3 align-middle text-muted-foreground',
            mobile: 'hidden',
            width: 'secondary',
            render: project => <span className="font-mono text-xs text-muted-foreground">{project.identifier}</span>,
          },
          {
            key: 'usage',
            header: t('projectSpaces.usage'),
            className: 'px-4 py-3 align-middle',
            mobile: 'hidden',
            width: 'secondary',
            render: project => <ProjectUsage project={project} />,
          },
          {
            key: 'actions',
            header: t('common.actions'),
            className: 'whitespace-nowrap text-right',
            mobileActions: 'inline',
            sticky: 'right',
            render: (project) => {
              const deleting = project.deleteStatus === 'deleting'
              const systemProject = Boolean(project.systemKey)
              const openEditDialog = () => {
                if (systemProject)
                  return
                setEditingProject(project)
                form.reset({
                  name: project.name,
                  identifier: project.identifier,
                  description: project.description,
                  maxConcurrentBuilds: project.maxConcurrentBuilds || 2,
                  webConsoleEnabled: project.webConsoleEnabled ?? true,
                })
                setDialogOpen(true)
              }
              const openDeleteDialog = () => {
                if (systemProject)
                  return
                setProjectToDelete(project)
                setDeleteConfirmation('')
              }
              return (
                <div className="flex w-max items-center justify-end gap-1">
                  <Link
                    aria-disabled={deleting}
                    aria-label={t('projectSpaces.openWorkspace')}
                    className={buttonVariants({ className: cn('hidden @xl/data-list:inline-flex', deleting && 'pointer-events-none opacity-50'), size: 'sm', variant: 'ghost' })}
                    tabIndex={deleting ? -1 : undefined}
                    title={t('projectSpaces.openWorkspace')}
                    to={`/projects/${project.id}`}
                  >
                    <FolderKanban size={16} />
                    <span className="hidden @2xl/data-list:inline">{t('projectSpaces.openWorkspace')}</span>
                  </Link>
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <Button aria-label={t('projectSpaces.moreActionsAria', { name: project.name })} size="icon" variant="ghost">
                        <MoreHorizontal size={16} />
                      </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end">
                      <DropdownMenuItem asChild disabled={deleting}>
                        <Link className={deleting ? 'pointer-events-none opacity-50' : undefined} to={`/projects/${project.id}`}>
                          <FolderKanban size={16} />
                          {t('projectSpaces.openWorkspace')}
                        </Link>
                      </DropdownMenuItem>
                      <DropdownMenuSeparator />
                      <DropdownMenuItem disabled={deleting || systemProject} onSelect={openEditDialog}>
                        <Pencil size={16} />
                        {t('common.edit')}
                      </DropdownMenuItem>
                      <DropdownMenuSeparator />
                      <DropdownMenuItem disabled={deleting || systemProject} variant="destructive" onSelect={openDeleteDialog}>
                        <Trash2 size={16} />
                        {t('common.delete')}
                      </DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                </div>
              )
            },
          },
        ]}
        emptyActions={deferredSearch
          ? (
              <Button
                variant="outline"
                onClick={() => {
                  setSearch('')
                  setPage(1)
                }}
              >
                {t('projectSpaces.clearSearch')}
              </Button>
            )
          : (
              <Button variant="outline" onClick={openCreateDialog}>
                <Plus size={16} />
                {t('projectSpaces.createTitle')}
              </Button>
            )}
        emptyDescription={t(deferredSearch ? 'projectSpaces.noSearchResultsDescription' : 'projectSpaces.emptyDescription')}
        emptyIcon={deferredSearch ? <SearchX className="size-5" /> : undefined}
        emptyMode={deferredSearch ? 'filtered' : 'actionable'}
        emptyTitle={t(deferredSearch ? 'projectSpaces.noSearchResultsTitle' : 'projectSpaces.emptyTitle')}
        error={projects.isError
          ? { description: t('projectSpaces.loadFailedDescription'), onRetry: () => void projects.refetch(), retrying: projects.isFetching, title: t('projectSpaces.loadFailedTitle') }
          : undefined}
        items={projectItems}
        loading={projects.isPending}
        pagination={{
          defaultPageSize: 10,
          page: projectPage,
          pageSize: projectPageSize,
          pageSizeOptions: PAGE_SIZE_OPTIONS,
          syncSearchParams: true,
          total: projectTotal,
          totalPages: projectTotalPages,
          pageInfoLabel: t('pagination.pageInfo', {
            page: projectPage,
            totalPages: projectTotalPages,
            total: projectTotal,
          }),
          onPageChange: setPage,
          onPageSizeChange: setPageSize,
        }}
        rowKey={project => project.id}
        search={{
          value: search,
          placeholder: t('projectSpaces.searchProjects'),
          onChange: (value) => {
            setSearch(value)
            setPage(1)
          },
        }}
        toolbar={(
          <>
            <ResultVisibilitySelect
              canViewAll={canViewAllProjects}
              containerClassName="min-w-32 flex-1 @lg/data-list:w-40 @lg/data-list:flex-none"
              value={effectiveVisibility}
              onChange={(nextVisibility) => {
                setVisibility(nextVisibility)
                setPage(1)
              }}
            />
            <div className="flex min-w-0 flex-1 items-center gap-1.5 @lg/data-list:flex-none">
              <Select
                value={sortBy}
                onValueChange={(next) => {
                  setSortBy(next as ProjectSortBy)
                  setPage(1)
                }}
              >
                <SelectTrigger
                  aria-label={t('projectSpaces.sortBy')}
                  className="min-w-32 flex-1 text-xs @lg/data-list:w-40 @lg/data-list:flex-none"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {PROJECT_SORT_OPTIONS.map(option => (
                    <SelectItem key={option} value={option}>{t(`projectSpaces.sort.${option}`)}</SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Button
                aria-label={t('projectSpaces.sortOrder')}
                size="icon"
                title={t(`projectSpaces.sortOrderOptions.${sortOrder}`)}
                variant="outline"
                onClick={() => {
                  setSortOrder(current => current === 'desc' ? 'asc' : 'desc')
                  setPage(1)
                }}
              >
                {sortOrder === 'desc' ? <ArrowDownWideNarrow size={16} /> : <ArrowUpNarrowWide size={16} />}
                <span className="sr-only">{t(`projectSpaces.sortOrderOptions.${sortOrder}`)}</span>
              </Button>
            </div>
          </>
        )}
      />
      <ConfirmDialog
        confirmDisabled={!deleteConfirmationMatches}
        confirmText={t('projectSpaces.deleteConfirm')}
        content={(
          <div className="grid gap-2">
            <Label htmlFor="project-delete-confirmation">{t('projectSpaces.deleteConfirmationLabel', { name: deleteConfirmationTarget })}</Label>
            <Input
              id="project-delete-confirmation"
              aria-invalid={Boolean(deleteConfirmation) && !deleteConfirmationMatches}
              autoComplete="off"
              placeholder={deleteConfirmationTarget}
              value={deleteConfirmation}
              onChange={event => setDeleteConfirmation(event.target.value)}
            />
            <p className="text-xs text-muted-foreground">{t('projectSpaces.deleteConfirmationHint')}</p>
          </div>
        )}
        description={projectToDelete ? t('projectSpaces.deleteDescription', { name: projectToDelete.name }) : ''}
        open={Boolean(projectToDelete)}
        pending={deleteProject.isPending || projectToDelete?.deleteStatus === 'deleting'}
        title={t('projectSpaces.deleteTitle')}
        onConfirm={() => {
          if (projectToDelete && deleteConfirmationMatches)
            deleteProject.mutate(projectToDelete.id)
        }}
        onOpenChange={(open) => {
          if (!open) {
            setProjectToDelete(null)
            setDeleteConfirmation('')
          }
        }}
      />
      <Dialog
        open={dialogOpen || createRequested}
        onOpenChange={(open) => {
          if (open)
            setDialogOpen(true)
          else
            closeProjectDialog()
          if (!open) {
            setEditingProject(null)
            form.reset({ name: '', identifier: '', description: '', maxConcurrentBuilds: 2, webConsoleEnabled: true })
          }
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{editingProject ? t('projectSpaces.editTitle') : t('projectSpaces.createTitle')}</DialogTitle>
            <DialogDescription>{t('projectSpaces.description')}</DialogDescription>
          </DialogHeader>
          <form
            className="grid gap-3"
            onSubmit={form.handleSubmit((values) => {
              const payload = { ...values, description: values.description ?? '' }
              if (editingProject) {
                updateProject.mutate({ projectId: editingProject.id, payload })
                return
              }
              createProject.mutate(payload)
            })}
          >
            <Field error={form.formState.errors.name?.message} hint={t('projectSpaces.nameHint')} label={t('projectSpaces.name')} required>
              <Input {...form.register('name')} aria-invalid={Boolean(form.formState.errors.name)} placeholder={t('projectSpaces.namePlaceholder')} />
            </Field>
            <Field
              error={form.formState.errors.identifier?.message}
              hint={t('projectSpaces.identifierHint', { min: PROJECT_IDENTIFIER_MIN_LENGTH, max: PROJECT_IDENTIFIER_MAX_LENGTH })}
              label={t('projectSpaces.identifier')}
              required
            >
              <Input
                {...form.register('identifier')}
                aria-invalid={Boolean(form.formState.errors.identifier)}
                maxLength={PROJECT_IDENTIFIER_MAX_LENGTH}
                minLength={PROJECT_IDENTIFIER_MIN_LENGTH}
                placeholder={t('projectSpaces.identifierPlaceholder')}
                readOnly={Boolean(editingProject)}
              />
            </Field>
            <Field error={form.formState.errors.description?.message} hint={t('projectSpaces.descriptionHint')} label={t('projectSpaces.descriptionLabel')}>
              <Textarea {...form.register('description')} placeholder={t('projectSpaces.descriptionPlaceholder')} />
            </Field>
            <Field error={form.formState.errors.maxConcurrentBuilds?.message} hint={t('projectSpaces.maxConcurrentBuildsHint')} label={t('projectSpaces.maxConcurrentBuilds')} required>
              <Input
                {...form.register('maxConcurrentBuilds', { valueAsNumber: true })}
                aria-invalid={Boolean(form.formState.errors.maxConcurrentBuilds)}
                inputMode="numeric"
                min={1}
                placeholder={t('projectSpaces.maxConcurrentBuildsPlaceholder')}
                type="number"
              />
            </Field>
            <ProgressiveSection
              description={t('projectSpaces.webConsoleSettingsDescription')}
              storageKey="luna.projects.form.webConsole"
              summary={t(form.watch('webConsoleEnabled') ? 'projectSpaces.webConsoleEnabledSummary' : 'projectSpaces.webConsoleDisabledSummary')}
              title={t('projectSpaces.webConsoleSettingsTitle')}
            >
              <Field hint={t('projectSpaces.webConsoleEnabledHint')} label={t('projectSpaces.webConsoleEnabled')}>
                {fieldControl => (
                  <Controller
                    control={form.control}
                    name="webConsoleEnabled"
                    render={({ field }) => (
                      <Select
                        value={field.value ? 'true' : 'false'}
                        onValueChange={next => field.onChange(next !== 'false')}
                      >
                        <SelectTrigger {...fieldControl} className="w-full">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="true">{t('common.enabled')}</SelectItem>
                          <SelectItem value="false">{t('common.disabled')}</SelectItem>
                        </SelectContent>
                      </Select>
                    )}
                  />
                )}
              </Field>
            </ProgressiveSection>
            <DialogFooter>
              <DialogClose asChild>
                <Button disabled={createProject.isPending || updateProject.isPending} type="button" variant="outline">{t('common.cancel')}</Button>
              </DialogClose>
              <Button disabled={createProject.isPending || updateProject.isPending || !form.formState.isValid} type="submit">
                {editingProject ? <Save size={16} /> : <Plus size={16} />}
                {editingProject ? t('save') : t('projectSpaces.createTitle')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </PageShell>
  )
}

function ProjectUsage({ project }: { project: Project }) {
  const { t } = useTranslation()
  const useCount = project.useCount ?? 0

  if (!project.lastUsedAt && useCount === 0)
    return <span className="text-muted-foreground">—</span>

  return (
    <div className="grid gap-1">
      {project.lastUsedAt && <span className="text-sm text-foreground">{formatSmartDateTime(project.lastUsedAt, t)}</span>}
      {useCount > 0 && <span className="text-xs text-muted-foreground">{t('projectSpaces.useCount', { count: useCount })}</span>}
    </div>
  )
}

function ProjectSummary({ project }: { project: Project }) {
  const { t } = useTranslation()
  const deleting = project.deleteStatus === 'deleting'
  const deleteFailedMessage = project.deleteMessage?.trim() ?? ''
  return (
    <div className="flex min-w-0 items-center gap-3">
      <span className="flex size-10 shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground">
        <FolderKanban size={18} />
      </span>
      <div className="min-w-0 w-full">
        <Link
          aria-disabled={deleting}
          className={cn(
            'block truncate rounded-sm font-medium transition hover:text-primary-text focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
            deleting && 'pointer-events-none opacity-60',
          )}
          tabIndex={deleting ? -1 : undefined}
          to={`/projects/${project.id}`}
        >
          {project.name}
        </Link>
        <ResourceDeletionStatus
          className="mt-1"
          message={project.deleteMessage}
          messageClassName="max-w-60"
          messagePreview={deleteFailedMessage ? compactProjectDeleteMessage(deleteFailedMessage, t) : undefined}
          status={project.deleteStatus}
        />
        <p className="truncate text-sm text-muted-foreground">
          {project.description || t('common.noDescription')}
        </p>
        <div className="mt-1 flex min-w-0 items-center gap-2 text-xs text-muted-foreground @xl/data-list:hidden">
          <span className="max-w-32 truncate font-mono text-xs text-muted-foreground">{project.identifier}</span>
          <span className="truncate">
            {project.lastUsedAt
              ? formatSmartDateTime(project.lastUsedAt, t)
              : project.useCount
                ? t('projectSpaces.useCount', { count: project.useCount })
                : '—'}
          </span>
        </div>
      </div>
    </div>
  )
}

function compactProjectDeleteMessage(message: string, t: (key: string, options?: Record<string, unknown>) => string) {
  const normalized = message.trim()
  if (!normalized)
    return ''
  if (normalized.includes('kubeconfig') || normalized.includes('KUBERNETES_MASTER'))
    return t('projectSpaces.deleteFailedReasons.kubeconfigInvalid')
  if (normalized.includes('connection refused') || normalized.includes('connect:'))
    return t('projectSpaces.deleteFailedReasons.clusterUnreachable')
  return t('projectSpaces.deleteFailedReasons.generic')
}
