import type { EnvironmentVariableRow } from '@/lib/environment-variables'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { EnvironmentVariablesTable } from '@/components/common/environment-variables-table'
import { Button } from '@/components/ui/button'
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { validateEnvironmentVariableRows } from '@/lib/environment-variables'

export function BuildEnvironmentEditorDialog({ description, open, pending, rows, title, onOpenChange, onRowsChange, onSave }: {
  description: string
  open: boolean
  pending: boolean
  rows: EnvironmentVariableRow[]
  title: string
  onOpenChange: (open: boolean) => void
  onRowsChange: (rows: EnvironmentVariableRow[]) => void
  onSave: () => void
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex max-h-[88dvh] flex-col overflow-hidden p-0 sm:max-w-3xl">
        <DialogHeader className="border-b border-border px-6 py-5">
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{description}</DialogDescription>
        </DialogHeader>
        {open && (
          <BuildEnvironmentEditorBody
            pending={pending}
            rows={rows}
            onRowsChange={onRowsChange}
            onSave={onSave}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}

function BuildEnvironmentEditorBody({ pending, rows, onRowsChange, onSave }: {
  pending: boolean
  rows: EnvironmentVariableRow[]
  onRowsChange: (rows: EnvironmentVariableRow[]) => void
  onSave: () => void
}) {
  const { t } = useTranslation()
  const [submitted, setSubmitted] = useState(false)
  const validation = validateEnvironmentVariableRows(rows, t)

  const handleSave = () => {
    setSubmitted(true)
    if (!validation.isValid)
      return
    onSave()
  }

  return (
    <>
      <div className="min-h-0 flex-1 overflow-y-auto px-6 py-5">
        <EnvironmentVariablesTable
          allowEncryption
          disabled={pending}
          errors={submitted ? validation.errors : undefined}
          keyPlaceholder="HTTP_PROXY"
          rows={rows}
          title={t('common.envEditor.environmentTableTitle')}
          onChange={onRowsChange}
        />
      </div>
      <DialogFooter className="border-t border-border px-6 py-4">
        <DialogClose asChild>
          <Button disabled={pending} type="button" variant="outline">{t('common.cancel')}</Button>
        </DialogClose>
        <Button disabled={pending || (submitted && !validation.isValid)} type="button" onClick={handleSave}>
          {t('common.save')}
        </Button>
      </DialogFooter>
    </>
  )
}
