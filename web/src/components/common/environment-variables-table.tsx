import type { EnvironmentRowError, EnvironmentVariableRow } from '@/lib/environment-variables'
import { ClipboardPaste, KeyRound, MoreHorizontal, Plus, RefreshCw, RotateCcw, Trash2, X } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { DotEnvPasteDialog } from '@/components/common/dotenv-paste-dialog'
import { HelpTip } from '@/components/common/help-tip'
import { StatusBadge } from '@/components/common/status-badge'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { createEnvironmentVariableRow, importDotEnvIntoRows, maxEnvironmentVariables } from '@/lib/environment-variables'
import { cn } from '@/lib/utils'

const secretMask = '••••••••'

export interface EnvironmentVariablesTableProps {
  allowEncryption?: boolean
  allowGenerateSecret?: boolean
  disabled?: boolean
  emptyText?: string
  errors?: Record<number, EnvironmentRowError>
  hint?: string
  keyPlaceholder?: string
  maxRows?: number
  rows: readonly EnvironmentVariableRow[]
  title?: string
  onChange: (rows: EnvironmentVariableRow[]) => void
}

/**
 * 统一的环境变量与密钥编辑表（部署目标运行环境、共享运行配置、共享构建变量、各级构建环境共用）。
 * 普通变量与加密变量共用同一命名空间，支持批量粘贴 .env 与行内加密切换。
 */
export function EnvironmentVariablesTable({
  allowEncryption = true,
  allowGenerateSecret = false,
  disabled = false,
  emptyText,
  errors,
  hint,
  keyPlaceholder = 'LOG_LEVEL',
  maxRows = maxEnvironmentVariables,
  rows,
  title,
  onChange,
}: EnvironmentVariablesTableProps) {
  const { t } = useTranslation()
  const [pasteOpen, setPasteOpen] = useState(false)

  const updateRow = (index: number, patch: Partial<EnvironmentVariableRow>) => {
    const next = rows.map((row, rowIndex) => (rowIndex === index ? { ...row, ...patch } : row))
    onChange(next)
  }

  const removeRow = (index: number) => {
    onChange(rows.filter((_, rowIndex) => rowIndex !== index))
  }

  const appendRow = () => {
    onChange([...rows, createEnvironmentVariableRow()])
  }

  const importEntries = (entries: Array<{ key: string, value: string }>, overwrite: boolean) => {
    onChange(importDotEnvIntoRows(rows, entries, overwrite).slice(0, maxRows))
  }

  return (
    <div className="grid min-w-0 gap-3">
      <div className="flex min-w-0 flex-wrap items-center justify-between gap-2">
        {title
          ? (
              <h4 className="inline-flex min-w-0 items-center gap-1.5 text-sm font-medium text-foreground">
                {title}
                {hint && <HelpTip label={title}>{hint}</HelpTip>}
              </h4>
            )
          : <div />}
        <div className="flex flex-wrap gap-2">
          <Button disabled={disabled} size="sm" type="button" variant="outline" onClick={() => setPasteOpen(true)}>
            <ClipboardPaste className="size-4" />
            {t('common.envEditor.pasteDotEnv')}
          </Button>
          <Button
            disabled={disabled || rows.length >= maxRows}
            size="sm"
            type="button"
            variant="outline"
            onClick={appendRow}
          >
            <Plus className="size-4" />
            {t('common.envEditor.addEnvironmentVariable')}
          </Button>
        </div>
      </div>

      {rows.length === 0
        ? (
            <p className="text-sm text-muted-foreground">
              {emptyText ?? t('common.envEditor.environmentEmpty')}
            </p>
          )
        : (
            <div className="grid gap-2">
              <div
                aria-hidden="true"
                className={cn(
                  'hidden gap-2 px-1 text-xs font-medium text-muted-foreground sm:grid',
                  allowEncryption
                    ? 'sm:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)_4.5rem_2.25rem]'
                    : 'sm:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)_2.25rem]',
                )}
              >
                <span>{t('common.envEditor.environmentName')}</span>
                <span>{t('common.envEditor.environmentValue')}</span>
                {allowEncryption && <span>{t('common.envEditor.environmentEncrypted')}</span>}
                <span />
              </div>
              {rows.map((row, index) => (
                <EnvironmentRowItem
                  key={row.id}
                  allowEncryption={allowEncryption}
                  allowGenerateSecret={allowGenerateSecret}
                  disabled={disabled}
                  error={errors?.[index]}
                  index={index}
                  keyPlaceholder={keyPlaceholder}
                  row={row}
                  onRemove={() => removeRow(index)}
                  onUpdate={patch => updateRow(index, patch)}
                />
              ))}
            </div>
          )}

      <DotEnvPasteDialog open={pasteOpen} onImport={importEntries} onOpenChange={setPasteOpen} />
    </div>
  )
}

function EnvironmentRowItem({
  allowEncryption,
  allowGenerateSecret,
  disabled,
  error,
  index,
  keyPlaceholder,
  onRemove,
  onUpdate,
  row,
}: {
  allowEncryption: boolean
  allowGenerateSecret: boolean
  disabled: boolean
  error?: EnvironmentRowError
  index: number
  keyPlaceholder: string
  row: EnvironmentVariableRow
  onRemove: () => void
  onUpdate: (patch: Partial<EnvironmentVariableRow>) => void
}) {
  const { t } = useTranslation()
  const storedSecret = row.stored === 'secret'
  const secret = row.mode === 'secret'
  const clearing = secret && row.secretAction === 'clear'
  const name = row.key || t('common.envEditor.environmentRowLabel', { index: index + 1 })
  const errorId = `env-var-row-${row.id}-error`
  const hintId = `env-var-row-${row.id}-hint`
  const rowErrors = [error?.key, error?.value].filter((item): item is string => Boolean(item))
  const reenterHint = row.mode === 'public' && storedSecret

  const toggleSecret = (checked: boolean) => {
    if (checked) {
      onUpdate(storedSecret
        ? { mode: 'secret', secretAction: 'keep', value: '' }
        : { mode: 'secret', secretAction: 'set' })
      return
    }
    onUpdate(storedSecret
      ? { mode: 'public', secretAction: 'keep', value: '' }
      : { mode: 'public', secretAction: 'keep' })
  }

  return (
    <div className={cn('grid gap-1 rounded-control', clearing && 'opacity-70')}>
      <div
        className={cn(
          'grid grid-cols-[minmax(0,1fr)_auto_auto] items-center gap-2 rounded-control bg-surface-inset/60 p-2 sm:bg-transparent sm:p-0',
          allowEncryption
            ? 'sm:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)_4.5rem_2.25rem]'
            : 'sm:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)_2.25rem]',
        )}
      >
        <Input
          aria-describedby={error?.key ? errorId : undefined}
          aria-invalid={error?.key ? true : undefined}
          aria-label={t('common.envEditor.environmentNameFor', { index: index + 1 })}
          autoComplete="off"
          className={cn('order-1 font-mono', clearing && 'line-through')}
          disabled={disabled || storedSecret}
          placeholder={t('common.envEditor.examplePlaceholder', { value: keyPlaceholder })}
          spellCheck={false}
          value={row.key}
          onChange={event => onUpdate({ key: event.target.value })}
        />
        <EnvironmentValueCell
          allowGenerateSecret={allowGenerateSecret}
          className="order-4 col-span-3 sm:order-2 sm:col-span-1"
          describedBy={[error?.value ? errorId : '', reenterHint ? hintId : ''].filter(Boolean).join(' ') || undefined}
          disabled={disabled}
          invalid={Boolean(error?.value)}
          name={name}
          row={row}
          onUpdate={onUpdate}
        />
        {allowEncryption && (
          <div className="order-2 flex items-center gap-2 sm:order-3">
            <Switch
              aria-label={t('common.envEditor.environmentEncryptFor', { name })}
              checked={secret}
              disabled={disabled || clearing}
              onCheckedChange={toggleSecret}
            />
          </div>
        )}
        <div className={cn('order-3 flex justify-end', allowEncryption ? 'sm:order-4' : 'sm:order-3')}>
          {storedSecret && secret
            ? allowEncryption && (
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button aria-label={t('common.envEditor.secretActionsFor', { name })} disabled={disabled} size="icon" type="button" variant="ghost">
                    <MoreHorizontal className="size-4" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end">
                  {row.secretAction === 'keep'
                    ? (
                        <>
                          <DropdownMenuItem onSelect={() => onUpdate({ secretAction: 'set', value: '' })}>
                            <KeyRound className="size-4" />
                            {t('common.envEditor.secretReplace')}
                          </DropdownMenuItem>
                          {allowGenerateSecret && (
                            <DropdownMenuItem onSelect={() => onUpdate({ secretAction: 'generate', value: '' })}>
                              <RefreshCw className="size-4" />
                              {t('common.envEditor.secretRegenerate')}
                            </DropdownMenuItem>
                          )}
                          <DropdownMenuItem variant="destructive" onSelect={() => onUpdate({ secretAction: 'clear', value: '' })}>
                            <Trash2 className="size-4" />
                            {t('common.envEditor.secretClear')}
                          </DropdownMenuItem>
                        </>
                      )
                    : (
                        <DropdownMenuItem onSelect={() => onUpdate({ secretAction: 'keep', value: '' })}>
                          <RotateCcw className="size-4" />
                          {t('common.envEditor.secretUndo')}
                        </DropdownMenuItem>
                      )}
                </DropdownMenuContent>
              </DropdownMenu>
            )
            : (
                <Button aria-label={t('common.envEditor.environmentRemoveFor', { name })} disabled={disabled} size="icon" type="button" variant="ghost" onClick={onRemove}>
                  <X className="size-4" />
                </Button>
              )}
        </div>
      </div>
      {reenterHint && <p className="text-xs text-warning" id={hintId}>{t('common.envEditor.secretToPublicHint')}</p>}
      {rowErrors.length > 0 && <p className="text-xs text-danger" id={errorId} role="alert">{rowErrors.join(' ')}</p>}
    </div>
  )
}

function EnvironmentValueCell({
  allowGenerateSecret,
  className,
  describedBy,
  disabled,
  invalid,
  name,
  onUpdate,
  row,
}: {
  allowGenerateSecret: boolean
  className?: string
  describedBy?: string
  disabled: boolean
  invalid: boolean
  name: string
  row: EnvironmentVariableRow
  onUpdate: (patch: Partial<EnvironmentVariableRow>) => void
}) {
  const { t } = useTranslation()
  const valueLabel = t('common.envEditor.environmentValueFor', { name })

  if (row.mode === 'secret' && (row.secretAction === 'keep' || row.secretAction === 'generate' || row.secretAction === 'clear')) {
    const status = row.secretAction === 'generate'
      ? t('common.envEditor.secretPendingGenerate')
      : row.secretAction === 'clear'
        ? t('common.envEditor.secretPendingClear')
        : null
    return (
      <div className={cn('flex h-9 min-w-0 items-center gap-2 rounded-control border border-dashed border-border bg-surface-subtle/60 px-3', className)} aria-label={valueLabel} role="group">
        <span aria-hidden="true" className={cn('font-mono text-sm text-muted-foreground', row.secretAction === 'clear' && 'line-through')}>{secretMask}</span>
        <span className="sr-only">{t('common.secretValueMasked')}</span>
        {status && <StatusBadge tone={row.secretAction === 'clear' ? 'danger' : 'info'}>{status}</StatusBadge>}
        {row.secretAction === 'generate' && row.stored !== 'secret' && (
          <Button className="ml-auto h-7 px-2" disabled={disabled} size="sm" type="button" variant="ghost" onClick={() => onUpdate({ secretAction: 'set' })}>
            {t('common.cancel')}
          </Button>
        )}
      </div>
    )
  }

  const secretInput = row.mode === 'secret'
  return (
    <div className={cn('flex min-w-0 items-center gap-1', className)}>
      <Input
        aria-describedby={describedBy}
        aria-invalid={invalid ? true : undefined}
        aria-label={valueLabel}
        autoComplete={secretInput ? 'new-password' : 'off'}
        className="font-mono"
        disabled={disabled}
        placeholder={secretInput ? t('common.envEditor.secretValuePlaceholder') : t('common.envEditor.environmentValuePlaceholder')}
        spellCheck={false}
        type={secretInput ? 'password' : 'text'}
        value={row.value}
        onChange={event => onUpdate({ value: event.target.value })}
      />
      {allowGenerateSecret && secretInput && row.stored !== 'secret' && (
        <Button aria-label={t('common.envEditor.secretGenerateFor', { name })} disabled={disabled} size="icon" type="button" variant="ghost" onClick={() => onUpdate({ secretAction: 'generate', value: '' })}>
          <RefreshCw className="size-4" />
        </Button>
      )}
      {secretInput && row.stored === 'secret' && (
        <Button disabled={disabled} size="sm" type="button" variant="ghost" onClick={() => onUpdate({ secretAction: 'keep', value: '' })}>
          {t('common.cancel')}
        </Button>
      )}
    </div>
  )
}
