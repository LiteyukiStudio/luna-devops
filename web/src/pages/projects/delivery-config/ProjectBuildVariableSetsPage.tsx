import type { Ref } from 'react'
import type { BuildVariableSet } from '@/api'
import type { KeyValueRow } from '@/components/common/key-value-rows-editor'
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
import { FormField as Field } from '@/components/common/form-field'
import { KeyValueRowsEditor } from '@/components/common/key-value-rows-editor'
import { StatusValueBadge } from '@/components/common/status-badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { buildVariableRecordToRows, buildVariableRowsToRecord, emptyKeyValueRow, secretStateToRows } from '@/lib/build-variables'
import { usePaginationSearchParams } from '@/lib/use-pagination-search-params'

interface VariableSetForm {
  name: string
  variables: KeyValueRow[]
  secrets: KeyValueRow[]
  enabled: boolean
}

export interface ProjectBuildVariableSetsPageHandle {
  openCreateDialog: () => void
}

const variableSetDefaults: VariableSetForm = { enabled: true, name: '', secrets: [emptyKeyValueRow()], variables: [emptyKeyValueRow()] }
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
      const payload = {
        enabled: values.enabled,
        name: values.name,
        ownerRef: '',
        projectIds: [projectId],
        scope: 'project' as const,
        secrets: buildVariableRowsToRecord(values.secrets),
        variables: buildVariableRowsToRecord(values.variables),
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

  function openDialog(set?: BuildVariableSet) {
    setEditingSet(set ?? null)
    form.reset(set
      ? { enabled: set.enabled, name: set.name, secrets: secretStateToRows(set.secrets), variables: buildVariableRecordToRows(set.variables) }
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
        <DialogContent className="sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{editingSet ? t('buildsPage.editVariableSet') : t('buildsPage.createVariableSet')}</DialogTitle>
            <DialogDescription>{t('buildsPage.variableSetDialogDescription')}</DialogDescription>
          </DialogHeader>
          <form className="grid gap-4" onSubmit={form.handleSubmit(values => saveVariableSet.mutate(values))}>
            <Field label={t('common.name')} required><Input {...form.register('name', { required: true })} /></Field>
            <KeyValueRowsEditor
              rows={form.watch('variables')}
              title={t('buildsPage.variables')}
              valuePlaceholder={t('buildsPage.variableValuePlaceholder')}
              onChange={rows => form.setValue('variables', rows, { shouldDirty: true, shouldValidate: true })}
            />
            <KeyValueRowsEditor
              secret
              rows={form.watch('secrets')}
              title={t('buildsPage.secrets')}
              valuePlaceholder={editingSet ? t('buildsPage.secretKeepPlaceholder') : t('buildsPage.secretValuePlaceholder')}
              onChange={rows => form.setValue('secrets', rows, { shouldDirty: true, shouldValidate: true })}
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
            <DialogFooter>
              <DialogClose asChild>
                <Button disabled={saveVariableSet.isPending} type="button" variant="outline">{t('common.cancel')}</Button>
              </DialogClose>
              <Button disabled={!form.formState.isValid || saveVariableSet.isPending} type="submit">{editingSet ? t('common.save') : t('buildsPage.createVariableSet')}</Button>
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
