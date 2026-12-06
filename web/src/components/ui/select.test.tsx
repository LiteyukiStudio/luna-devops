import { render, screen, waitFor } from '@testing-library/react'
import { useEffect } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { describe, expect, it, vi } from 'vitest'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from './select'

function ResettingSelectForm({ nextValue, onDirtyChange }: { nextValue: string, onDirtyChange: (dirty: boolean) => void }) {
  const form = useForm({ defaultValues: { mode: 'auto' } })

  useEffect(() => {
    form.reset({ mode: nextValue })
  }, [form, nextValue])

  useEffect(() => {
    onDirtyChange(form.formState.isDirty)
  }, [form.formState.isDirty, onDirtyChange])

  return (
    <form>
      <Controller
        control={form.control}
        name="mode"
        render={({ field }) => (
          <Select name={field.name} value={field.value} onValueChange={field.onChange}>
            <SelectTrigger aria-label="Mode">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="auto">Auto</SelectItem>
              <SelectItem value="deepseek">DeepSeek</SelectItem>
            </SelectContent>
          </Select>
        )}
      />
      <output data-testid="value">{form.watch('mode')}</output>
      <output data-testid="dirty">{String(form.formState.isDirty)}</output>
    </form>
  )
}

describe('select', () => {
  it('does not overwrite a form field with an empty string when reset changes value before opening', async () => {
    const onDirtyChange = vi.fn()
    render(<ResettingSelectForm nextValue="deepseek" onDirtyChange={onDirtyChange} />)

    await waitFor(() => {
      expect(screen.getByTestId('value')).toHaveTextContent('deepseek')
    })
    expect(screen.getByTestId('dirty')).toHaveTextContent('false')
    expect(screen.getByRole('combobox', { name: 'Mode' })).toBeInTheDocument()
  })
})
