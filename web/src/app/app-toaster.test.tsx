import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { toast } from 'sonner'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import i18next, { i18nextReady } from '@/i18n'
import { AppToaster } from './app-toaster'
import { ThemeContext } from './theme-context'

describe('app toaster', () => {
  beforeEach(async () => {
    await i18nextReady
    await i18next.changeLanguage('zh-CN')
    toast.dismiss()
  })

  afterEach(() => {
    toast.dismiss()
  })

  it('renders toasts at bottom-right in ltr with a localized close button that dismisses the toast', async () => {
    const user = userEvent.setup()

    render(
      <ThemeContext value={{ mode: 'dark', setMode: () => {} }}>
        <AppToaster />
      </ThemeContext>,
    )

    await act(async () => {
      toast.success('配置已保存')
    })

    const toastText = await screen.findByText('配置已保存')
    const toasterList = toastText.closest('[data-sonner-toaster]')
    expect(toasterList).not.toBeNull()
    expect(toasterList).toHaveAttribute('data-y-position', 'bottom')
    expect(toasterList).toHaveAttribute('data-x-position', 'right')
    expect(toasterList).toHaveAttribute('dir', 'ltr')
    expect(toasterList).toHaveAttribute('data-sonner-theme', 'dark')

    const closeButton = screen.getByRole('button', { name: i18next.t('common.closeToast') })
    expect(closeButton).toHaveAttribute('data-close-button', 'true')

    await user.click(closeButton)

    await waitFor(() => {
      expect(screen.queryByText('配置已保存')).not.toBeInTheDocument()
    })
  })
})
