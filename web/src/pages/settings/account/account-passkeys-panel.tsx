import type { PublicKeyCredentialCreationOptionsJSON } from '@simplewebauthn/browser'
import type { UserPasskey } from '@/api'
import { startRegistration } from '@simplewebauthn/browser'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { KeyRound, Loader2, Pencil, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { api } from '@/api'
import { ConfirmDialog } from '@/components/common/confirm-dialog'
import { EmptyState } from '@/components/common/empty-state'
import { ErrorState } from '@/components/common/error-state'
import { FormField as Field } from '@/components/common/form-field'
import { Section } from '@/components/common/section'
import { StatusBadge } from '@/components/common/status-badge'
import { formatSmartDateTime } from '@/components/common/time-format'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import {
  isPasskeyOriginSupported,
  isPasskeyUserCancelledError,
  resolvePasskeyErrorMessage,
  suggestPasskeyDeviceName,
} from '@/lib/passkey'

export function AccountPasskeysPanel() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const supportsPasskey = isPasskeyOriginSupported()

  const [addOpen, setAddOpen] = useState(false)
  const [newName, setNewName] = useState('')
  const [renameTarget, setRenameTarget] = useState<UserPasskey | null>(null)
  const [renameValue, setRenameValue] = useState('')
  const [deleteTarget, setDeleteTarget] = useState<UserPasskey | null>(null)

  const passkeysQuery = useQuery({
    queryKey: ['me-passkeys'],
    queryFn: api.listMyPasskeys,
  })

  const registerMutation = useMutation({
    mutationFn: async (deviceName: string) => {
      const trimmed = deviceName.trim()
      const { challengeId, options } = await api.beginPasskeyRegistration(trimmed ? { name: trimmed } : undefined)
      const credential = await startRegistration({
        optionsJSON: options as unknown as PublicKeyCredentialCreationOptionsJSON,
      })
      return api.finishPasskeyRegistration({
        challengeId,
        ...(trimmed ? { name: trimmed } : {}),
        credential,
      })
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['me-passkeys'] })
      setAddOpen(false)
      setNewName('')
      toast.success(t('accountPage.passkeys.registerSuccess'))
    },
    onError: (error: unknown) => {
      if (isPasskeyUserCancelledError(error)) {
        toast.info(t('accountPage.passkeys.registerCancelled'))
        return
      }
      toast.error(resolvePasskeyErrorMessage(error, t, t('accountPage.passkeys.registerFailed')))
    },
  })

  const renameMutation = useMutation({
    mutationFn: ({ id, name }: { id: string, name: string }) => api.renameMyPasskey(id, name.trim()),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['me-passkeys'] })
      setRenameTarget(null)
      setRenameValue('')
      toast.success(t('accountPage.passkeys.renameSuccess'))
    },
    onError: (error: unknown) => {
      toast.error(resolvePasskeyErrorMessage(error, t, t('accountPage.passkeys.renameFailed')))
    },
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => api.deleteMyPasskey(id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['me-passkeys'] })
      setDeleteTarget(null)
      toast.success(t('accountPage.passkeys.deleteSuccess'))
    },
    onError: (error: unknown) => {
      toast.error(resolvePasskeyErrorMessage(error, t, t('accountPage.passkeys.deleteFailed')))
    },
  })

  const items = passkeysQuery.data?.items ?? []
  const renameUnchanged = Boolean(renameTarget && renameValue.trim() === renameTarget.name)

  return (
    <>
      <Section
        description={t('accountPage.passkeys.description')}
        title={t('accountPage.passkeys.title')}
        tools={supportsPasskey
          ? (
              <Button
                size="sm"
                type="button"
                variant="outline"
                onClick={() => {
                  setNewName(suggestPasskeyDeviceName())
                  setAddOpen(true)
                }}
              >
                <Plus aria-hidden="true" className="size-4" />
                {t('accountPage.passkeys.addButton')}
              </Button>
            )
          : undefined}
        variant="bordered"
      >
        {!supportsPasskey && (
          <p className="mb-3 text-xs text-muted-foreground">
            {t('accountPage.passkeys.unsupportedHint')}
          </p>
        )}

        {passkeysQuery.isPending
          ? (
              <div aria-label={t('common.loading')} className="grid gap-3" role="status">
                <Skeleton className="h-14 w-full" />
              </div>
            )
          : passkeysQuery.isError
            ? (
                <ErrorState
                  description={t('accountPage.passkeys.loadFailedDescription')}
                  retrying={passkeysQuery.isFetching}
                  title={t('accountPage.passkeys.loadFailedTitle')}
                  onRetry={() => void passkeysQuery.refetch()}
                />
              )
            : items.length === 0
              ? (
                  <EmptyState
                    description={t('accountPage.passkeys.emptyDescription')}
                    icon={<KeyRound aria-hidden="true" className="size-5" />}
                    title={t('accountPage.passkeys.emptyTitle')}
                  />
                )
              : (
                  <div className="divide-y divide-border">
                    {items.map(item => (
                      <div key={item.id} className="flex flex-wrap items-center justify-between gap-3 py-3 first:pt-0 last:pb-0">
                        <div className="grid min-w-0 flex-1 gap-1">
                          <div className="flex min-w-0 flex-wrap items-center gap-2">
                            <KeyRound aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
                            <span className="min-w-0 truncate text-sm font-medium text-foreground">{item.name}</span>
                            {item.backupState && (
                              <StatusBadge tone="info">{t('accountPage.passkeys.syncedBadge')}</StatusBadge>
                            )}
                          </div>
                          <p className="text-xs text-muted-foreground">
                            {t('accountPage.passkeys.createdAt', { time: formatSmartDateTime(item.createdAt, t) })}
                            {' · '}
                            {item.lastUsedAt
                              ? t('accountPage.passkeys.lastUsedAt', { time: formatSmartDateTime(item.lastUsedAt, t) })
                              : t('accountPage.passkeys.neverUsed')}
                          </p>
                        </div>

                        <div className="flex shrink-0 items-center gap-1">
                          <Button
                            aria-label={`${t('accountPage.passkeys.renameAction')}: ${item.name}`}
                            size="icon"
                            title={t('accountPage.passkeys.renameAction')}
                            type="button"
                            variant="ghost"
                            onClick={() => {
                              setRenameTarget(item)
                              setRenameValue(item.name)
                            }}
                          >
                            <Pencil aria-hidden="true" className="size-4" />
                          </Button>
                          <Button
                            aria-label={`${t('common.delete')}: ${item.name}`}
                            size="icon"
                            title={t('common.delete')}
                            type="button"
                            variant="ghost"
                            onClick={() => setDeleteTarget(item)}
                          >
                            <Trash2 aria-hidden="true" className="size-4 text-danger" />
                          </Button>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
      </Section>

      <Dialog
        open={addOpen}
        onOpenChange={(nextOpen) => {
          if (registerMutation.isPending)
            return
          if (!nextOpen)
            setNewName('')
          setAddOpen(nextOpen)
        }}
      >
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>{t('accountPage.passkeys.addDialogTitle')}</DialogTitle>
            <DialogDescription>{t('accountPage.passkeys.addDialogDescription')}</DialogDescription>
          </DialogHeader>
          <form
            className="grid gap-4"
            onSubmit={(event) => {
              event.preventDefault()
              registerMutation.mutate(newName)
            }}
          >
            <Field label={t('accountPage.passkeys.nameLabel')}>
              <Input
                maxLength={80}
                placeholder={t('accountPage.passkeys.namePlaceholder')}
                value={newName}
                onChange={event => setNewName(event.target.value)}
              />
            </Field>
            <DialogFooter>
              <Button disabled={registerMutation.isPending} type="button" variant="outline" onClick={() => setAddOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button disabled={registerMutation.isPending} type="submit">
                {registerMutation.isPending && <Loader2 aria-hidden="true" className="mr-1.5 size-4 animate-spin" />}
                {t('accountPage.passkeys.continueVerify')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <Dialog
        open={Boolean(renameTarget)}
        onOpenChange={(nextOpen) => {
          if (renameMutation.isPending)
            return
          if (!nextOpen) {
            setRenameTarget(null)
            setRenameValue('')
          }
        }}
      >
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>{t('accountPage.passkeys.renameDialogTitle')}</DialogTitle>
          </DialogHeader>
          <form
            className="grid gap-4"
            onSubmit={(event) => {
              event.preventDefault()
              if (renameTarget && renameValue.trim() && !renameUnchanged)
                renameMutation.mutate({ id: renameTarget.id, name: renameValue })
            }}
          >
            <Field label={t('accountPage.passkeys.nameLabel')}>
              <Input
                maxLength={80}
                value={renameValue}
                onChange={event => setRenameValue(event.target.value)}
              />
            </Field>
            <DialogFooter>
              <Button disabled={renameMutation.isPending} type="button" variant="outline" onClick={() => setRenameTarget(null)}>
                {t('common.cancel')}
              </Button>
              <Button disabled={!renameValue.trim() || renameUnchanged || renameMutation.isPending} type="submit">
                {renameMutation.isPending && <Loader2 aria-hidden="true" className="mr-1.5 size-4 animate-spin" />}
                {t('common.save')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        cancelText={t('common.cancel')}
        confirmText={t('common.delete')}
        confirmVariant="destructive"
        description={t('accountPage.passkeys.deleteConfirmDescription', { name: deleteTarget?.name ?? '' })}
        open={Boolean(deleteTarget)}
        pending={deleteMutation.isPending}
        title={t('accountPage.passkeys.deleteConfirmTitle')}
        onConfirm={() => (deleteTarget ? deleteMutation.mutateAsync(deleteTarget.id).then(() => undefined) : undefined)}
        onOpenChange={open => !open && setDeleteTarget(null)}
      />
    </>
  )
}
