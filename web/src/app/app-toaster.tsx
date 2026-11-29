import { useTranslation } from 'react-i18next'
import { Toaster } from 'sonner'
import { useTheme } from './theme-context'

export function AppToaster() {
  const { t } = useTranslation()
  const { mode } = useTheme()

  return (
    <Toaster
      closeButton
      richColors
      containerAriaLabel={t('common.toastRegionLabel')}
      dir="ltr"
      duration={4000}
      position="bottom-right"
      theme={mode}
      toastOptions={{
        closeButtonAriaLabel: t('common.closeToast'),
      }}
    />
  )
}
