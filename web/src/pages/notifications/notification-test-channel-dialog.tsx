import type { TFunction } from 'i18next'
import type { ReactNode } from 'react'
import type { NotificationChannel } from '@/api'
import { ConfirmDialog } from '@/components/common/confirm-dialog'
import { FormField as Field } from '@/components/common/form-field'
import { Input } from '@/components/ui/input'

export function NotificationTestChannelDialog({
  extraContent,
  pending,
  recipient,
  t,
  target,
  onClose,
  onConfirm,
  onRecipientChange,
}: {
  extraContent?: ReactNode
  pending: boolean
  recipient: string
  t: TFunction
  target: NotificationChannel | null
  onClose: () => void
  onConfirm: () => void
  onRecipientChange: (value: string) => void
}) {
  const smtpField = target?.adapterKind === 'smtp'
    ? (
        <Field label={t('notificationsPage.testRecipientLabel')}>
          <Input
            placeholder={t('notificationsPage.testRecipientPlaceholder')}
            type="email"
            value={recipient}
            onChange={event => onRecipientChange(event.target.value)}
          />
        </Field>
      )
    : null
  const content = extraContent
    ? (
        <div className="grid gap-3">
          {smtpField}
          {extraContent}
        </div>
      )
    : (smtpField ?? undefined)

  return (
    <ConfirmDialog
      cancelText={t('common.cancel')}
      confirmText={t('notificationsPage.sendTest')}
      confirmVariant="default"
      content={content}
      description={t('notificationsPage.testChannelDescription', { name: target?.name ?? '' })}
      open={Boolean(target)}
      pending={pending}
      title={t('notificationsPage.testChannelTitle')}
      onConfirm={onConfirm}
      onOpenChange={(open) => {
        if (!open)
          onClose()
      }}
    />
  )
}
