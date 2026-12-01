import type { ProjectRuntimeConfigSetPayload } from '@/api'
import type { EnvironmentVariableRow } from '@/lib/environment-variables'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { TooltipProvider } from '@/components/ui/tooltip'
import i18next from '@/i18n'
import { createEnvironmentVariableRow } from '@/lib/environment-variables'
import { RuntimeConfigSetDialog } from './runtime-config-set-dialog'

vi.mock('@/components/common/runtime-config-files-editor', () => ({
  RuntimeConfigFilesEditor: ({ initialValue, onChange }: {
    initialValue: string
    onChange: (value: string) => void
  }) => (
    <button type="button" onClick={() => onChange(`${initialValue}:updated`)}>
      {`Update runtime files ${initialValue || 'empty'}`}
    </button>
  ),
}))

const defaultValues: ProjectRuntimeConfigSetPayload = {
  configFiles: 'config-original',
  enabled: true,
  environmentVariables: [],
  name: 'Existing config',
  secretFiles: 'secret-original',
}

interface DialogHarnessProps {
  configFilesValid?: boolean
  initialRows?: EnvironmentVariableRow[]
  pending?: boolean
  secretFilesValid?: boolean
  onRowsChange?: (rows: EnvironmentVariableRow[]) => void
  onSubmit?: (values: ProjectRuntimeConfigSetPayload) => void
}

function DialogHarness({
  configFilesValid = true,
  initialRows = [createEnvironmentVariableRow({ key: 'LOG_LEVEL', value: 'info' })],
  pending = false,
  secretFilesValid = true,
  onRowsChange,
  onSubmit = () => {},
}: DialogHarnessProps) {
  const form = useForm<ProjectRuntimeConfigSetPayload>({ defaultValues, mode: 'onChange' })
  const [rows, setRows] = useState<EnvironmentVariableRow[]>(initialRows)

  return (
    <TooltipProvider>
      <RuntimeConfigSetDialog
        canManageSecrets
        configFilesValid={configFilesValid}
        editingSet={null}
        environmentRows={rows}
        form={form}
        open
        pending={pending}
        secretFilesValid={secretFilesValid}
        onConfigFilesValidityChange={() => {}}
        onEnvironmentRowsChange={(nextRows) => {
          setRows(nextRows)
          onRowsChange?.(nextRows)
        }}
        onOpenChange={() => {}}
        onSecretFilesValidityChange={() => {}}
        onSubmit={onSubmit}
      />
    </TooltipProvider>
  )
}

describe('runtime config set dialog', () => {
  beforeEach(async () => {
    await i18next.changeLanguage('en-US')
  })

  it('renders the unified environment table with encryption switch even when creating a new config set', async () => {
    const onSubmit = vi.fn()
    const onRowsChange = vi.fn()
    render(<DialogHarness onRowsChange={onRowsChange} onSubmit={onSubmit} />)

    expect(screen.getByRole('dialog', { name: 'Add config' })).toHaveAccessibleDescription(/attached to deploy configs/i)
    expect(screen.getByRole('checkbox', { name: 'Enabled' })).toHaveAttribute('aria-checked', 'true')
    expect(screen.getByRole('button', { name: /Paste \.env/i })).toBeInTheDocument()

    // Toggle existing row to encrypted directly during creation.
    fireEvent.click(screen.getByRole('switch', { name: /Encrypt LOG_LEVEL/i }))
    expect(onRowsChange).toHaveBeenLastCalledWith([
      expect.objectContaining({ key: 'LOG_LEVEL', mode: 'secret', secretAction: 'set', value: 'info' }),
    ])

    fireEvent.change(screen.getByRole('textbox', { name: 'Name' }), { target: { value: 'Updated config' } })
    fireEvent.click(screen.getByRole('button', { name: 'Update runtime files config-original' }))
    fireEvent.click(screen.getByRole('button', { name: 'Update runtime files secret-original' }))
    fireEvent.click(screen.getByRole('checkbox', { name: 'Enabled' }))
    const saveButton = screen.getByRole('button', { name: 'Add config' })
    await waitFor(() => expect(saveButton).toBeEnabled())
    fireEvent.click(saveButton)

    await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce())
    expect(onSubmit.mock.calls[0][0]).toEqual({
      configFiles: 'config-original:updated',
      enabled: false,
      environmentVariables: [],
      name: 'Updated config',
      secretFiles: 'secret-original:updated',
    })
  })

  it('disables submission for an invalid name, invalid editors, or a pending request', async () => {
    const { rerender } = render(<DialogHarness />)
    const nameInput = screen.getByRole('textbox', { name: 'Name' })
    const saveButton = screen.getByRole('button', { name: 'Add config' })
    await waitFor(() => expect(saveButton).toBeEnabled())

    fireEvent.change(nameInput, { target: { value: '' } })
    await waitFor(() => expect(saveButton).toBeDisabled())
    expect(nameInput).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByText('This field is required')).toBeInTheDocument()

    fireEvent.change(nameInput, { target: { value: 'Valid config' } })
    await waitFor(() => expect(saveButton).toBeEnabled())

    rerender(<DialogHarness configFilesValid={false} />)
    expect(screen.getByRole('button', { name: 'Add config' })).toBeDisabled()

    rerender(<DialogHarness secretFilesValid={false} />)
    expect(screen.getByRole('button', { name: 'Add config' })).toBeDisabled()

    rerender(<DialogHarness pending />)
    expect(screen.getByRole('button', { name: 'Add config' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Add config' }).closest('form')).toHaveAttribute('aria-busy', 'true')

    rerender(<DialogHarness />)
    await waitFor(() => expect(screen.getByRole('button', { name: 'Add config' })).toBeEnabled())
  })
})
