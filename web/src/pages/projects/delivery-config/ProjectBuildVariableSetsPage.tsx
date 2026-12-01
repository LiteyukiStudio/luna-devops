import type { Ref } from 'react'
import type { BuildVariableSet } from '@/api'
import type { EnvironmentVariableRow } from '@/lib/environment-variables'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Trash2 } from 'lucide-react'
import { useImperativeHandle, useState } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { api } from '@/api'
import { ControlledCheckboxField } from '@/components/common/checkbox-field'
import { ConfirmDialog } from '@/components/common/confirm-dialog'
import { DataList } from '@/components/common/data-list'
import { EditActionButton } from '@/components/common/edit-action-button'
import { EnvironmentVariablesTable } from '@/components/common/environment-variables-table'
import { FormField as Field } from '@/components/common/form-field'
import { StatusValueBadge } from '@/components/common/status-badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { buildEnvironmentToRows, rowsToBuildEnvironment, validateEnvironmentVariableRows } from '@/lib/environment-variables'
import { usePaginationSearchParams } from '@/lib/use-pagination-search-params'

interface VariableSetForm {
  name: string
  rows: EnvironmentVariableRow[]
  enabled: boolean
}

export interface ProjectBuildVariableSetsPageHandle {
  openCreateDialog: () => void
}

const variableSetDefaults: VariableSetForm = { enabled: true, name: '', rows: [] }
const PAGE_SIZE_OPTIONS = [10, 20, 50, 100]

export function ProjectBuildVariableSetsPage({ projectId, ref }: { projectId: string, ref?: Ref<ProjectBuildVariableSetsPageHandle> }) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [dialogOpen, setDialogOpen] = useState(false)
  const [editingSet, setEditingSet] = useState<BuildVariableSet | null>(null)
  const [setToDelete, setSetToDelete] = useState<BuildVariableSet | null>(null)
  const { page, pageSize, setPage, setPageSize } = usePaginationSearchParams({
    defaultPageSize: 10,
    pageSizeOptions: PAGE_SIZE_OPTIONS,
  })
  const form = useForm<VariableSetForm>({ defaultValues: variableSetDefaults, mode: 'onChange' })
  const variableSets = useQuery({
    queryKey: ['build-variable-sets', projectId, page, pageSize],
    queryFn: () => api.listBuildVariableSetsPage({ projectId, page, pageSize, sortBy: 'createdAt', sortOrder: 'desc' }),
    enabled: Boolean(projectId),
  })

  const saveVariableSet = useMutation({
    mutationFn: (values: VariableSetForm) => {
      const { secrets, variables } = rowsToBuildEnvironment(values.rows)
      const payload = {
        enabled: values.enabled,
        name: values.name,
        ownerRef: '',
        projectIds: [projectId],
        scope: 'project' as const,
        secrets,
        variables,
      }
      return editingSet ? api.updateBuildVariableSet(editingSet.id, payload) : api.createBuildVariableSet(payload)
    },
    onSuccess: () => {
      toast.success(t(editingSet ? 'buildsPage.variableSetUpdated' : 'buildsPage.variableSetCreated'))
      setDialogOpen(false)
      setEditingSet(null)
      form.reset(variableSetDefaults)
      queryClient.invalidateQueries({ queryKey: ['build-variable-sets', projectId] })
    },
    onError: error => toast.error(error.message),
  })
  const deleteVariableSet = useMutation({
    mutationFn: api.deleteBuildVariableSet,
    onSuccess: () => {
      toast.success(t('buildsPage.variableSetDeleted'))
      setSetToDelete(null)
      queryClient.invalidateQueries({ queryKey: ['build-variable-sets', projectId] })
    },
    onError: error => toast.error(error.message),
  })

  const watchedRows = form.watch('rows')
  const rowsValidation = validateEnvironmentVariableRows(watchedRows, t)

  function openDialog(set?: BuildVariableSet) {
    setEditingSet(set ?? null)
    form.reset(set
      ? { enabled: set.enabled, name: set.name, rows: buildEnvironmentToRows(set.variables, set.secrets) }
      : variableSetDefaults)
    setDialogOpen(true)
  }

  useImperativeHandle(ref, () => ({
    openCreateDialog: () => {
      setEditingSet(null)
      form.reset(variableSetDefaults)
      setDialogOpen(true)
    },
  }), [form])

  return (
    <Card className="min-w-0 overflow-x-clip p-0">
      <div className="border-b border-border px-4 py-4">
        <div className="min-w-0">
          <h2 className="text-base font-semibold">{t('buildsPage.variablesAndSecrets')}</h2>
          <p className="mt-1 text-sm leading-6 text-muted-foreground">{t('buildsPage.projectVariableSetDescription')}</p>
        </div>
      </div>
      <DataList
        framed={false}
        columns={[
          { key: 'name', header: t('common.name'), className: 'min-w-40 px-4 py-3 align-middle', render: item => <span className="block truncate whitespace-nowrap" title={item.name}>{item.name}</span> },
          { key: 'variables', header: t('buildsPage.variables'), className: 'w-32 whitespace-nowrap px-4 py-3 align-middle', render: item => t('buildsPage.variableCount', { count: item.variableCount }) },
          { key: 'secrets', header: t('buildsPage.secrets'), className: 'w-32 whitespace-nowrap px-4 py-3 align-middle', render: item => t('buildsPage.secretCount', { count: Object.keys(item.secrets ?? {}).length }) },
          { key: 'enabled', header: t('common.status'), className: 'w-28 whitespace-nowrap px-4 py-3 align-middle', render: item => <StatusValueBadge value={item.enabled ? 'enabled' : 'disabled'} /> },
          { key: 'actions', header: t('common.actions'), className: 'w-[1%] whitespace-nowrap px-4 py-3 text-right align-middle', render: item => (
            <div className="flex justify-end gap-2">
              {item.canInspectVariables
                ? (
                    <>
                      <EditActionButton label={t('common.edit')} onClick={() => openDialog(item)} />
                      <Button size="sm" type="button" variant="ghost" onClick={() => setSetToDelete(item)}>
                        <Trash2 className="size-4" />
                        {t('common.delete')}
                      </Button>
                    </>
                  )
                : <span className="text-sm text-muted-foreground">{t('buildsPage.variableSetReadOnly')}</span>}
            </div>
          ) },
        ]}
        emptyTitle={t('buildsPage.emptyVariableSets')}
        error={variableSets.isError
          ? {
              description: t('buildsPage.variableSetLoadFailedDescription'),
              onRetry: () => void variableSets.refetch(),
              retrying: variableSets.isFetching,
              title: t('buildsPage.variableSetLoadFailedTitle'),
            }
          : undefined}
        items={variableSets.data?.items ?? []}
        loading={Boolean(projectId) && variableSets.isPending}
        pagination={{
          defaultPageSize: 10,
          page: variableSets.data?.page ?? page,
          pageSize: variableSets.data?.pageSize ?? pageSize,
          pageSizeOptions: PAGE_SIZE_OPTIONS,
          syncSearchParams: true,
          total: variableSets.data?.total ?? 0,
          totalPages: variableSets.data?.totalPages ?? 0,
          pageInfoLabel: t('pagination.pageInfo', {
            page: variableSets.data?.page ?? page,
            totalPages: variableSets.data?.totalPages ?? 0,
            total: variableSets.data?.total ?? 0,
          }),
          onPageChange: setPage,
          onPageSizeChange: setPageSize,
        }}
        rowKey={item => item.id}
      />
      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent className="flex max-h-[88dvh] flex-col overflow-hidden p-0 sm:max-w-3xl">
          <DialogHeader className="border-b border-border px-6 py-5">
            <DialogTitle>{editingSet ? t('buildsPage.editVariableSet') : t('buildsPage.createVariableSet')}</DialogTitle>
            <DialogDescription>{t('buildsPage.variableSetDialogDescription')}</DialogDescription>
          </DialogHeader>
          <form
            className="grid min-h-0 flex-1 grid-rows-[minmax(0,1fr)_auto]"
            onSubmit={form.handleSubmit((values) => {
              if (!rowsValidation.isValid)
                return
              saveVariableSet.mutate(values)
            })}
          >
            <div className="grid gap-4 overflow-y-auto px-6 py-5">
              <Field label={t('common.name')} required><Input {...form.register('name', { required: true })} /></Field>
              <EnvironmentVariablesTable
                allowEncryption
                disabled={saveVariableSet.isPending}
                errors={form.formState.isSubmitted ? rowsValidation.errors : undefined}
                keyPlaceholder="HTTP_PROXY"
                rows={watchedRows}
                title={t('common.envEditor.environmentTableTitle')}
                onChange={rows => form.setValue('rows', rows, { shouldDirty: true, shouldValidate: true })}
              />
              <Controller
                control={form.control}
                name="enabled"
                render={({ field }) => (
                  <ControlledCheckboxField field={field}>
                    {t('common.enabled')}
                  </ControlledCheckboxField>
                )}
              />
            </div>
            <DialogFooter className="border-t border-border px-6 py-4">
              <DialogClose asChild>
                <Button disabled={saveVariableSet.isPending} type="button" variant="outline">{t('common.cancel')}</Button>
              </DialogClose>
              <Button disabled={!form.formState.isValid || (form.formState.isSubmitted && !rowsValidation.isValid) || saveVariableSet.isPending} type="submit">
                {editingSet ? t('common.save') : t('buildsPage.createVariableSet')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
      <ConfirmDialog
        cancelText={t('common.cancel')}
        confirmText={t('common.delete')}
        description={t('buildsPage.deleteVariableSetDescription')}
        open={Boolean(setToDelete)}
        title={t('buildsPage.deleteVariableSetTitle')}
        onConfirm={() => setToDelete && deleteVariableSet.mutate(setToDelete.id)}
        onOpenChange={open => !open && setSetToDelete(null)}
      />
    </Card>
  )
}
